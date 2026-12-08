package api

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/facundogirardi/go-scraper/internal/config"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// site simula un catálogo de 3 páginas con 2 ítems cada una.
func site(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			fmt.Fprint(w, "User-agent: *\nDisallow: /privado\n")
			return
		}
		var page int
		fmt.Sscanf(r.URL.Query().Get("p"), "%d", &page)
		fmt.Fprintf(w, `<html><body>`)
		for i := 1; i <= 2; i++ {
			fmt.Fprintf(w, `<div class="prod"><h2>Prod %d-%d</h2><span class="precio">$%d</span></div>`, page, i, page*10+i)
		}
		if page < 2 {
			fmt.Fprintf(w, `<a class="next" href="/?p=%d">sig</a>`, page+1)
		}
		fmt.Fprint(w, `<a class="next" href="/privado">no</a></body></html>`)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func newAPI(t *testing.T, l Limits) *httptest.Server {
	t.Helper()
	h := New(l, quiet())
	h.client = func(d time.Duration) *http.Client { return &http.Client{Timeout: d} } // permite loopback en tests
	mux := http.NewServeMux()
	h.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func job(url string, extra string) string {
	b, _ := json.Marshal(map[string]string{"yaml": fmt.Sprintf(`
name: prueba
start_urls: [%q]
follow: [a.next]
item: div.prod
rate_per_host: 100
fields:
  - {name: nombre, selector: h2}
  - {name: precio, selector: span.precio}
%s`, url, extra)})
	return string(b)
}

func readEvents(t *testing.T, resp *http.Response) []Event {
	t.Helper()
	var out []Event
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		var ev Event
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			t.Fatalf("línea inválida %q: %v", sc.Text(), err)
		}
		out = append(out, ev)
	}
	return out
}

func TestScrapeStreamsItems(t *testing.T) {
	target := site(t)
	l := DefaultLimits()
	l.RatePerHost = 100
	api := newAPI(t, l)

	resp, err := http.Post(api.URL+"/api/scrape", "application/json", strings.NewReader(job(target.URL+"/", "")))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "application/x-ndjson" {
		t.Fatalf("Content-Type = %q", ct)
	}
	evs := readEvents(t, resp)
	if evs[0].Type != "inicio" || strings.Join(evs[0].Fields, ",") != "nombre,precio,_url" {
		t.Fatalf("inicio = %+v", evs[0])
	}
	last := evs[len(evs)-1]
	if last.Type != "fin" || last.Stats == nil {
		t.Fatalf("fin = %+v", last)
	}
	items := 0
	for _, ev := range evs {
		if ev.Type == "item" {
			items++
			if ev.Item["nombre"] == "" || ev.Item["_url"] == "" {
				t.Errorf("ítem incompleto: %v", ev.Item)
			}
		}
	}
	if items != 6 || last.Stats.Items != 6 {
		t.Errorf("ítems = %d (stats %d), quiero 6", items, last.Stats.Items)
	}
	if last.Stats.Skipped != 1 {
		t.Errorf("robots.txt: omitidas = %d, quiero 1", last.Stats.Skipped)
	}
}

func TestPrepareClampsToLimits(t *testing.T) {
	l := DefaultLimits()
	l.MaxPages = 5
	h := New(l, quiet())
	req := httptest.NewRequest("POST", "/api/validate",
		strings.NewReader(job("https://example.com/", "max_pages: 900\nconcurrency: 30\nignore_robots: true")))
	cfg, notices, err := h.prepare(req)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxPages != 5 || cfg.Concurrency != l.Concurrency || cfg.IgnoreRobots || cfg.RatePerHost != l.RatePerHost {
		t.Errorf("config sin ajustar: %+v", cfg)
	}
	if len(notices) != 4 {
		t.Errorf("avisos = %v", notices)
	}
}

func TestAllowedHosts(t *testing.T) {
	l := DefaultLimits()
	l.AllowedHosts = []string{"books.toscrape.com"}
	api := newAPI(t, l)
	resp, err := http.Post(api.URL+"/api/scrape", "application/json", strings.NewReader(job("https://example.com/", "")))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var e apiError
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(e.Error, "books.toscrape.com") {
		t.Errorf("status %d, error %q", resp.StatusCode, e.Error)
	}
}

func TestTooManyJobs(t *testing.T) {
	l := DefaultLimits()
	l.MaxJobs = 1
	h := New(l, quiet())
	h.slots <- struct{}{} // un trabajo en curso
	rec := httptest.NewRecorder()
	h.scrape(rec, httptest.NewRequest("POST", "/api/scrape", strings.NewReader(job("https://example.com/", ""))))
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestInvalidYAML(t *testing.T) {
	api := newAPI(t, DefaultLimits())
	resp, err := http.Post(api.URL+"/api/validate", "application/json", strings.NewReader(`{"yaml":"start_urls: [ftp://x]"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d", resp.StatusCode)
	}
}

func TestPresetsAreValid(t *testing.T) {
	ps := Presets()
	if len(ps) < 3 {
		t.Fatalf("presets = %d", len(ps))
	}
	for _, p := range ps {
		cfg, err := config.Parse([]byte(p.YAML))
		if err != nil {
			t.Errorf("%s: %v", p.Name, err)
			continue
		}
		if cfg.MaxPages > DefaultLimits().MaxPages {
			t.Errorf("%s: max_pages %d supera el límite", p.Name, cfg.MaxPages)
		}
	}
}

func TestAllowedIP(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.0.1": false, "172.16.5.5": false,
		"169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "::1": false,
		"fd00::1": false, "fe80::1": false, "::ffff:127.0.0.1": false,
	} {
		if got := allowedIP(netip.MustParseAddr(addr).Unmap()); got != want {
			t.Errorf("allowedIP(%s) = %v, quiero %v", addr, got, want)
		}
	}
}

func TestSafeClientBlocksLoopback(t *testing.T) {
	target := site(t)
	_, err := safeClient(time.Second, func(string) bool { return true }).Get(target.URL)
	if err == nil || !strings.Contains(err.Error(), "no permitida") {
		t.Errorf("err = %v", err)
	}
}

func TestLimitsFromEnv(t *testing.T) {
	t.Setenv("SCRAPER_MAX_PAGES", "7")
	t.Setenv("SCRAPER_ALLOWED_HOSTS", " Books.toscrape.com , quotes.toscrape.com")
	l := LimitsFromEnv()
	if l.JobSeconds != 60 || l.MaxPages != 7 || len(l.AllowedHosts) != 2 || !l.hostAllowed("BOOKS.toscrape.com") || l.hostAllowed("evil.com") {
		t.Errorf("limits = %+v", l)
	}
}
