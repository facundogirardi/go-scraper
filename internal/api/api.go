// Package api expone el scraper por HTTP: recibe un trabajo en YAML y devuelve los ítems en streaming (NDJSON).
package api

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/facundogirardi/go-scraper/internal/config"
	"github.com/facundogirardi/go-scraper/internal/scraper"
)

//go:embed presets/*.yaml
var presetFS embed.FS

// Limits acota lo que puede pedir un trabajo. Con la demo pública abierta, son la defensa principal.
type Limits struct {
	MaxPages     int           `json:"max_paginas"`
	MaxDepth     int           `json:"max_profundidad"`
	Concurrency  int           `json:"concurrencia"`
	RatePerHost  float64       `json:"pedidos_por_segundo"`
	PageTimeout  time.Duration `json:"-"`
	JobTimeout   time.Duration `json:"-"`
	JobSeconds   int           `json:"segundos_por_trabajo"`
	MaxJobs      int           `json:"trabajos_simultaneos"`
	AllowedHosts []string      `json:"hosts_permitidos"` // vacío = cualquier host público
}

// DefaultLimits son los valores de la demo.
func DefaultLimits() Limits {
	return Limits{
		MaxPages: 50, MaxDepth: 10, Concurrency: 4, RatePerHost: 2,
		PageTimeout: 15 * time.Second, JobTimeout: 60 * time.Second, JobSeconds: 60, MaxJobs: 2,
	}
}

// LimitsFromEnv aplica las variables SCRAPER_* sobre los valores por defecto.
func LimitsFromEnv() Limits {
	l := DefaultLimits()
	atoi := func(k string, dst *int) {
		if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
			*dst = n
		}
	}
	atoi("SCRAPER_MAX_PAGES", &l.MaxPages)
	atoi("SCRAPER_MAX_DEPTH", &l.MaxDepth)
	atoi("SCRAPER_CONCURRENCY", &l.Concurrency)
	atoi("SCRAPER_MAX_JOBS", &l.MaxJobs)
	secs := int(l.JobTimeout / time.Second)
	atoi("SCRAPER_JOB_SECONDS", &secs)
	l.JobTimeout = time.Duration(secs) * time.Second
	l.JobSeconds = secs
	if v := os.Getenv("SCRAPER_ALLOWED_HOSTS"); v != "" {
		for _, h := range strings.Split(v, ",") {
			if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
				l.AllowedHosts = append(l.AllowedHosts, h)
			}
		}
	}
	return l
}

func (l Limits) hostAllowed(host string) bool {
	if len(l.AllowedHosts) == 0 {
		return true
	}
	return slices.Contains(l.AllowedHosts, strings.ToLower(host))
}

// Preset es un trabajo de ejemplo.
type Preset struct {
	Name string `json:"nombre"`
	YAML string `json:"yaml"`
}

// Presets devuelve los ejemplos embebidos, ordenados por nombre.
func Presets() []Preset {
	entries, _ := fs.ReadDir(presetFS, "presets")
	out := make([]Preset, 0, len(entries))
	for _, e := range entries {
		b, err := presetFS.ReadFile("presets/" + e.Name())
		if err == nil {
			out = append(out, Preset{Name: strings.TrimSuffix(e.Name(), path.Ext(e.Name())), YAML: string(b)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Event es una línea del stream NDJSON.
type Event struct {
	Type     string         `json:"tipo"` // inicio | item | fin
	Fields   []string       `json:"campos,omitempty"`
	Notices  []string       `json:"avisos,omitempty"`
	Item     scraper.Item   `json:"item,omitempty"`
	Stats    *scraper.Stats `json:"stats,omitempty"`
	Duration int64          `json:"duracion_ms,omitempty"`
	Reason   string         `json:"motivo,omitempty"`
}

type apiError struct {
	Error string `json:"error"`
}

// Handler arma las rutas de la API.
type Handler struct {
	limits Limits
	slots  chan struct{}
	log    *slog.Logger
	client func(time.Duration) *http.Client // reemplazable en tests
}

// New crea el handler de la API con los límites indicados.
func New(l Limits, log *slog.Logger) *Handler {
	h := &Handler{limits: l, slots: make(chan struct{}, l.MaxJobs), log: log}
	h.client = func(t time.Duration) *http.Client { return safeClient(t, l.hostAllowed) }
	return h
}

// Register agrega las rutas al mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/presets", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, Presets()) })
	mux.HandleFunc("GET /api/limits", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, h.limits) })
	mux.HandleFunc("POST /api/validate", h.validate)
	mux.HandleFunc("POST /api/scrape", h.scrape)
}

type jobRequest struct {
	YAML string `json:"yaml"`
}

// prepare interpreta el YAML, lo valida y lo ajusta a los límites. Devuelve los avisos de lo que se ajustó.
func (h *Handler) prepare(r *http.Request) (*config.Config, []string, error) {
	var req jobRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		return nil, nil, errors.New(`se esperaba JSON {"yaml": "..."} de hasta 64 KiB`)
	}
	cfg, err := config.Parse([]byte(req.YAML))
	if err != nil {
		return nil, nil, err
	}
	if cfg.Item == "" {
		return nil, nil, errors.New("item: indicá el selector CSS del contenedor de cada ítem")
	}
	l := h.limits
	var notices []string
	clampInt := func(name string, v *int, max int) {
		if *v > max {
			notices = append(notices, fmt.Sprintf("%s ajustado de %d a %d (límite del servidor)", name, *v, max))
			*v = max
		}
	}
	clampInt("max_pages", &cfg.MaxPages, l.MaxPages)
	clampInt("max_depth", &cfg.MaxDepth, l.MaxDepth)
	clampInt("concurrency", &cfg.Concurrency, l.Concurrency)
	if cfg.RatePerHost <= 0 || cfg.RatePerHost > l.RatePerHost {
		notices = append(notices, fmt.Sprintf("rate_per_host ajustado a %g pedidos/s", l.RatePerHost))
		cfg.RatePerHost = l.RatePerHost
	}
	if cfg.Timeout > l.PageTimeout {
		cfg.Timeout = l.PageTimeout
	}
	if cfg.IgnoreRobots {
		notices = append(notices, "ignore_robots no está permitido en la versión web: se respeta robots.txt")
		cfg.IgnoreRobots = false
	}
	if cfg.Retries > 2 {
		cfg.Retries = 2
	}
	cfg.UserAgent = "go-scraper-web/1.0 (+https://github.com/facundogirardi/go-scraper)"

	for _, s := range cfg.StartURLs {
		u, _ := url.Parse(s)
		if !l.hostAllowed(u.Hostname()) {
			return nil, nil, fmt.Errorf("esta instancia solo permite scrapear: %s", strings.Join(l.AllowedHosts, ", "))
		}
	}
	cfg.AllowedDomains = slices.DeleteFunc(cfg.AllowedDomains, func(d string) bool { return !l.hostAllowed(d) })
	return cfg, notices, nil
}

func (h *Handler) validate(w http.ResponseWriter, r *http.Request) {
	cfg, notices, err := h.prepare(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"campos": fieldNames(cfg), "avisos": notices})
}

func (h *Handler) scrape(w http.ResponseWriter, r *http.Request) {
	cfg, notices, err := h.prepare(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{err.Error()})
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		w.Header().Set("Retry-After", "10")
		writeJSON(w, http.StatusTooManyRequests, apiError{"hay demasiados trabajos en curso, probá en unos segundos"})
		return
	}

	ctx, cancel := context.WithTimeoutCause(r.Context(), h.limits.JobTimeout, errJobTimeout)
	defer cancel()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	send := func(ev Event) error {
		if err := enc.Encode(ev); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}

	start := time.Now()
	_ = send(Event{Type: "inicio", Fields: fieldNames(cfg), Notices: notices})
	s := scraper.New(cfg, h.client(cfg.Timeout), h.log)
	stats, runErr := s.Run(ctx, func(it scraper.Item) error { return send(Event{Type: "item", Item: it}) })

	end := Event{Type: "fin", Stats: &stats, Duration: time.Since(start).Milliseconds()}
	switch {
	case errors.Is(runErr, errJobTimeout):
		end.Reason = fmt.Sprintf("se alcanzó el tiempo máximo de %s", h.limits.JobTimeout)
	case r.Context().Err() != nil:
		h.log.Info("trabajo cancelado por el cliente", "name", cfg.Name)
		return
	case runErr != nil:
		end.Reason = runErr.Error()
	case int(stats.Pages) >= cfg.MaxPages:
		end.Reason = fmt.Sprintf("se alcanzó el máximo de %d páginas", cfg.MaxPages)
	}
	h.log.Info("trabajo terminado", "name", cfg.Name, "pages", stats.Pages, "items", stats.Items,
		"errors", stats.Errors, "duration_ms", end.Duration)
	_ = send(end)
}

var errJobTimeout = errors.New("tiempo máximo del trabajo")

func fieldNames(cfg *config.Config) []string {
	names := make([]string, 0, len(cfg.Fields)+1)
	for _, f := range cfg.Fields {
		names = append(names, f.Name)
	}
	return append(names, "_url")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
