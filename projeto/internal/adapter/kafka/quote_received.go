// Package kafka define as mensagens do serviço e as publica no Kafka.
package kafka

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/platform/outbox"
)

const (
	quoteReceivedTopic   = "insurance-quote-received"
	quoteReceivedVersion = 1
)

// quoteReceivedJSON é o contrato público do evento. Não leva dados do cliente, porque
// várias áreas podem ler o tópico. Só recebe mudanças compatíveis.
type quoteReceivedJSON struct {
	Version                   int                    `json:"version"`
	QuoteID                   int64                  `json:"quote_id"`
	ProductID                 string                 `json:"product_id"`
	OfferID                   string                 `json:"offer_id"`
	Category                  string                 `json:"category"`
	TotalMonthlyPremiumAmount json.Number            `json:"total_monthly_premium_amount"`
	TotalCoverageAmount       json.Number            `json:"total_coverage_amount"`
	Coverages                 map[string]json.Number `json:"coverages"`
	Assistances               []string               `json:"assistances"`
	CreatedAt                 time.Time              `json:"created_at"`
}

// NewQuoteReceived cria a mensagem de uma cotação já gravada. A chave é o ID da
// cotação, o que mantém na mesma partição os eventos dela.
func NewQuoteReceived(q domain.Quote) (outbox.Message, error) {
	coverages := make(map[string]json.Number, len(q.Coverages))
	for name, value := range q.Coverages {
		coverages[name] = formatAmount(value)
	}

	payload, err := json.Marshal(quoteReceivedJSON{
		Version:                   quoteReceivedVersion,
		QuoteID:                   q.ID,
		ProductID:                 q.ProductID.String(),
		OfferID:                   q.OfferID.String(),
		Category:                  q.Category,
		TotalMonthlyPremiumAmount: formatAmount(q.TotalMonthlyPremiumAmount),
		TotalCoverageAmount:       formatAmount(q.TotalCoverageAmount),
		Coverages:                 coverages,
		Assistances:               append([]string{}, q.Assistances...), // [] em vez de null
		CreatedAt:                 q.CreatedAt.UTC(),
	})
	if err != nil {
		return outbox.Message{}, fmt.Errorf("encode quote received: %w", err)
	}
	return outbox.Message{Topic: quoteReceivedTopic, Key: strconv.FormatInt(q.ID, 10), Payload: payload}, nil
}

func formatAmount(value decimal.Decimal) json.Number {
	return json.Number(value.StringFixed(2))
}
