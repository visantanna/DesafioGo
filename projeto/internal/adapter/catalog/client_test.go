package catalog

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"insurance-quote-service/internal/domain"
)

var anyID = uuid.MustParse("adc56d77-348c-4bf0-908f-22d402ee715c")

func TestClientTranslatesFailures(t *testing.T) {
	respond := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    error
	}{
		{"404 significa que não existe", respond(404, ""), nil},
		{"500", respond(500, ""), domain.ErrCatalogUnavailable},
		{"status inesperado", respond(401, ""), domain.ErrCatalogUnavailable},
		{"JSON inválido", respond(200, "<html>"), domain.ErrCatalogUnavailable},
		{"timeout", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, domain.ErrCatalogUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(tt.handler)
			defer server.Close()
			client := NewClient(server.URL, 200*time.Millisecond)

			product, err := client.FindProduct(t.Context(), anyID)
			if product != nil || !errors.Is(err, tt.want) {
				t.Errorf("produto = %v, erro = %v, esperado nil e %v", product, err, tt.want)
			}
			offer, err := client.FindOffer(t.Context(), anyID)
			if offer != nil || !errors.Is(err, tt.want) {
				t.Errorf("oferta = %v, erro = %v, esperado nil e %v", offer, err, tt.want)
			}
		})
	}
}

func TestClientReportsConnectionFailure(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()

	if _, err := NewClient(server.URL, time.Second).FindProduct(t.Context(), anyID); !errors.Is(err, domain.ErrCatalogUnavailable) {
		t.Errorf("erro = %v, esperado %v", err, domain.ErrCatalogUnavailable)
	}
}

func TestClientMeasuresDurationByItem(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(previous) })

	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	client := NewClient(server.URL, time.Second)
	if _, err := client.FindProduct(t.Context(), anyID); err != nil {
		t.Fatal(err)
	}
	if _, err := client.FindOffer(t.Context(), anyID); err != nil {
		t.Fatal(err)
	}

	var data metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &data); err != nil {
		t.Fatal(err)
	}
	got := map[string]uint64{}
	for _, point := range findMetric[metricdata.Histogram[float64]](t, data, "http.client.request.duration").DataPoints {
		item, _ := point.Attributes.Value(attribute.Key("catalog.item"))
		got[item.AsString()] = point.Count
	}
	if want := (map[string]uint64{"product": 1, "offer": 1}); !reflect.DeepEqual(got, want) {
		t.Errorf("durações = %v, esperado %v", got, want)
	}
}
