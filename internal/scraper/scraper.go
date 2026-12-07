// Package scraper implementa un crawler concurrente que extrae ítems con selectores CSS.
package scraper

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/PuerkitoBio/goquery"

	"github.com/facundogirardi/go-scraper/internal/config"
)

// Item es un registro extraído.
type Item map[string]string

// Stats resume una corrida.
type Stats struct {
	Pages   int64 `json:"pages"`
	Items   int64 `json:"items"`
	Errors  int64 `json:"errors"`
	Skipped int64 `json:"skipped"`
}

// Scraper ejecuta un trabajo definido por config.Config.
type Scraper struct {
	cfg     *config.Config
	fetch   *fetcher
	log     *slog.Logger
	allowed map[string]bool
}

// New crea el scraper. Si client es nil se usa uno con el timeout de la config.
func New(cfg *config.Config, client *http.Client, log *slog.Logger) *Scraper {
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	if log == nil {
		log = slog.Default()
	}
	allowed := map[string]bool{}
	for _, d := range cfg.AllowedDomains {
		allowed[strings.ToLower(d)] = true
	}
	return &Scraper{
		cfg:     cfg,
		fetch:   newFetcher(client, cfg.UserAgent, cfg.Retries, cfg.RatePerHost, cfg.IgnoreRobots),
		log:     log,
		allowed: allowed,
	}
}

type task struct {
	url   string
	depth int
}

// Run recorre el sitio y envía cada ítem a emit. emit se llama desde una sola goroutine.
func (s *Scraper) Run(ctx context.Context, emit func(Item) error) (Stats, error) {
	var (
		stats   Stats
		seen    = map[string]bool{}
		seenMu  sync.Mutex
		pending sync.WaitGroup
		queue   = make(chan task, 1024)
		items   = make(chan Item, 256)
		pages   atomic.Int64
	)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// enqueue agrega una URL si no fue vista, está permitida y no se superó max_pages.
	enqueue := func(raw string, depth int) {
		u, err := url.Parse(raw)
		if err != nil {
			return
		}
		u.Fragment = ""
		key := u.String()
		if !s.allowed[strings.ToLower(u.Hostname())] {
			return
		}
		seenMu.Lock()
		if seen[key] || len(seen) >= s.cfg.MaxPages {
			seenMu.Unlock()
			return
		}
		seen[key] = true
		seenMu.Unlock()
		pending.Add(1)
		go func() {
			select {
			case queue <- task{key, depth}:
			case <-ctx.Done():
				pending.Done()
			}
		}()
	}

	for _, u := range s.cfg.StartURLs {
		enqueue(u, 0)
	}

	var workers sync.WaitGroup
	for range s.cfg.Concurrency {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for t := range queue {
				s.process(ctx, t, &stats, items, enqueue)
				pages.Add(1)
				pending.Done()
			}
		}()
	}

	// Cierra la cola cuando no queda trabajo pendiente.
	go func() {
		pending.Wait()
		close(queue)
		workers.Wait()
		close(items)
	}()

	var emitErr error
	for it := range items {
		if emitErr != nil {
			continue // vaciar el canal
		}
		if err := emit(it); err != nil {
			emitErr = err
			cancel()
			continue
		}
		stats.Items++
	}
	stats.Pages = pages.Load()
	if emitErr != nil {
		return stats, emitErr
	}
	return stats, context.Cause(ctx)
}

func (s *Scraper) process(ctx context.Context, t task, stats *Stats, out chan<- Item, enqueue func(string, int)) {
	if ctx.Err() != nil {
		return
	}
	body, err := s.fetch.Get(ctx, t.url)
	if err != nil {
		if err == ErrDisallowed {
			atomic.AddInt64(&stats.Skipped, 1)
			s.log.Info("omitida por robots.txt", "url", t.url)
		} else if ctx.Err() == nil {
			atomic.AddInt64(&stats.Errors, 1)
			s.log.Warn("error al descargar", "url", t.url, "err", err)
		}
		return
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		atomic.AddInt64(&stats.Errors, 1)
		return
	}
	base, _ := url.Parse(t.url)

	if s.cfg.Item != "" {
		doc.Find(s.cfg.Item).Each(func(_ int, sel *goquery.Selection) {
			it := s.extract(sel, base)
			it["_url"] = t.url
			select {
			case out <- it:
			case <-ctx.Done():
			}
		})
	}

	if t.depth >= s.cfg.MaxDepth {
		return
	}
	for _, f := range s.cfg.Follow {
		doc.Find(f).Each(func(_ int, a *goquery.Selection) {
			if href, ok := a.Attr("href"); ok {
				if abs := resolve(base, href); abs != "" {
					enqueue(abs, t.depth+1)
				}
			}
		})
	}
	s.log.Debug("página procesada", "url", t.url, "depth", t.depth)
}

func (s *Scraper) extract(sel *goquery.Selection, base *url.URL) Item {
	it := Item{}
	for _, f := range s.cfg.Fields {
		node := sel
		if f.Selector != "" {
			node = sel.Find(f.Selector).First()
		}
		var v string
		if f.Attr != "" {
			v, _ = node.Attr(f.Attr)
		} else {
			v = node.Text()
		}
		v = strings.Join(strings.Fields(v), " ")
		if f.Absolute && v != "" {
			v = resolve(base, v)
		}
		it[f.Name] = v
	}
	return it
}

func resolve(base *url.URL, href string) string {
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(ref)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	abs.Fragment = ""
	return abs.String()
}
