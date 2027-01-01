package catalog

import (
	"context"
	"log/slog"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"insurance-quote-service/internal/domain"
)

var (
	testProduct = &domain.Product{ID: anyID, Active: true}
	testOffer   = &domain.Offer{
		ID: anyID, ProductID: uuid.MustParse("1b2da7cc-b367-4196-8a78-9cfeec21f587"), Active: true,
		Coverages:        map[string]decimal.Decimal{"Incêndio": decimal.RequireFromString("500000.1")},
		Assistances:      []string{"Encanador"},
		MinPremiumAmount: decimal.RequireFromString("50"),
		MaxPremiumAmount: decimal.RequireFromString("100.74"),
	}
)

// countingFinder conta quantas consultas chegam ao catálogo.
type countingFinder struct {
	product *domain.Product
	offer   *domain.Offer
	err     error
	calls   int
}

func (f *countingFinder) FindProduct(context.Context, uuid.UUID) (*domain.Product, error) {
	f.calls++
	return f.product, f.err
}

func (f *countingFinder) FindOffer(context.Context, uuid.UUID) (*domain.Offer, error) {
	f.calls++
	return f.offer, f.err
}

func newTestCache(t *testing.T, next Finder, client *redis.Client) (*CachedFinder, *sdkmetric.ManualReader) {
	t.Helper()
	t.Cleanup(func() { _ = client.Close() })
	reader := sdkmetric.NewManualReader()
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")

	cache, err := NewCachedFinder(next, client, CacheConfig{TTL: time.Minute, Timeout: 200 * time.Millisecond}, meter, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return cache, reader
}

func findMetric[T metricdata.Aggregation](t *testing.T, data metricdata.ResourceMetrics, name string) T {
	t.Helper()
	for _, scope := range data.ScopeMetrics {
		for _, metric := range scope.Metrics {
			if metric.Name == name {
				return metric.Data.(T)
			}
		}
	}
	t.Fatalf("métrica %s não encontrada", name)
	panic("inalcançável")
}

// redisCalls devolve quantas durações foram medidas em cada operação do Redis.
func redisCalls(t *testing.T, reader *sdkmetric.ManualReader) map[string]uint64 {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &data); err != nil {
		t.Fatal(err)
	}
	counts := map[string]uint64{}
	for _, point := range findMetric[metricdata.Histogram[float64]](t, data, "db.client.operation.duration").DataPoints {
		operation, _ := point.Attributes.Value(attribute.Key("db.operation.name"))
		counts[operation.AsString()] = point.Count
	}
	return counts
}

// lookups devolve as consultas contadas na métrica, por item e resultado.
func lookups(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &data); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, point := range findMetric[metricdata.Sum[int64]](t, data, "catalog.cache.lookups").DataPoints {
		item, _ := point.Attributes.Value(attribute.Key("catalog.item"))
		result, _ := point.Attributes.Value(attribute.Key("cache.result"))
		counts[item.AsString()+" "+result.AsString()] = point.Value
	}
	return counts
}

func TestCacheFallsBackToCatalogWhenRedisFails(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close() // aceita conexões, mas nunca responde

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()

	for name, address := range map[string]string{
		"Redis travado": listener.Addr().String(), "Redis fora do ar": closed.Addr().String(),
	} {
		t.Run(name, func(t *testing.T) {
			next := &countingFinder{product: testProduct, offer: testOffer}
			cache, reader := newTestCache(t, next, NewRedisClient(address))
			start := time.Now()

			product, err := cache.FindProduct(t.Context(), anyID)
			if err != nil || product != testProduct {
				t.Errorf("produto = %v, erro = %v", product, err)
			}
			offer, err := cache.FindOffer(t.Context(), anyID)
			if err != nil || offer != testOffer {
				t.Errorf("oferta = %v, erro = %v", offer, err)
			}

			if elapsed := time.Since(start); elapsed > time.Second {
				t.Errorf("duração = %s: o Redis atrasou demais a consulta", elapsed)
			}
			if got, want := lookups(t, reader), (map[string]int64{"product error": 1, "offer error": 1}); !reflect.DeepEqual(got, want) {
				t.Errorf("métrica = %v, esperado %v", got, want)
			}
			// As falhas também entram na duração: um Redis lento aparece no painel.
			if got, want := redisCalls(t, reader), (map[string]uint64{"GET": 2}); !reflect.DeepEqual(got, want) {
				t.Errorf("durações = %v, esperado %v", got, want)
			}
		})
	}
}
