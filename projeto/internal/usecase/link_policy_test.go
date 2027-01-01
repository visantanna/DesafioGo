package usecase

import (
	"context"
	"errors"
	"testing"

	"insurance-quote-service/internal/domain"
)

type linkerFunc func(quoteID, policyID int64) (bool, error)

func (f linkerFunc) LinkPolicy(_ context.Context, quoteID, policyID int64) (bool, error) {
	return f(quoteID, policyID)
}

func TestLink(t *testing.T) {
	tests := []struct {
		name   string
		linked bool
		err    error
	}{
		{"apólice gravada", true, nil},
		{"apólice repetida", false, nil},
		{"cotação inexistente", false, domain.ErrQuoteNotFound},
		{"cotação com outra apólice", false, domain.ErrPolicyConflict},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewLinkPolicy(linkerFunc(func(quoteID, policyID int64) (bool, error) {
				if quoteID != 22345 || policyID != 756969 {
					t.Errorf("cotação = %d, apólice = %d", quoteID, policyID)
				}
				return tt.linked, tt.err
			}))
			linked, err := uc.Link(t.Context(), 22345, 756969)
			if linked != tt.linked || !errors.Is(err, tt.err) {
				t.Errorf("gravada = %t, erro = %v, esperado %t e %v", linked, err, tt.linked, tt.err)
			}
		})
	}
}
