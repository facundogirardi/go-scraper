package config

import (
	"strings"
	"testing"
	"time"
)

func TestParse_Defaults(t *testing.T) {
	c, err := Parse([]byte(`
start_urls: ["https://books.toscrape.com/"]
item: article.product_pod
fields:
  - {name: titulo, selector: h3 a, attr: title}
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxDepth != 2 || c.Concurrency != 4 || c.Timeout != 15*time.Second || c.Retries != 3 {
		t.Errorf("defaults incorrectos: %+v", c)
	}
	if len(c.AllowedDomains) != 1 || c.AllowedDomains[0] != "books.toscrape.com" {
		t.Errorf("allowed_domains = %v", c.AllowedDomains)
	}
}

func TestParse_Errores(t *testing.T) {
	_, err := Parse([]byte(`
start_urls: ["ftp://x", "nada"]
item: div
concurrency: 100
fields:
  - {name: a, selector: p}
  - {name: a, selector: span}
`))
	if err == nil {
		t.Fatal("se esperaban errores")
	}
	for _, want := range []string{`"ftp://x"`, `"nada"`, "concurrency", "repetido"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("falta el error %q en:\n%v", want, err)
		}
	}
}

func TestParse_YAMLInvalido(t *testing.T) {
	if _, err := Parse([]byte("start_urls: [")); err == nil {
		t.Fatal("se esperaba error de YAML")
	}
}
