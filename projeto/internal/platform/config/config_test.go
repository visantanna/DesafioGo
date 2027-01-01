package config

import (
	"strings"
	"testing"
	"time"
)

func setEnv(t *testing.T, values map[string]string) {
	t.Helper()
	for _, name := range []string{"HTTP_ADDRESS", "DATABASE_URL", "REDIS_ADDRESS", "CATALOG_URL", "CATALOG_TIMEOUT", "CACHE_TTL", "CACHE_TIMEOUT", "KAFKA_BROKERS", "OUTBOX_INTERVAL"} {
		t.Setenv(name, values[name])
	}
}

func TestLoad(t *testing.T) {
	setEnv(t, map[string]string{"DATABASE_URL": "db", "REDIS_ADDRESS": "redis", "CATALOG_URL": "catalog", "KAFKA_BROKERS": "kafka", "CACHE_TTL": "30s"})

	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := Config{HTTPAddress: ":8080", DatabaseURL: "db", RedisAddress: "redis", CatalogURL: "catalog",
		CatalogTimeout: 2 * time.Second, CacheTTL: 30 * time.Second, CacheTimeout: 100 * time.Millisecond,
		KafkaBrokers: "kafka", OutboxInterval: time.Second}
	if got != want {
		t.Errorf("configuração = %+v, esperado %+v", got, want)
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	setEnv(t, map[string]string{"CACHE_TTL": "0s", "CATALOG_TIMEOUT": "rápido"})

	_, err := Load()
	if err == nil {
		t.Fatal("esperado erro de configuração")
	}
	for _, name := range []string{"DATABASE_URL", "REDIS_ADDRESS", "CATALOG_URL", "KAFKA_BROKERS", "CACHE_TTL", "CATALOG_TIMEOUT"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("o erro não menciona %s: %v", name, err)
		}
	}
}
