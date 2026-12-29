package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/shopspring/decimal"

	"insurance-quote-service/internal/domain"
)

type quoteResponse struct {
	ID                        int64                  `json:"id"`
	InsurancePolicyID         *int64                 `json:"insurance_policy_id"`
	ProductID                 string                 `json:"product_id"`
	OfferID                   string                 `json:"offer_id"`
	Category                  string                 `json:"category"`
	CreatedAt                 time.Time              `json:"created_at"`
	UpdatedAt                 time.Time              `json:"updated_at"`
	TotalMonthlyPremiumAmount json.Number            `json:"total_monthly_premium_amount"`
	TotalCoverageAmount       json.Number            `json:"total_coverage_amount"`
	Coverages                 map[string]json.Number `json:"coverages"`
	Assistances               []string               `json:"assistances"`
	Customer                  customerDTO            `json:"customer"`
}

func newQuoteResponse(q domain.Quote) quoteResponse {
	coverages := make(map[string]json.Number, len(q.Coverages))
	for name, value := range q.Coverages {
		coverages[name] = formatAmount(value)
	}

	return quoteResponse{
		ID:                        q.ID,
		InsurancePolicyID:         q.InsurancePolicyID,
		ProductID:                 q.ProductID.String(),
		OfferID:                   q.OfferID.String(),
		Category:                  q.Category,
		CreatedAt:                 q.CreatedAt.UTC(),
		UpdatedAt:                 q.UpdatedAt.UTC(),
		TotalMonthlyPremiumAmount: formatAmount(q.TotalMonthlyPremiumAmount),
		TotalCoverageAmount:       formatAmount(q.TotalCoverageAmount),
		Coverages:                 coverages,
		Assistances:               append([]string{}, q.Assistances...), // [] em vez de null
		Customer:                  customerDTO(q.Customer),
	}
}

func formatAmount(value decimal.Decimal) json.Number {
	return json.Number(value.StringFixed(2))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// O status já foi enviado: uma falha aqui significa que o cliente se desconectou.
	_ = json.NewEncoder(w).Encode(body)
}
