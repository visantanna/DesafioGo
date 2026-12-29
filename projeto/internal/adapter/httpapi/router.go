// Package httpapi expõe os casos de uso de cotação como API REST.
package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel/metric"
)

func NewRouter(quotes *QuoteHandler, meter metric.Meter) (http.Handler, error) {
	metrics, err := newMetricsMiddleware(meter)
	if err != nil {
		return nil, err
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(tracing)
	r.Use(metrics) // antes do Recoverer, para medir também as requisições com panic
	r.Use(middleware.Recoverer)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "ROUTE_NOT_FOUND", "rota não encontrada", nil)
	})

	r.Route("/v1", func(r chi.Router) {
		r.Route("/quotes", func(r chi.Router) {
			r.Post("/", quotes.Create)
			r.Get("/{id}", quotes.GetByID)
		})
	})

	return r, nil
}
