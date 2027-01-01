package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"insurance-quote-service/internal/domain"
)

const policyCreatedTopic = "insurance-policy-created"

// policyCreatedJSON traz só os campos usados. Os demais são ignorados, para que o
// serviço de apólices possa acrescentar campos sem quebrar este consumidor.
type policyCreatedJSON struct {
	InsurancePolicyID int64 `json:"insurance_policy_id"`
	QuoteID           int64 `json:"quote_id"`
}

// PolicyLinker é o caso de uso que vincula a apólice à cotação.
type PolicyLinker interface {
	Link(ctx context.Context, quoteID, policyID int64) (linked bool, err error)
}

// NewPolicyCreatedHandler traduz a mensagem para o caso de uso e indica, com
// errInvalidMessage, as falhas que uma nova tentativa não resolveria.
func NewPolicyCreatedHandler(policies PolicyLinker) Handler {
	return func(ctx context.Context, payload []byte) (bool, error) {
		var message policyCreatedJSON
		if err := json.Unmarshal(payload, &message); err != nil {
			return false, fmt.Errorf("%w: decode policy created: %w", errInvalidMessage, err)
		}
		if message.QuoteID <= 0 || message.InsurancePolicyID <= 0 {
			return false, fmt.Errorf("%w: quote_id and insurance_policy_id must be positive", errInvalidMessage)
		}

		linked, err := policies.Link(ctx, message.QuoteID, message.InsurancePolicyID)
		if errors.Is(err, domain.ErrQuoteNotFound) || errors.Is(err, domain.ErrPolicyConflict) {
			return false, fmt.Errorf("%w: %w", errInvalidMessage, err)
		}
		return linked, err
	}
}
