// Package domain contém as entidades e os erros de negócio da cotação.
package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// QuoteStatus acompanha a emissão da apólice. É de uso interno: não faz parte da
// resposta da API nem das mensagens.
type QuoteStatus string

const (
	QuoteStatusPending   QuoteStatus = "Pendente" // aguarda a apólice
	QuoteStatusCompleted QuoteStatus = "Efetuado" // apólice vinculada
)

type Quote struct {
	ID                        int64
	InsurancePolicyID         *int64 // nil até a apólice ser emitida
	Status                    QuoteStatus
	ProductID                 uuid.UUID
	OfferID                   uuid.UUID
	Category                  string
	TotalMonthlyPremiumAmount decimal.Decimal
	TotalCoverageAmount       decimal.Decimal
	Coverages                 map[string]decimal.Decimal
	Assistances               []string
	Customer                  Customer
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// Customer guarda os dados do cliente como informados: o desafio os define como livres.
type Customer struct {
	DocumentNumber string
	Name           string
	Type           string
	Gender         string
	DateOfBirth    string
	Email          string
	PhoneNumber    int64
}
