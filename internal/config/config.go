// Package config define y valida la configuración YAML de un trabajo de scraping.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Field es un dato a extraer de cada ítem.
type Field struct {
	Name     string `yaml:"name"`
	Selector string `yaml:"selector"`       // selector CSS relativo al ítem
	Attr     string `yaml:"attr,omitempty"` // atributo a leer; vacío = texto
	Absolute bool   `yaml:"absolute"`       // resolver como URL absoluta
}

// Config es un trabajo de scraping completo.
type Config struct {
	Name           string        `yaml:"name"`
	StartURLs      []string      `yaml:"start_urls"`
	AllowedDomains []string      `yaml:"allowed_domains"`
	MaxDepth       int           `yaml:"max_depth"`
	MaxPages       int           `yaml:"max_pages"`
	Concurrency    int           `yaml:"concurrency"`
	RatePerHost    float64       `yaml:"rate_per_host"` // pedidos por segundo
	Timeout        time.Duration `yaml:"timeout"`
	Retries        int           `yaml:"retries"`
	UserAgent      string        `yaml:"user_agent"`
	IgnoreRobots   bool          `yaml:"ignore_robots"`

	Follow []string `yaml:"follow"` // selectores CSS de links a seguir (paginación, detalle)
	Item   string   `yaml:"item"`   // selector CSS del contenedor de cada ítem
	Fields []Field  `yaml:"fields"`
}

// Load lee y valida un archivo YAML.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse interpreta el YAML, aplica valores por defecto y valida.
func Parse(b []byte) (*Config, error) {
	var c Config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("YAML inválido: %w", err)
	}
	c.defaults()
	return &c, c.Validate()
}

func (c *Config) defaults() {
	if c.MaxDepth == 0 {
		c.MaxDepth = 2
	}
	if c.MaxPages == 0 {
		c.MaxPages = 500
	}
	if c.Concurrency == 0 {
		c.Concurrency = 4
	}
	if c.RatePerHost == 0 {
		c.RatePerHost = 2
	}
	if c.Timeout == 0 {
		c.Timeout = 15 * time.Second
	}
	if c.Retries == 0 {
		c.Retries = 3
	}
	if c.UserAgent == "" {
		c.UserAgent = "go-scraper/1.0 (+https://github.com/facundogirardi/go-scraper)"
	}
	if len(c.AllowedDomains) == 0 {
		for _, s := range c.StartURLs {
			if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
				c.AllowedDomains = append(c.AllowedDomains, u.Hostname())
			}
		}
	}
}

// Validate controla que la configuración sea usable.
func (c *Config) Validate() error {
	var errs []error
	if len(c.StartURLs) == 0 {
		errs = append(errs, errors.New("start_urls: indicá al menos una URL"))
	}
	for _, s := range c.StartURLs {
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("start_urls: %q no es una URL http(s) válida", s))
		}
	}
	if c.Item != "" && len(c.Fields) == 0 {
		errs = append(errs, errors.New("fields: definí al menos un campo para extraer"))
	}
	seen := map[string]bool{}
	for i, f := range c.Fields {
		if f.Name == "" {
			errs = append(errs, fmt.Errorf("fields[%d]: falta name", i))
		}
		if seen[f.Name] {
			errs = append(errs, fmt.Errorf("fields[%d]: name %q repetido", i, f.Name))
		}
		seen[f.Name] = true
	}
	if c.Concurrency < 1 || c.Concurrency > 64 {
		errs = append(errs, errors.New("concurrency: debe estar entre 1 y 64"))
	}
	if c.RatePerHost < 0 {
		errs = append(errs, errors.New("rate_per_host: no puede ser negativo"))
	}
	return errors.Join(errs...)
}
