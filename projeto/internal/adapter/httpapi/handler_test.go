package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.opentelemetry.io/otel/metric/noop"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/usecase"
)

const validBody = `{
  "product_id": "1b2da7cc-b367-4196-8a78-9cfeec21f587",
  "offer_id": "adc56d77-348c-4bf0-908f-22d402ee715c",
  "category": "HOME",
  "total_monthly_premium_amount": 75.25,
  "total_coverage_amount": 825000.00,
  "coverages": {"Incêndio": 250000.00, "Desastres naturais": 500000.00, "Responsabiliadade civil": 75000.00},
  "assistances": ["Encanador", "Eletricista", "Chaveiro 24h"],
  "customer": {
    "document_number": "36205578900", "name": "John Wick", "type": "NATURAL", "gender": "MALE",
    "date_of_birth": "1973-05-02", "email": "johnwick@gmail.com", "phone_number": 11950503030
  }
}`

var createdAt = time.Date(2024, 5, 22, 20, 37, 17, 0, time.UTC)

// fakeQuotes simula os casos de uso: devolve a cotação recebida ou o erro configurado.
type fakeQuotes struct {
	err    error
	policy *int64
	input  *usecase.CreateQuoteInput
}

func (f *fakeQuotes) Create(_ context.Context, in usecase.CreateQuoteInput) (domain.Quote, error) {
	f.input = &in
	return domain.Quote{
		ID: 22345, Status: domain.QuoteStatusPending, ProductID: in.ProductID, OfferID: in.OfferID, Category: in.Category,
		TotalMonthlyPremiumAmount: in.TotalMonthlyPremiumAmount, TotalCoverageAmount: in.TotalCoverageAmount,
		Coverages: in.Coverages, Assistances: in.Assistances, Customer: in.Customer,
		CreatedAt: createdAt, UpdatedAt: createdAt,
	}, f.err
}

func (f *fakeQuotes) FindByID(_ context.Context, id int64) (domain.Quote, error) {
	return domain.Quote{ID: id, InsurancePolicyID: f.policy}, f.err
}

func send(t *testing.T, fake *fakeQuotes, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	router, err := NewRouter(NewQuoteHandler(fake, fake, slog.New(slog.DiscardHandler)), noop.Meter{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorResponse {
	t.Helper()
	var got errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("resposta de erro não é JSON: %v; corpo: %q", err, rec.Body)
	}
	return got
}

func TestCreateReturnsCreatedQuote(t *testing.T) {
	fake := &fakeQuotes{}
	rec := send(t, fake, http.MethodPost, "/v1/quotes", validBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, esperado 201; corpo: %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Location"); got != "/v1/quotes/22345" {
		t.Errorf("Location = %q", got)
	}
	if want := decimal.RequireFromString("75.25"); !fake.input.TotalMonthlyPremiumAmount.Equal(want) {
		t.Errorf("prêmio = %s, esperado %s", fake.input.TotalMonthlyPremiumAmount, want)
	}

	// A resposta deve repetir a requisição e acrescentar os campos gerados.
	var got, want map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(validBody), &want); err != nil {
		t.Fatal(err)
	}
	want["id"] = 22345.0
	want["insurance_policy_id"] = nil
	want["created_at"] = "2024-05-22T20:37:17Z"
	want["updated_at"] = "2024-05-22T20:37:17Z"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("resposta diferente\nobtido:   %v\nesperado: %v", got, want)
	}
}

func TestCreateRejectsInvalidRequest(t *testing.T) {
	replace := func(old, new string) string {
		if !strings.Contains(validBody, old) {
			t.Fatalf("trecho %q não existe no corpo válido", old)
		}
		return strings.Replace(validBody, old, new, 1)
	}

	tests := []struct {
		name   string
		body   string
		status int
		code   string
		fields []string
	}{
		{"corpo vazio", "", 400, "MALFORMED_JSON", nil},
		{"JSON incompleto", `{"product_id":`, 400, "MALFORMED_JSON", nil},
		{"dados após o JSON", validBody + `{}`, 400, "MALFORMED_JSON", nil},
		{"corpo grande demais", `{"category":"` + strings.Repeat("a", maxBodyBytes) + `"}`, 413, "BODY_TOO_LARGE", nil},
		{"tipo errado", replace(`"HOME"`, `10`), 400, "INVALID_REQUEST", []string{"category"}},
		{"UUID inválido", replace("1b2da7cc-b367-4196-8a78-9cfeec21f587", "abc"), 400, "INVALID_REQUEST", []string{"product_id"}},
		{"valor negativo", replace("75.25", "-75.25"), 400, "INVALID_REQUEST", []string{"total_monthly_premium_amount"}},
		{"três casas decimais", replace("75.25", "75.255"), 400, "INVALID_REQUEST", []string{"total_monthly_premium_amount"}},
		{"expoente gigante", replace("75.25", "1e999999999"), 400, "INVALID_REQUEST", []string{"total_monthly_premium_amount"}},
		{"cobertura inválida", replace("250000.00", "-1"), 400, "INVALID_REQUEST", []string{"coverages.Incêndio"}},
		{"todos os campos ausentes", `{}`, 400, "INVALID_REQUEST", []string{
			"assistances", "category", "coverages", "customer", "offer_id",
			"product_id", "total_coverage_amount", "total_monthly_premium_amount",
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeQuotes{}
			rec := send(t, fake, http.MethodPost, "/v1/quotes", tt.body)
			got := decodeError(t, rec)

			if rec.Code != tt.status || got.Code != tt.code {
				t.Errorf("obtido %d %s, esperado %d %s", rec.Code, got.Code, tt.status, tt.code)
			}
			var fields []string
			for _, v := range got.Violations {
				fields = append(fields, v.Field)
			}
			if !reflect.DeepEqual(fields, tt.fields) {
				t.Errorf("campos = %v, esperado %v", fields, tt.fields)
			}
			if fake.input != nil {
				t.Error("o caso de uso não deveria ser chamado")
			}
		})
	}
}

func TestCreateAcceptsEmptyCustomer(t *testing.T) {
	body := validBody[:strings.Index(validBody, `"customer"`)] + `"customer": {}}`
	if rec := send(t, &fakeQuotes{}, http.MethodPost, "/v1/quotes", body); rec.Code != http.StatusCreated {
		t.Errorf("status = %d, esperado 201: os dados do cliente são livres; corpo: %s", rec.Code, rec.Body)
	}
}

func TestCreateTranslatesUseCaseErrors(t *testing.T) {
	invalid := &domain.ValidationError{Violations: []domain.Violation{
		{Field: "assistances", Message: "primeira"}, {Field: "coverages", Message: "segunda"},
	}}
	tests := []struct {
		name       string
		err        error
		status     int
		code       string
		violations int
	}{
		{"regra violada", fmt.Errorf("create: %w", invalid), 422, "QUOTE_REJECTED", 2},
		{"catálogo fora", fmt.Errorf("create: %w", domain.ErrCatalogUnavailable), 503, "CATALOG_UNAVAILABLE", 0},
		{"erro inesperado", errors.New("senha do banco"), 500, "INTERNAL_ERROR", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := send(t, &fakeQuotes{err: tt.err}, http.MethodPost, "/v1/quotes", validBody)
			got := decodeError(t, rec)

			if rec.Code != tt.status || got.Code != tt.code || len(got.Violations) != tt.violations {
				t.Errorf("obtido %d %+v, esperado %d %s com %d violações", rec.Code, got, tt.status, tt.code, tt.violations)
			}
			if strings.Contains(rec.Body.String(), "senha do banco") {
				t.Error("o erro interno foi exposto ao cliente")
			}
		})
	}
}

func TestGetByID(t *testing.T) {
	policy := int64(756969)
	tests := []struct {
		name   string
		path   string
		err    error
		status int
		want   string
	}{
		{"encontrada", "/v1/quotes/22345", nil, 200, `"insurance_policy_id":756969`},
		{"listas vazias não viram null", "/v1/quotes/22345", nil, 200, `"assistances":[]`},
		{"não encontrada", "/v1/quotes/1", domain.ErrQuoteNotFound, 404, "QUOTE_NOT_FOUND"},
		{"ID não numérico", "/v1/quotes/abc", nil, 400, "INVALID_ID"},
		{"ID zero", "/v1/quotes/0", nil, 400, "INVALID_ID"},
		{"rota inexistente", "/v2/quotes/1", nil, 404, "ROUTE_NOT_FOUND"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := send(t, &fakeQuotes{err: tt.err, policy: &policy}, http.MethodGet, tt.path, "")
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("obtido %d %s, esperado %d com %s", rec.Code, rec.Body, tt.status, tt.want)
			}
		})
	}
}
