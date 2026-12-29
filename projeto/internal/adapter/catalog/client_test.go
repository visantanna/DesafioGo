package catalog

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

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
