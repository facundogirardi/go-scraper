// Command server levanta la versión web de go-scraper: API con streaming + frontend embebido.
package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/facundogirardi/go-scraper/internal/api"
	"github.com/facundogirardi/go-scraper/internal/webui"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	limits := api.LimitsFromEnv()

	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }
	mux.HandleFunc("GET /health", health) // Cloud Run reserva /healthz
	mux.HandleFunc("GET /healthz", health)
	api.New(limits, log).Register(mux)
	if static := webui.Dist(); static != nil {
		mux.Handle("GET /", webui.Handler(static))
	} else {
		log.Warn("frontend no compilado: solo se sirve la API (ejecutá npm run build en web/)")
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      limits.JobTimeout + 30*time.Second, // el stream dura como máximo un trabajo
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Info("escuchando", "addr", srv.Addr, "hosts_permitidos", limits.AllowedHosts, "max_paginas", limits.MaxPages)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("servidor", "err", err)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}
