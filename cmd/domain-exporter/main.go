package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"

	"github.com/d13410n3/domain-exporter/internal/config"
	"github.com/d13410n3/domain-exporter/internal/exporter"
	"github.com/d13410n3/domain-exporter/internal/probe"
	"github.com/d13410n3/domain-exporter/internal/refresh"
	"github.com/d13410n3/domain-exporter/internal/server"
	"github.com/d13410n3/domain-exporter/internal/state"
)

// version is set at build time with -X main.version.
var version = "dev"

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	logger := newLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store := state.New()
	prober := probe.New(cfg.ProbeTimeout, cfg.FallbackDNS, logger)
	refresher := refresh.New(cfg, prober, store, logger)

	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		exporter.New(store, version),
	)

	go refresher.Run(ctx)

	srv := server.New(cfg.ListenAddr, cfg.ListenPort, registry, store, logger)
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("starting exporter",
			"version", version,
			"addr", cfg.ListenAddr,
			"port", cfg.ListenPort,
			"refresh_interval", cfg.RefreshInterval.String(),
			"static_domains", len(cfg.ExtraDomains),
			"cloudflare", cfg.CloudflareToken != "",
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown requested")
	case err := <-serverErr:
		logger.Error("http server failed", "error", err)
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	switch strings.ToLower(level) {
	case "debug":
		l = slog.LevelDebug
	case "warn", "warning":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}
