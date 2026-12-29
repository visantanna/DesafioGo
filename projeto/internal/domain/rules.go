package domain

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/shopspring/decimal"
)

// As regras que dependem da oferta não se aplicam quando ela não existe:
// activeOfferRule já aponta esse problema.

// activeProductRule exige que o produto exista e esteja ativo.
type activeProductRule struct{}

func (activeProductRule) Check(_ context.Context, c QuoteCheck) ([]Violation, error) {
	switch {
	case c.Product == nil:
		return violation("product_id", "produto não encontrado"), nil
	case !c.Product.Active:
		return violation("product_id", "produto inativo"), nil
	default:
		return nil, nil
	}
}

// activeOfferRule exige que a oferta exista e esteja ativa.
type activeOfferRule struct{}

func (activeOfferRule) Check(_ context.Context, c QuoteCheck) ([]Violation, error) {
	switch {
	case c.Offer == nil:
		return violation("offer_id", "oferta não encontrada"), nil
	case !c.Offer.Active:
		return violation("offer_id", "oferta inativa"), nil
	default:
		return nil, nil
	}
}

// offerBelongsToProductRule exige que a oferta seja do produto informado.
type offerBelongsToProductRule struct{}

func (offerBelongsToProductRule) Check(_ context.Context, c QuoteCheck) ([]Violation, error) {
	if c.Offer == nil || c.Offer.ProductID == c.Quote.ProductID {
		return nil, nil
	}
	return violation("offer_id", "oferta não pertence ao produto informado"), nil
}

// coveragesRule exige que cada cobertura conste na oferta e respeite o valor máximo.
type coveragesRule struct{}

func (coveragesRule) Check(_ context.Context, c QuoteCheck) ([]Violation, error) {
	if c.Offer == nil {
		return nil, nil
	}

	var violations []Violation
	// A ordem de um map varia em Go; ordenar os nomes mantém a resposta estável.
	for _, name := range slices.Sorted(maps.Keys(c.Quote.Coverages)) {
		field := "coverages." + name
		limit, offered := c.Offer.Coverages[name]

		switch {
		case !offered:
			violations = append(violations, Violation{field, "cobertura não disponível na oferta"})
		case c.Quote.Coverages[name].GreaterThan(limit):
			violations = append(violations, Violation{field, fmt.Sprintf("valor acima do máximo de %s", limit.StringFixed(2))})
		}
	}
	return violations, nil
}

// assistancesRule exige que cada assistência conste na oferta.
type assistancesRule struct{}

func (assistancesRule) Check(_ context.Context, c QuoteCheck) ([]Violation, error) {
	if c.Offer == nil {
		return nil, nil
	}

	var violations []Violation
	for _, name := range c.Quote.Assistances {
		if !slices.Contains(c.Offer.Assistances, name) {
			violations = append(violations, Violation{"assistances", fmt.Sprintf("assistência %q não disponível na oferta", name)})
		}
	}
	return violations, nil
}

// premiumRangeRule exige que o prêmio mensal esteja entre o mínimo e o máximo da oferta.
type premiumRangeRule struct{}

func (premiumRangeRule) Check(_ context.Context, c QuoteCheck) ([]Violation, error) {
	if c.Offer == nil {
		return nil, nil
	}

	premium := c.Quote.TotalMonthlyPremiumAmount
	if premium.LessThan(c.Offer.MinPremiumAmount) || premium.GreaterThan(c.Offer.MaxPremiumAmount) {
		return violation("total_monthly_premium_amount", fmt.Sprintf("valor deve estar entre %s e %s",
			c.Offer.MinPremiumAmount.StringFixed(2), c.Offer.MaxPremiumAmount.StringFixed(2))), nil
	}
	return nil, nil
}

// coverageTotalRule exige que o total informado seja a soma das coberturas.
type coverageTotalRule struct{}

func (coverageTotalRule) Check(_ context.Context, c QuoteCheck) ([]Violation, error) {
	sum := decimal.Zero
	for _, value := range c.Quote.Coverages {
		sum = sum.Add(value)
	}

	if !sum.Equal(c.Quote.TotalCoverageAmount) {
		return violation("total_coverage_amount", fmt.Sprintf("valor difere da soma das coberturas, que é %s", sum.StringFixed(2))), nil
	}
	return nil, nil
}

func violation(field, message string) []Violation {
	return []Violation{{Field: field, Message: message}}
}
