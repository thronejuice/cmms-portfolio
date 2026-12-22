// Command api serves the CMMS API.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/thronejuice/cmms-portfolio/api/internal/config"
	"github.com/thronejuice/cmms-portfolio/api/internal/httpapi"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	store, err := repo.Open(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	app := httpapi.New(service.New(store, cfg.SessionTTL), cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- app.Listen(cfg.Addr) }()
	slog.Info("api listening", "addr", cfg.Addr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		return app.ShutdownWithTimeout(20 * time.Second)
	}
}
