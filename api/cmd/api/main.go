// Command api serves the CMMS API.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/thronejuice/cmms-portfolio/api/internal/config"
	"github.com/thronejuice/cmms-portfolio/api/internal/httpapi"
	"github.com/thronejuice/cmms-portfolio/api/internal/jobs"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
	"github.com/thronejuice/cmms-portfolio/api/internal/storage"
)

func main() {
	time.Local = time.UTC // every time in a response is UTC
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
	files, err := storage.NewDisk(cfg.FilesDir)
	if err != nil {
		return fmt.Errorf("FILES_DIR: %w", err)
	}
	svc := service.New(store, files, cfg.SessionTTL)
	app := httpapi.New(svc, cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var background sync.WaitGroup
	defer background.Wait() // before the database closes
	defer stop()
	background.Go(func() {
		jobs.Run(ctx,
			jobs.Job{Name: "sla_alerts", Every: 30 * time.Second, Run: func(ctx context.Context) (int64, error) {
				n, err := svc.SendSLAAlerts(ctx)
				return int64(n), err
			}},
			jobs.Job{Name: "clean_up", Every: time.Hour, Run: svc.CleanUp})
	})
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
