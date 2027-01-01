package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"insurance-quote-service/internal/domain"
)

// Finder é a consulta ao catálogo. Client e CachedFinder a implementam, por isso um
// pode envolver o outro sem que o caso de uso perceba (padrão Decorator).
type Finder interface {
	FindProduct(ctx context.Context, id uuid.UUID) (*domain.Product, error)
	FindOffer(ctx context.Context, id uuid.UUID) (*domain.Offer, error)
}

type CacheConfig struct {
	TTL     time.Duration // por quanto tempo um item fica no cache
	Timeout time.Duration // tempo máximo de cada operação no Redis
}

// CachedFinder guarda no Redis os itens encontrados por outro Finder. Uma falha do
// Redis não falha a consulta: ela segue para o Finder original.
type CachedFinder struct {
	next     Finder
	redis    *redis.Client
	config   CacheConfig
	lookups  metric.Int64Counter
	duration metric.Float64Histogram
	logger   *slog.Logger
}

// NewRedisClient cria um cliente que desiste rápido: sem novas tentativas e
// respeitando o prazo do contexto, porque o catálogo é a alternativa ao cache.
func NewRedisClient(address string) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:                  address,
		MaxRetries:            -1,
		ContextTimeoutEnabled: true,
	})
}

func NewCachedFinder(next Finder, client *redis.Client, config CacheConfig, meter metric.Meter, logger *slog.Logger) (*CachedFinder, error) {
	lookups, err := meter.Int64Counter("catalog.cache.lookups",
		metric.WithDescription("Catalog cache lookups by result: hit, miss or error."))
	if err != nil {
		return nil, fmt.Errorf("create cache lookups counter: %w", err)
	}
	// Mesmo nome e faixas da métrica do PostgreSQL, definidos pela convenção do
	// OpenTelemetry para bancos de dados. O atributo db.system.name os separa.
	duration, err := meter.Float64Histogram("db.client.operation.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of database client operations."),
		metric.WithExplicitBucketBoundaries(0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5, 10),
	)
	if err != nil {
		return nil, fmt.Errorf("create cache duration histogram: %w", err)
	}
	return &CachedFinder{
		next: next, redis: client, config: config,
		lookups: lookups, duration: duration, logger: logger,
	}, nil
}

func (f *CachedFinder) FindProduct(ctx context.Context, id uuid.UUID) (*domain.Product, error) {
	var cached productJSON
	result := f.read(ctx, "product", id, &cached)
	if result == hit {
		return cached.toDomain(), nil
	}

	product, err := f.next.FindProduct(ctx, id)
	if err != nil || product == nil {
		return nil, err
	}
	if result == miss {
		f.write(ctx, "product", id, newProductJSON(product))
	}
	return product, nil
}

func (f *CachedFinder) FindOffer(ctx context.Context, id uuid.UUID) (*domain.Offer, error) {
	var cached offerJSON
	result := f.read(ctx, "offer", id, &cached)
	if result == hit {
		return cached.toDomain(), nil
	}

	offer, err := f.next.FindOffer(ctx, id)
	if err != nil || offer == nil {
		return nil, err
	}
	if result == miss {
		f.write(ctx, "offer", id, newOfferJSON(offer))
	}
	return offer, nil
}

type lookupResult string

const (
	hit    lookupResult = "hit"
	miss   lookupResult = "miss"
	failed lookupResult = "error" // o Redis não respondeu: nem vale tentar gravar depois
)

func (f *CachedFinder) read(ctx context.Context, item string, id uuid.UUID, dst any) lookupResult {
	result := f.lookup(ctx, item, id, dst)
	f.lookups.Add(ctx, 1, metric.WithAttributes(
		attribute.String("catalog.item", item),
		attribute.String("cache.result", string(result)),
	))
	return result
}

func (f *CachedFinder) lookup(ctx context.Context, item string, id uuid.UUID, dst any) lookupResult {
	redisCtx, cancel := context.WithTimeout(ctx, f.config.Timeout)
	defer cancel()

	start := time.Now()
	data, err := f.redis.Get(redisCtx, cacheKey(item, id)).Bytes()
	f.recordDuration(ctx, "GET", start)
	switch {
	case errors.Is(err, redis.Nil):
		return miss
	case err != nil:
		f.logger.WarnContext(ctx, "catalog cache read failed", "item", item, "error", err)
		return failed
	}

	if err := json.Unmarshal(data, dst); err != nil {
		f.logger.WarnContext(ctx, "catalog cache entry is invalid", "item", item, "error", err)
		return miss // a gravação seguinte substitui o valor inválido
	}
	return hit
}

func (f *CachedFinder) write(ctx context.Context, item string, id uuid.UUID, value any) {
	data, err := json.Marshal(value)
	if err == nil {
		redisCtx, cancel := context.WithTimeout(ctx, f.config.Timeout)
		defer cancel()
		start := time.Now()
		err = f.redis.Set(redisCtx, cacheKey(item, id), data, f.config.TTL).Err()
		f.recordDuration(ctx, "SET", start)
	}
	if err != nil {
		f.logger.WarnContext(ctx, "catalog cache write failed", "item", item, "error", err)
	}
}

func (f *CachedFinder) recordDuration(ctx context.Context, operation string, start time.Time) {
	f.duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(
		attribute.String("db.system.name", "redis"),
		attribute.String("db.operation.name", operation),
	))
}

// cacheKey inclui a versão do formato: mudá-la descarta os valores antigos em um deploy.
func cacheKey(item string, id uuid.UUID) string {
	return "catalog:v1:" + item + ":" + id.String()
}
