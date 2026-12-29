package httpapi

import (
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// newMetricsMiddleware mede a duração de cada requisição. O nome, a unidade, os
// atributos e as faixas do histograma seguem a convenção do OpenTelemetry para HTTP.
func newMetricsMiddleware(meter metric.Meter) (func(http.Handler) http.Handler, error) {
	duration, err := meter.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of HTTP server requests."),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10),
	)
	if err != nil {
		return nil, fmt.Errorf("create request duration histogram: %w", err)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			response := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(response, r)

			duration.Record(r.Context(), time.Since(start).Seconds(),
				metric.WithAttributes(requestAttributes(r, response.Status())...))
		})
	}, nil
}

// requestAttributes deve ser chamada depois do handler: só então o chi conhece a rota.
func requestAttributes(r *http.Request, status int) []attribute.KeyValue {
	if status == 0 { // o handler não definiu o status, e o net/http responde 200
		status = http.StatusOK
	}
	attributes := []attribute.KeyValue{
		attribute.String("http.request.method", knownMethod(r.Method)),
		attribute.Int("http.response.status_code", status),
	}

	// Usa o padrão da rota (/v1/quotes/{id}), e não a URL: cada URL diferente
	// criaria uma nova série de métricas.
	if route := chi.RouteContext(r.Context()).RoutePattern(); route != "" {
		attributes = append(attributes, attribute.String("http.route", route))
	}
	return attributes
}

// knownMethod agrupa métodos fora do padrão, que o cliente pode inventar livremente.
func knownMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	default:
		return "_OTHER"
	}
}
