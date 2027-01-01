// Package config lê a configuração da aplicação das variáveis de ambiente.
package config

import (
	"errors"
	"fmt"
	"os"
	"time"
)

type Config struct {
	HTTPAddress    string
	DatabaseURL    string
	RedisAddress   string
	CatalogURL     string
	CatalogTimeout time.Duration
	CacheTTL       time.Duration
	CacheTimeout   time.Duration
	KafkaBrokers   string // endereços separados por vírgula
	OutboxInterval time.Duration
}

// Load devolve todos os problemas encontrados de uma vez, para que a configuração
// seja corrigida em uma única tentativa.
func Load() (Config, error) {
	var errs []error

	required := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
		return value
	}
	duration := func(name string, fallback time.Duration) time.Duration {
		text := os.Getenv(name)
		if text == "" {
			return fallback
		}
		value, err := time.ParseDuration(text)
		if err != nil || value <= 0 {
			errs = append(errs, fmt.Errorf("%s must be a positive duration such as 500ms, got %q", name, text))
		}
		return value
	}

	config := Config{
		HTTPAddress:    ":8080",
		DatabaseURL:    required("DATABASE_URL"),
		RedisAddress:   required("REDIS_ADDRESS"),
		CatalogURL:     required("CATALOG_URL"),
		CatalogTimeout: duration("CATALOG_TIMEOUT", 2*time.Second),
		CacheTTL:       duration("CACHE_TTL", 5*time.Minute),
		CacheTimeout:   duration("CACHE_TIMEOUT", 100*time.Millisecond),
		KafkaBrokers:   required("KAFKA_BROKERS"),
		OutboxInterval: duration("OUTBOX_INTERVAL", time.Second),
	}
	if address := os.Getenv("HTTP_ADDRESS"); address != "" {
		config.HTTPAddress = address
	}
	return config, errors.Join(errs...)
}
