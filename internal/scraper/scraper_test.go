package scraper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/facundogirardi/go-scraper/internal/config"
)

// tienda simula un sitio con 2 páginas de productos, robots.txt y una falla transitoria.
func tienda(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var fallas atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "User-agent: *\nDisallow: /privado\n")
	})
	mux.HandleFunc("/catalogo/1", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<html><body>
			<article class="prod"><h3><a href="/item/a" title="Libro A">Libro A</a></h3><p class="precio"> $ 10,50 </p></article>
			<article class="prod"><h3><a href="/item/b" title="Libro B">Libro B</a></h3><p class="precio">$ 20,00</p></article>
			<a class="next" href="/catalogo/2">siguiente</a>
			<a class="next" href="/privado/admin">admin</a>
			<a class="next" href="https://otro-dominio.com/x">externo</a>
		</body></html>`)
	})
	mux.HandleFunc("/catalogo/2", func(w http.ResponseWriter, _ *http.Request) {
		// la primera vez falla con 503 para probar los reintentos
		if fallas.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `<html><body>
			<article class="prod"><h3><a href="/item/c" title="Libro C">Libro C</a></h3><p class="precio">$ 5,00</p></article>
			<a class="next" href="/catalogo/1#arriba">volver</a>
		</body></html>`)
	})
	mux.HandleFunc("/privado/", func(w http.ResponseWriter, _ *http.Request) {
		t.Error("no debería visitar /privado: lo prohíbe robots.txt")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &fallas
}

func cfgPara(srv *httptest.Server) *config.Config {
	c, err := config.Parse([]byte(fmt.Sprintf(`
start_urls: ["%s/catalogo/1"]
max_depth: 3
rate_per_host: 0
follow: ["a.next"]
item: article.prod
fields:
  - {name: titulo, selector: h3 a, attr: title}
  - {name: precio, selector: .precio}
  - {name: url, selector: h3 a, attr: href, absolute: true}
`, srv.URL)))
	if err != nil {
		panic(err)
	}
	return c
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func nuevo(c *config.Config) *Scraper {
	s := New(c, nil, quiet)
	s.fetch.baseBackoff = time.Millisecond
	return s
}

func TestRun(t *testing.T) {
	srv, fallas := tienda(t)
	var items []Item
	stats, err := nuevo(cfgPara(srv)).Run(context.Background(), func(it Item) error {
		items = append(items, it)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(items, func(i, j int) bool { return items[i]["titulo"] < items[j]["titulo"] })

	if len(items) != 3 {
		t.Fatalf("items = %d, quería 3: %v", len(items), items)
	}
	if items[0]["titulo"] != "Libro A" || items[0]["precio"] != "$ 10,50" {
		t.Errorf("item A = %v", items[0])
	}
	if items[2]["url"] != srv.URL+"/item/c" {
		t.Errorf("url absoluta = %q", items[2]["url"])
	}
	if fallas.Load() != 2 {
		t.Errorf("se esperaba 1 falla + 1 reintento, hubo %d pedidos", fallas.Load())
	}
	if stats.Pages != 3 || stats.Items != 3 || stats.Skipped != 1 || stats.Errors != 0 {
		t.Errorf("stats = %+v", stats)
	}
}

func TestRun_MaxDepth(t *testing.T) {
	srv, _ := tienda(t)
	c := cfgPara(srv)
	c.MaxDepth = 0
	stats, err := nuevo(c).Run(context.Background(), func(Item) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if stats.Pages != 1 || stats.Items != 2 {
		t.Errorf("stats = %+v", stats)
	}
}

func TestRun_ErrorAlEmitirCorta(t *testing.T) {
	srv, _ := tienda(t)
	boom := errors.New("disco lleno")
	_, err := nuevo(cfgPara(srv)).Run(context.Background(), func(Item) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestGet_NoReintenta4xx(t *testing.T) {
	var pedidos atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		pedidos.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	f := newFetcher(srv.Client(), "test", 3, 0, false)
	f.baseBackoff = time.Millisecond
	if _, err := f.Get(context.Background(), srv.URL+"/x"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v", err)
	}
	if pedidos.Load() != 1 {
		t.Errorf("un 404 no se reintenta; hubo %d pedidos", pedidos.Load())
	}
}
