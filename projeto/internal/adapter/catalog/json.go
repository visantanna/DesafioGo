package catalog

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"insurance-quote-service/internal/domain"
)

// productJSON e offerJSON são o formato do catálogo, usado também no cache.

type productJSON struct {
	ID     uuid.UUID `json:"id"`
	Active bool      `json:"active"`
}

func newProductJSON(p *domain.Product) productJSON {
	return productJSON{ID: p.ID, Active: p.Active}
}

func (p productJSON) toDomain() *domain.Product {
	return &domain.Product{ID: p.ID, Active: p.Active}
}

type offerJSON struct {
	ID                   uuid.UUID                  `json:"id"`
	ProductID            uuid.UUID                  `json:"product_id"`
	Active               bool                       `json:"active"`
	Coverages            map[string]decimal.Decimal `json:"coverages"`
	Assistances          []string                   `json:"assistances"`
	MonthlyPremiumAmount premiumRangeJSON           `json:"monthly_premium_amount"`
}

type premiumRangeJSON struct {
	Min decimal.Decimal `json:"min_amount"`
	Max decimal.Decimal `json:"max_amount"`
}

func newOfferJSON(o *domain.Offer) offerJSON {
	return offerJSON{
		ID:                   o.ID,
		ProductID:            o.ProductID,
		Active:               o.Active,
		Coverages:            o.Coverages,
		Assistances:          o.Assistances,
		MonthlyPremiumAmount: premiumRangeJSON{Min: o.MinPremiumAmount, Max: o.MaxPremiumAmount},
	}
}

func (o offerJSON) toDomain() *domain.Offer {
	return &domain.Offer{
		ID:               o.ID,
		ProductID:        o.ProductID,
		Active:           o.Active,
		Coverages:        o.Coverages,
		Assistances:      o.Assistances,
		MinPremiumAmount: o.MonthlyPremiumAmount.Min,
		MaxPremiumAmount: o.MonthlyPremiumAmount.Max,
	}
}
