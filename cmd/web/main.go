package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"webAnalyzer/internal/fetch"
	"webAnalyzer/internal/web"
)

const (
	listenAddress   = "127.0.0.1:8080"
	shutdownTimeout = 10 * time.Second
)

func serverAddress() string {
	if address := os.Getenv("HTTP_ADDR"); address != "" {
		return address
	}

	return listenAddress
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)

	err := run(ctx, logger)
	stop()

	if err != nil {
		logger.Error("application stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	fetcher, err := fetch.NewWithTimeout(cfg.PageTimeout)
	if err != nil {
		return fmt.Errorf("initialize fetch client: %w", err)
	}
	defer fetcher.CloseIdleConnections()

	handler, err := web.NewHandlerWithTimeout(
		logger,
		fetcher,
		cfg.AnalysisTimeout,
	)
	if err != nil {
		return fmt.Errorf("initialize web handler: %w", err)
	}

	server := &http.Server{
		Addr:              serverAddress(),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       serverReadTimeout,
		WriteTimeout:      cfg.serverWriteTimeout(),
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	serverErrors := make(chan error, 1)

	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	logger.Info(
		"starting HTTP server",
		"address", server.Addr,
		"page_timeout", cfg.PageTimeout,
		"analysis_timeout", cfg.AnalysisTimeout,
		"write_timeout", server.WriteTimeout,
	)

	select {
	case err := <-serverErrors:
		return serverError(err)

	case <-ctx.Done():
		logger.Info("shutting down HTTP server")
	}

	// Shutdown needs a fresh context because the signal context is canceled.
	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		shutdownTimeout,
	)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		closeErr := server.Close()
		<-serverErrors

		return errors.Join(
			fmt.Errorf("graceful shutdown: %w", err),
			closeErr,
		)
	}

	if err := serverError(<-serverErrors); err != nil {
		return err
	}

	logger.Info("HTTP server stopped")
	return nil
}

func serverError(err error) error {
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return fmt.Errorf("HTTP server: %w", err)
}
