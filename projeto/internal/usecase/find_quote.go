package usecase

import (
	"context"

	"insurance-quote-service/internal/domain"
)

// QuoteFinder lê uma cotação gravada ou devolve domain.ErrQuoteNotFound.
type QuoteFinder interface {
	FindByID(ctx context.Context, id int64) (domain.Quote, error)
}

// FindQuote é o caso de uso que consulta uma cotação.
type FindQuote struct {
	quotes QuoteFinder
}

func NewFindQuote(quotes QuoteFinder) *FindQuote {
	return &FindQuote{quotes: quotes}
}

func (uc *FindQuote) FindByID(ctx context.Context, id int64) (domain.Quote, error) {
	return uc.quotes.FindByID(ctx, id)
}
