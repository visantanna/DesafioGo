package httpapi

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/usecase"
)

// amountPattern aceita valores não negativos com até duas casas decimais. O limite
// de dígitos e a recusa de expoentes evitam números que esgotariam a memória.
var amountPattern = regexp.MustCompile(`^\d{1,15}(\.\d{1,2})?$`)

// createQuoteRequest usa json.Number nos valores para preservar o número exato,
// sem passar por float64.
type createQuoteRequest struct {
	ProductID                 string                 `json:"product_id"`
	OfferID                   string                 `json:"offer_id"`
	Category                  string                 `json:"category"`
	TotalMonthlyPremiumAmount json.Number            `json:"total_monthly_premium_amount"`
	TotalCoverageAmount       json.Number            `json:"total_coverage_amount"`
	Coverages                 map[string]json.Number `json:"coverages"`
	Assistances               []string               `json:"assistances"`
	Customer                  *customerDTO           `json:"customer"`
}

// customerDTO tem o mesmo formato na requisição e na resposta.
type customerDTO struct {
	DocumentNumber string `json:"document_number"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Gender         string `json:"gender"`
	DateOfBirth    string `json:"date_of_birth"`
	Email          string `json:"email"`
	PhoneNumber    int64  `json:"phone_number"`
}

// toInput converte a requisição e devolve todos os problemas de formato encontrados.
// Regras de negócio ficam no domínio.
func (r createQuoteRequest) toInput() (usecase.CreateQuoteInput, []violationResponse) {
	var p fieldParser

	input := usecase.CreateQuoteInput{
		ProductID:                 p.uuid("product_id", r.ProductID),
		OfferID:                   p.uuid("offer_id", r.OfferID),
		Category:                  r.Category,
		TotalMonthlyPremiumAmount: p.amount("total_monthly_premium_amount", r.TotalMonthlyPremiumAmount),
		TotalCoverageAmount:       p.amount("total_coverage_amount", r.TotalCoverageAmount),
		Coverages:                 make(map[string]decimal.Decimal, len(r.Coverages)),
		Assistances:               r.Assistances,
	}

	p.require("category", strings.TrimSpace(r.Category) != "")
	p.require("coverages", r.Coverages != nil)
	p.require("assistances", r.Assistances != nil)
	p.require("customer", r.Customer != nil)

	for name, value := range r.Coverages {
		input.Coverages[name] = p.amount("coverages."+name, value)
	}
	if r.Customer != nil {
		input.Customer = domain.Customer(*r.Customer)
	}

	// A ordem de iteração do map varia; ordenar mantém a resposta estável.
	slices.SortFunc(p.violations, func(a, b violationResponse) int {
		return strings.Compare(a.Field, b.Field)
	})
	return input, p.violations
}

// fieldParser acumula os erros de conversão para que todos sejam devolvidos juntos.
type fieldParser struct {
	violations []violationResponse
}

func (p *fieldParser) add(field, message string) {
	p.violations = append(p.violations, violationResponse{Field: field, Message: message})
}

func (p *fieldParser) require(field string, present bool) {
	if !present {
		p.add(field, "campo obrigatório")
	}
}

func (p *fieldParser) uuid(field, value string) uuid.UUID {
	if value == "" {
		p.require(field, false)
		return uuid.Nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		p.add(field, "deve ser um UUID válido")
	}
	return id
}

func (p *fieldParser) amount(field string, value json.Number) decimal.Decimal {
	if value == "" {
		p.require(field, false)
		return decimal.Zero
	}
	if !amountPattern.MatchString(value.String()) {
		p.add(field, "deve ser um valor não negativo com até duas casas decimais")
		return decimal.Zero
	}
	return decimal.RequireFromString(value.String())
}
