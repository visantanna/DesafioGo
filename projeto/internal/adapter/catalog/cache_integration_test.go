//go:build integration

package catalog

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"insurance-quote-service/internal/domain"
)

func newTestRedis(t *testing.T) *redis.Client {
	t.Helper()
	container, err := testcontainers.Run(t.Context(), "redis:7-alpine",
		testcontainers.WithExposedPorts("6379/tcp"),
		testcontainers.WithWaitStrategy(wait.ForLog("Ready to accept connections")),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("subir o Redis: %v", err)
	}
	address, err := container.PortEndpoint(t.Context(), "6379/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	return NewRedisClient(address)
}

func TestCacheWithRedis(t *testing.T) {
	ctx := t.Context()
	client := newTestRedis(t)
	// A primeira conexão no Docker pode passar do timeout curto do cache.
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	next := &countingFinder{product: testProduct, offer: testOffer}
	cache, reader := newTestCache(t, next, client)

	for range 2 {
		product, err := cache.FindProduct(ctx, anyID)
		if err != nil || !reflect.DeepEqual(product, testProduct) {
			t.Errorf("produto = %+v, erro = %v", product, err)
		}
		offer, err := cache.FindOffer(ctx, anyID)
		if err != nil || !reflect.DeepEqual(newOfferText(offer), newOfferText(testOffer)) {
			t.Errorf("oferta = %+v, erro = %v", offer, err)
		}
	}
	if next.calls != 2 {
		t.Errorf("consultas ao catálogo = %d, esperado 2: a repetição deve vir do cache", next.calls)
	}
	want := map[string]int64{"product miss": 1, "product hit": 1, "offer miss": 1, "offer hit": 1}
	if got := lookups(t, reader); !reflect.DeepEqual(got, want) {
		t.Errorf("métrica = %v, esperado %v", got, want)
	}
	if ttl := client.TTL(ctx, cacheKey("offer", anyID)).Val(); ttl <= 0 || ttl > time.Minute {
		t.Errorf("TTL = %s, esperado até 1m", ttl)
	}

	t.Run("valor inválido é substituído", func(t *testing.T) {
		client.Set(ctx, cacheKey("product", anyID), "{", time.Minute)
		if product, err := cache.FindProduct(ctx, anyID); err != nil || product == nil {
			t.Fatalf("produto = %v, erro = %v", product, err)
		}
		if got := client.Get(ctx, cacheKey("product", anyID)).Val(); got == "{" {
			t.Error("o valor inválido continua no cache")
		}
	})

	t.Run("item inexistente e falha não são guardados", func(t *testing.T) {
		client.FlushDB(ctx)
		missing, _ := newTestCache(t, &countingFinder{}, NewRedisClient(client.Options().Addr))
		if product, err := missing.FindProduct(ctx, anyID); product != nil || err != nil {
			t.Errorf("produto = %v, erro = %v, esperado nil e nil", product, err)
		}
		down, _ := newTestCache(t, &countingFinder{err: domain.ErrCatalogUnavailable}, NewRedisClient(client.Options().Addr))
		if _, err := down.FindOffer(ctx, anyID); !errors.Is(err, domain.ErrCatalogUnavailable) {
			t.Errorf("erro = %v, esperado %v", err, domain.ErrCatalogUnavailable)
		}
		if size := client.DBSize(ctx).Val(); size != 0 {
			t.Errorf("itens no cache = %d, esperado 0", size)
		}
	})
}

// newOfferText compara os decimais pelo valor: a representação interna pode variar.
func newOfferText(o *domain.Offer) map[string]any {
	return map[string]any{
		"id": o.ID, "product": o.ProductID, "active": o.Active, "assistances": o.Assistances,
		"coverage": o.Coverages["Incêndio"].String(), "coverages": len(o.Coverages),
		"min": o.MinPremiumAmount.String(), "max": o.MaxPremiumAmount.String(),
	}
}
