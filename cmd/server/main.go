package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"trello-rustico/internal/attachment"
	"trello-rustico/internal/auth"
	"trello-rustico/internal/board"
	"trello-rustico/internal/card"
	"trello-rustico/internal/config"
	"trello-rustico/internal/httpapi"
	"trello-rustico/internal/relation"
	"trello-rustico/internal/store"
	"trello-rustico/internal/tasktree"
	"trello-rustico/web"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load(os.Args[1:], os.Getenv)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		logger.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	jsonStore, err := store.NewJSONStore(cfg.DataDir)
	if err != nil {
		logger.Error("failed to initialize JSON store", "data_dir", cfg.DataDir, "error", err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := jsonStore.Close(); closeErr != nil {
			logger.Error("failed to close JSON store", "error", closeErr)
		}
	}()

	uploadsDir := filepath.Join(cfg.DataDir, "uploads")
	fileStore, err := store.NewFileStore(uploadsDir)
	if err != nil {
		logger.Error("failed to initialize file store", "uploads_dir", uploadsDir, "error", err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := fileStore.Close(); closeErr != nil {
			logger.Error("failed to close file store", "error", closeErr)
		}
	}()

	hasher, err := auth.NewHasher(cfg.PBKDF2Iterations)
	if err != nil {
		logger.Error("failed to initialize password hasher", "error", err)
		os.Exit(1)
	}

	if cfg.SeedDemo {
		seeded, err := store.SeedDemo(jsonStore, hasher.Hash, time.Now)
		if err != nil {
			logger.Error("failed to seed demo workspace", "error", err)
			os.Exit(1)
		}
		if seeded {
			logger.Info("seeded demo workspace", "email", store.DemoUserEmail)
		}
	}

	clock := func() time.Time { return time.Now().UTC() }
	authService := auth.NewService(jsonStore, hasher, auth.Config{
		IdleWarning: cfg.IdleWarning(),
		IdleGrace:   cfg.IdleGrace(),
		Clock:       clock,
	})
	rateLimiter := auth.NewLoginRateLimiter(cfg.LoginRateLimit, clock)

	kanban := &httpapi.KanbanRegistrar{
		Boards:      board.NewService(jsonStore, fileStore, clock),
		Cards:       card.NewService(jsonStore, fileStore, clock),
		Attachments: attachment.NewService(jsonStore, fileStore, cfg.MaxUploadBytes, clock),
		Tasks:       tasktree.NewService(jsonStore, clock),
		Relations:   relation.NewService(jsonStore, clock),
	}

	apiServer := httpapi.NewServer(httpapi.Options{
		AuthService:    authService,
		RateLimiter:    rateLimiter,
		Logger:         logger,
		Clock:          clock,
		StaticFS:       web.FS,
		CookieSecure:   cfg.CookieSecure,
		MaxUploadBytes: cfg.MaxUploadBytes,
		Registrars:     []httpapi.RouteRegistrar{kanban},
	})

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		logger.Error("failed to bind TCP listener", "addr", cfg.Addr, "error", err)
		os.Exit(1)
	}

	boundAddr := ln.Addr().String()
	fmt.Fprintf(os.Stdout, "listening on http://%s\n", boundAddr)
	logger.Info("server started", "url", "http://"+boundAddr, "data_dir", cfg.DataDir)

	srv := &http.Server{
		Handler:           apiServer,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErrCh := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			serveErrCh <- serveErr
		}
		close(serveErrCh)
	}()

	select {
	case serveErr := <-serveErrCh:
		if serveErr != nil {
			logger.Error("http server error", "error", serveErr)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
			os.Exit(1)
		}
		logger.Info("server stopped cleanly")
	}
}
