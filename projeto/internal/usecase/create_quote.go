// Package usecase contém os casos de uso do serviço de cotação.
package usecase

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/platform/parallel"
)

// CreateQuoteInput são os dados necessários para criar uma cotação.
type CreateQuoteInput struct {
	ProductID                 uuid.UUID
	OfferID                   uuid.UUID
	Category                  string
	TotalMonthlyPremiumAmount decimal.Decimal
	TotalCoverageAmount       decimal.Decimal
	Coverages                 map[string]decimal.Decimal
	Assistances               []string
	Customer                  domain.Customer
}

// Catalog consulta produtos e ofertas. Os métodos devolvem nil, sem erro, quando o
// item não existe, e domain.ErrCatalogUnavailable quando o catálogo não responde.
// São chamados em paralelo.
type Catalog interface {
	FindProduct(ctx context.Context, id uuid.UUID) (*domain.Product, error)
	FindOffer(ctx context.Context, id uuid.UUID) (*domain.Offer, error)
}

// QuoteSaver grava uma cotação nova e a devolve com o ID e as datas gerados.
type QuoteSaver interface {
	Save(ctx context.Context, quote domain.Quote) (domain.Quote, error)
}

// CreateQuote é o caso de uso que valida e grava uma cotação.
type CreateQuote struct {
	catalog   Catalog
	validator *domain.QuoteValidator
	quotes    QuoteSaver
}

func NewCreateQuote(catalog Catalog, validator *domain.QuoteValidator, quotes QuoteSaver) *CreateQuote {
	return &CreateQuote{catalog: catalog, validator: validator, quotes: quotes}
}

// Create grava a cotação somente se ela respeitar todas as regras da oferta.
func (uc *CreateQuote) Create(ctx context.Context, input CreateQuoteInput) (domain.Quote, error) {
	product, offer, err := uc.findProductAndOffer(ctx, input.ProductID, input.OfferID)
	if err != nil {
		return domain.Quote{}, err
	}

	quote := input.toQuote()
	if err := uc.validator.Validate(ctx, domain.QuoteCheck{Quote: quote, Product: product, Offer: offer}); err != nil {
		return domain.Quote{}, fmt.Errorf("validate quote: %w", err)
	}

	saved, err := uc.quotes.Save(ctx, quote)
	if err != nil {
		return domain.Quote{}, fmt.Errorf("save quote: %w", err)
	}
	return saved, nil
}

// findProductAndOffer faz as duas consultas em paralelo. Se uma falhar, a
// outra é cancelada, porque sem os dois resultados não há como validar a cotação.
func (uc *CreateQuote) findProductAndOffer(ctx context.Context, productID, offerID uuid.UUID) (*domain.Product, *domain.Offer, error) {
	var (
		product *domain.Product
		offer   *domain.Offer
	)

	findProduct := func(ctx context.Context) (err error) {
		if product, err = uc.catalog.FindProduct(ctx, productID); err != nil {
			return fmt.Errorf("find product: %w", err)
		}
		return nil
	}
	findOffer := func(ctx context.Context) (err error) {
		if offer, err = uc.catalog.FindOffer(ctx, offerID); err != nil {
			return fmt.Errorf("find offer: %w", err)
		}
		return nil
	}

	if err := parallel.Run(ctx, findProduct, findOffer); err != nil {
		return nil, nil, err
	}
	return product, offer, nil
}

func (in CreateQuoteInput) toQuote() domain.Quote {
	return domain.Quote{
		Status:                    domain.QuoteStatusPending,
		ProductID:                 in.ProductID,
		OfferID:                   in.OfferID,
		Category:                  in.Category,
		TotalMonthlyPremiumAmount: in.TotalMonthlyPremiumAmount,
		TotalCoverageAmount:       in.TotalCoverageAmount,
		Coverages:                 in.Coverages,
		Assistances:               in.Assistances,
		Customer:                  in.Customer,
	}
}
