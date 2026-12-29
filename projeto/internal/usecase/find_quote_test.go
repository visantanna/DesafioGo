package usecase

import (
	"context"
	"errors"
	"testing"

	"insurance-quote-service/internal/domain"
)

type fakeFinder map[int64]domain.Quote

func (f fakeFinder) FindByID(_ context.Context, id int64) (domain.Quote, error) {
	quote, ok := f[id]
	if !ok {
		return domain.Quote{}, domain.ErrQuoteNotFound
	}
	return quote, nil
}

func TestFindByID(t *testing.T) {
	uc := NewFindQuote(fakeFinder{22345: {ID: 22345, Category: "HOME"}})

	if got, err := uc.FindByID(t.Context(), 22345); err != nil || got.Category != "HOME" {
		t.Errorf("cotação = %+v, erro = %v", got, err)
	}
	if _, err := uc.FindByID(t.Context(), 1); !errors.Is(err, domain.ErrQuoteNotFound) {
		t.Errorf("erro = %v, esperado %v", err, domain.ErrQuoteNotFound)
	}
}
