// go-scraper recorre un sitio web y extrae datos estructurados según una configuración YAML.
//
//	go-scraper -config examples/books.yaml -o libros.csv
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/facundogirardi/go-scraper/internal/config"
	"github.com/facundogirardi/go-scraper/internal/output"
	"github.com/facundogirardi/go-scraper/internal/scraper"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	cfgPath := flag.String("config", "", "archivo YAML con el trabajo de scraping (obligatorio)")
	outPath := flag.String("o", "", "archivo de salida .jsonl o .csv (vacío = JSONL por stdout)")
	verbose := flag.Bool("v", false, "log detallado")
	flag.Parse()
	if *cfgPath == "" {
		flag.Usage()
		return fmt.Errorf("falta -config")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	var dst io.Writer = os.Stdout
	if *outPath != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			return err
		}
		defer f.Close()
		dst = f
	}
	columns := make([]string, len(cfg.Fields))
	for i, f := range cfg.Fields {
		columns[i] = f.Name
	}
	w, err := output.New(dst, *outPath, columns)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	start := time.Now()
	log.Info("iniciando", "trabajo", cfg.Name, "urls", cfg.StartURLs, "concurrencia", cfg.Concurrency)
	stats, runErr := scraper.New(cfg, nil, log).Run(ctx, w.Write)
	if err := w.Close(); err != nil && runErr == nil {
		runErr = err
	}
	summary, _ := json.Marshal(stats)
	log.Info("terminado", "duracion", time.Since(start).Round(time.Millisecond), "stats", string(summary))
	return runErr
}
