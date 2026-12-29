package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"insurance-quote-service/internal/domain"
)

type panickingFinder struct{}

func (panickingFinder) FindByID(context.Context, int64) (domain.Quote, error) {
	panic("falha simulada")
}

func TestMetricsRecordEveryRoute(t *testing.T) {
	tests := []struct {
		name     string
		method   string
		paths    []string
		body     string
		finder   QuoteFinder
		wantAttr []attribute.KeyValue
	}{
		{"criação", http.MethodPost, []string{"/v1/quotes"}, validBody, &fakeQuotes{}, []attribute.KeyValue{
			attribute.String("http.request.method", "POST"), attribute.Int("http.response.status_code", 201),
			attribute.String("http.route", "/v1/quotes")}},
		{"IDs diferentes ficam na mesma série", http.MethodGet, []string{"/v1/quotes/1", "/v1/quotes/2"}, "", &fakeQuotes{}, []attribute.KeyValue{
			attribute.String("http.request.method", "GET"), attribute.Int("http.response.status_code", 200),
			attribute.String("http.route", "/v1/quotes/{id}")}},
		{"requisição inválida", http.MethodPost, []string{"/v1/quotes"}, "{}", &fakeQuotes{}, []attribute.KeyValue{
			attribute.String("http.request.method", "POST"), attribute.Int("http.response.status_code", 400),
			attribute.String("http.route", "/v1/quotes")}},
		{"panic conta como erro 500", http.MethodGet, []string{"/v1/quotes/1"}, "", panickingFinder{}, []attribute.KeyValue{
			attribute.String("http.request.method", "GET"), attribute.Int("http.response.status_code", 500),
			attribute.String("http.route", "/v1/quotes/{id}")}},
		{"rotas inexistentes não viram séries novas", http.MethodGet, []string{"/a", "/b"}, "", &fakeQuotes{}, []attribute.KeyValue{
			attribute.String("http.request.method", "GET"), attribute.Int("http.response.status_code", 404)}},
		{"método inventado", "ABC", []string{"/a"}, "", &fakeQuotes{}, []attribute.KeyValue{
			attribute.String("http.request.method", "_OTHER"), attribute.Int("http.response.status_code", 405)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := sdkmetric.NewManualReader()
			meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")
			router, err := NewRouter(NewQuoteHandler(&fakeQuotes{}, tt.finder, slog.New(slog.DiscardHandler)), meter)
			if err != nil {
				t.Fatal(err)
			}

			for _, path := range tt.paths {
				router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(tt.method, path, strings.NewReader(tt.body)))
			}

			var data metricdata.ResourceMetrics
			if err := reader.Collect(context.Background(), &data); err != nil {
				t.Fatal(err)
			}
			metric := data.ScopeMetrics[0].Metrics[0]
			if metric.Name != "http.server.request.duration" || metric.Unit != "s" {
				t.Errorf("métrica = %s (%s)", metric.Name, metric.Unit)
			}
			points := metric.Data.(metricdata.Histogram[float64]).DataPoints
			if len(points) != 1 {
				t.Fatalf("séries = %d, esperado 1", len(points))
			}
			if want := attribute.NewSet(tt.wantAttr...); !points[0].Attributes.Equals(&want) {
				t.Errorf("atributos = %v, esperado %v", points[0].Attributes.ToSlice(), want.ToSlice())
			}
			if points[0].Count != uint64(len(tt.paths)) {
				t.Errorf("medições = %d, esperado %d", points[0].Count, len(tt.paths))
			}
		})
	}
}
