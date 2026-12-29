// Command api sobe o serviço de cotação de seguros.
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

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"

	"insurance-quote-service/internal/adapter/catalog"
	"insurance-quote-service/internal/adapter/httpapi"
	"insurance-quote-service/internal/adapter/postgres"
	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/platform/config"
	"insurance-quote-service/internal/platform/telemetry"
	"insurance-quote-service/internal/usecase"
)

const (
	serviceName     = "insurance-quote-service"
	shutdownTimeout = 10 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}

// run monta as dependências e atende até receber um sinal de encerramento.
func run() (err error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger, shutdownTelemetry, err := telemetry.Setup(ctx, serviceName)
	if err != nil {
		return fmt.Errorf("set up telemetry: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		err = errors.Join(err, shutdownTelemetry(shutdownCtx))
	}()

	pool, err := newDatabasePool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	redisClient := catalog.NewRedisClient(cfg.RedisAddress)
	defer redisClient.Close()

	meter := otel.Meter(serviceName)
	cachedCatalog, err := catalog.NewCachedFinder(
		catalog.NewClient(cfg.CatalogURL, cfg.CatalogTimeout),
		redisClient,
		catalog.CacheConfig{TTL: cfg.CacheTTL, Timeout: cfg.CacheTimeout},
		meter,
		logger,
	)
	if err != nil {
		return err
	}

	quotes := postgres.NewQuoteRepository(pool)
	router, err := httpapi.NewRouter(httpapi.NewQuoteHandler(
		usecase.NewCreateQuote(cachedCatalog, domain.NewQuoteValidator(), quotes),
		usecase.NewFindQuote(quotes),
		logger,
	), meter)
	if err != nil {
		return err
	}

	return serve(ctx, cfg.HTTPAddress, router, logger)
}

func newDatabasePool(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	cfg.ConnConfig.Tracer = otelpgx.NewTracer()

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	return pool, nil
}

// serve atende até o contexto ser cancelado e então espera as requisições em andamento.
func serve(ctx context.Context, address string, handler http.Handler, logger *slog.Logger) error {
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
	}

	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	logger.Info("service started", "address", address)

	select {
	case err := <-failed:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		logger.Info("service stopping")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down HTTP server: %w", err)
	}
	return nil
}
