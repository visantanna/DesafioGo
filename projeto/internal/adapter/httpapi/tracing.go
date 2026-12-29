package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
)

// tracing cria um trace por requisição, ou continua o trace recebido de quem chamou.
func tracing(next http.Handler) http.Handler {
	named := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		// Só depois do handler o chi conhece a rota.
		trace.SpanFromContext(r.Context()).SetName(spanName("", r))
	})
	return otelhttp.NewHandler(named, "http.server",
		otelhttp.WithSpanNameFormatter(spanName),
		otelhttp.WithMeterProvider(noop.NewMeterProvider()), // a duração já é medida em metrics.go
	)
}

func spanName(_ string, r *http.Request) string {
	if route := chi.RouteContext(r.Context()).RoutePattern(); route != "" {
		return knownMethod(r.Method) + " " + route
	}
	return knownMethod(r.Method)
}
