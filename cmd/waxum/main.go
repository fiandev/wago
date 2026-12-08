package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/bootstrap"
	"github.com/fiandev/wago/internal/config"
	"github.com/fiandev/wago/internal/httpapi"
	"github.com/fiandev/wago/internal/metrics"
	"github.com/fiandev/wago/internal/store"
	"github.com/fiandev/wago/internal/tui"
)

var version = ""

func main() {
	cli, err := config.ParseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if cli.HelpText != "" {
		fmt.Print(cli.HelpText)
		return
	}

	v := version
	if v == "" {
		v = config.GetVersion()
	}

	if cli.Version != "" {
		fmt.Println(v)
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}
	if version != "" {
		cfg.Version = version
	}

	if cli.Healthcheck {
		if bootstrap.Healthcheck(cfg.Port) {
			os.Exit(0)
		}
		os.Exit(1)
	}

	if err := bootstrap.DropRootPrivileges(cfg.RunAs, []string{
		cfg.WhatsAppStoragePath,
		filepath.Dir(cfg.SQLitePath),
	}); err != nil {
		fmt.Fprintf(os.Stderr, "privilege drop error: %v\n", err)
		os.Exit(1)
	}

	if cfg.WorkerThreadsHint > 0 {
		runtime.GOMAXPROCS(cfg.WorkerThreadsHint)
	}

	logger := config.NewLogger(cfg)
	if cfg.JWTGenerated {
		logger.Warn("JWT_SECRET is not set; using an ephemeral per-process secret")
	}
	if cfg.SuperadminGenerated {
		logger.Warn("SUPERADMIN_TOKEN is not set; generated an ephemeral token for this run")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg)
	if err != nil {
		logger.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()

	if err := db.Migrate(ctx); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}

	tui.PrintLogo()

	bootstrap.CheckFDLimit(logger)
	lock, err := bootstrap.AcquireInstanceLock(cfg.WhatsAppStoragePath)
	if err != nil {
		logger.Error("startup aborted", "error", err)
		os.Exit(1)
	}
	defer func() { _ = lock.Release() }()

	reg := metrics.New()
	application := app.New(cfg, logger, db, reg, v)
	application.StartWorkers(ctx)
	defer application.Shutdown()

	srv := httpapi.NewRouter(application)
	httpSrv := &http.Server{
		Addr:              fmt.Sprintf("0.0.0.0:%d", cfg.Port),
		Handler:           srv.Router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("wago listening", "addr", httpSrv.Addr, "dialect", db.Dialect)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down")
		application.Shutdown()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
		}
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited with error", "error", err)
			os.Exit(1)
		}
	}
}
