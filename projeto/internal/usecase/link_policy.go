package usecase

import (
	"context"
	"fmt"
)

// PolicyLinker grava o número da apólice na cotação. Devolve false, sem erro, se a mesma
// apólice já estava gravada. Devolve domain.ErrQuoteNotFound se a cotação não existir e
// domain.ErrPolicyConflict se ela já tiver outra apólice.
type PolicyLinker interface {
	LinkPolicy(ctx context.Context, quoteID, policyID int64) (linked bool, err error)
}

// LinkPolicy é o caso de uso que vincula a apólice emitida à sua cotação.
type LinkPolicy struct {
	quotes PolicyLinker
}

func NewLinkPolicy(quotes PolicyLinker) *LinkPolicy {
	return &LinkPolicy{quotes: quotes}
}

// Link pode ser chamado mais de uma vez para a mesma apólice, porque o broker pode
// repetir mensagens. Devolve false, sem erro, quando a repetição é ignorada.
func (uc *LinkPolicy) Link(ctx context.Context, quoteID, policyID int64) (linked bool, err error) {
	linked, err = uc.quotes.LinkPolicy(ctx, quoteID, policyID)
	if err != nil {
		return false, fmt.Errorf("link policy: %w", err)
	}
	return linked, nil
}
