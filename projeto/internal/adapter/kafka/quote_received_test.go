package kafka

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"insurance-quote-service/internal/domain"
)

// O teste compara o JSON inteiro: qualquer mudança no contrato, inclusive um dado do
// cliente incluído por engano, precisa ser intencional.
func TestNewQuoteReceived(t *testing.T) {
	message, err := NewQuoteReceived(domain.Quote{
		ID:                        22345,
		Status:                    domain.QuoteStatusPending,
		ProductID:                 uuid.MustParse("1b2da7cc-b367-4196-8a78-9cfeec21f587"),
		OfferID:                   uuid.MustParse("adc56d77-348c-4bf0-908f-22d402ee715c"),
		Category:                  "HOME",
		TotalMonthlyPremiumAmount: decimal.RequireFromString("75.25"),
		TotalCoverageAmount:       decimal.RequireFromString("250000"),
		Coverages:                 map[string]decimal.Decimal{"Incêndio": decimal.RequireFromString("250000")},
		Customer:                  domain.Customer{DocumentNumber: "36205578900", Name: "John Wick"},
		CreatedAt:                 time.Date(2024, 5, 22, 20, 37, 17, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}

	if message.Topic != "insurance-quote-received" || message.Key != "22345" {
		t.Errorf("tópico = %q, chave = %q", message.Topic, message.Key)
	}

	var got, want any
	if err := json.Unmarshal(message.Payload, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{
		"version": 1,
		"quote_id": 22345,
		"product_id": "1b2da7cc-b367-4196-8a78-9cfeec21f587",
		"offer_id": "adc56d77-348c-4bf0-908f-22d402ee715c",
		"category": "HOME",
		"total_monthly_premium_amount": 75.25,
		"total_coverage_amount": 250000.00,
		"coverages": {"Incêndio": 250000.00},
		"assistances": [],
		"created_at": "2024-05-22T20:37:17Z"
	}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mensagem = %s", message.Payload)
	}
}
