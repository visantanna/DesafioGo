package domain

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Product é o produto de seguro cadastrado no catálogo.
type Product struct {
	ID     uuid.UUID
	Active bool
}

// Offer é a oferta de um produto, com os limites que uma cotação deve respeitar.
type Offer struct {
	ID               uuid.UUID
	ProductID        uuid.UUID
	Active           bool
	Coverages        map[string]decimal.Decimal // nome da cobertura e valor máximo
	Assistances      []string
	MinPremiumAmount decimal.Decimal
	MaxPremiumAmount decimal.Decimal
}
