// Package server wires the HTTP server, background jobs and graceful shutdown.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"assetkit/internal/api"
	"assetkit/internal/auth"
	"assetkit/internal/backup"
	"assetkit/internal/config"
	"assetkit/internal/store"
)

// Run starts the HTTP server and background jobs until the context is done.
func Run(ctx context.Context, db *store.DB, cfg *config.Config, version string) error {
	apiServer := api.New(db, cfg, version)
	routes := apiServer.Handler()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Health checks stay available even while shutting down.
		routes.ServeHTTP(w, r)
	})
	httpServer := &http.Server{
		Addr:              cfg.BindAddress(),
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       time.Duration(cfg.Server.ReadTimeoutSec) * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	lockPath := filepath.Join(cfg.Storage.DataDir, ".assetkit-running")
	_ = os.MkdirAll(cfg.Storage.DataDir, 0o755)
	if err := os.WriteFile(lockPath, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		slog.Warn("could not write runtime lock file", "error", err)
	}
	defer os.Remove(lockPath)

	var wg sync.WaitGroup
	bgCtx, cancelBackground := context.WithCancel(ctx)
	defer cancelBackground()

	wg.Add(1)
	go func() {
		defer wg.Done()
		scheduler(bgCtx, db, cfg, version)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		housekeeping(bgCtx, db, cfg)
	}()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("AssetKit listening", "address", httpServer.Addr, "version", version)
		listener, err := net.Listen("tcp", httpServer.Addr)
		if err != nil {
			errCh <- err
			return
		}
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown requested")
	case err := <-errCh:
		if err != nil {
			cancelBackground()
			return err
		}
	}
	cancelBackground()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Warn("http shutdown incomplete", "error", err)
		_ = httpServer.Close()
	}
	wg.Wait()
	slog.Info("shutdown complete")
	return nil
}

// scheduler triggers automatic backups according to the configured cron
// expression. It runs a cheap check every 30 seconds.
func scheduler(ctx context.Context, db *store.DB, cfg *config.Config, version string) {
	if !cfg.Backup.Enabled || cfg.Backup.Schedule == "" {
		return
	}
	spec, err := auth.ParseCron(cfg.Backup.Schedule)
	if err != nil {
		slog.Error("invalid backup schedule", "schedule", cfg.Backup.Schedule, "error", err)
		return
	}
	var mu sync.Mutex
	lastRun := ""
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			now = now.Local()
			key := now.Format("2006-01-02T15:04")
			if key == lastRun || !spec.Matches(now) {
				continue
			}
			lastRun = key
			mu.Lock()
			go func() {
				defer mu.Unlock()
				runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
				defer cancel()
				path, err := backup.Create(runCtx, db, cfg, version)
				if err != nil {
					slog.Error("automatic backup failed", "error", err)
					return
				}
				slog.Info("automatic backup created", "file", path)
				if err := backup.Prune(cfg.BackupsPath(), cfg.Backup.RetentionCount); err != nil {
					slog.Warn("backup retention cleanup failed", "error", err)
				}
			}()
		}
	}
}

// housekeeping removes expired sessions and old history entries.
func housekeeping(ctx context.Context, db *store.DB, cfg *config.Config) {
	run := func() {
		now := time.Now().UTC()
		_, _ = db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now.Format(time.RFC3339))
		if cfg.History.RetentionDays > 0 {
			cutoff := now.AddDate(0, 0, -cfg.History.RetentionDays).Format(time.RFC3339)
			if _, err := db.ExecContext(ctx, `DELETE FROM history WHERE changed_at < ?`, cutoff); err != nil {
				slog.Warn("history cleanup failed", "error", err)
			}
		}
	}
	run()
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
