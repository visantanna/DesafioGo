package domain

import (
	"context"
	"fmt"
	"slices"

	"insurance-quote-service/internal/platform/parallel"
)

// QuoteCheck reúne o que as regras precisam para avaliar uma cotação.
// Product e Offer são nil quando não existem no catálogo.
type QuoteCheck struct {
	Quote   Quote
	Product *Product
	Offer   *Offer
}

// QuoteRule é uma regra de validação. Cada regra devolve as violações que
// encontrar, ou nil se a cotação a respeitar. O erro indica que não foi possível
// verificar a regra, o que é diferente de a cotação ser inválida.
//
// As regras rodam em paralelo, então Check não pode alterar os dados recebidos e
// deve parar quando o contexto for cancelado.
type QuoteRule interface {
	Check(ctx context.Context, c QuoteCheck) ([]Violation, error)
}

// QuoteValidator aplica um conjunto de regras a uma cotação.
type QuoteValidator struct {
	rules []QuoteRule
}

// NewQuoteValidator cria o validador com as regras do serviço.
// Para acrescentar uma regra, basta implementar QuoteRule e incluí-la aqui.
func NewQuoteValidator() *QuoteValidator {
	return &QuoteValidator{rules: []QuoteRule{
		activeProductRule{},
		activeOfferRule{},
		offerBelongsToProductRule{},
		coveragesRule{},
		assistancesRule{},
		premiumRangeRule{},
		coverageTotalRule{},
	}}
}

// Validate executa todas as regras em paralelo e junta as violações no final, para
// que o cliente receba todas as correções de uma vez, em um *ValidationError. Se uma
// regra não puder ser verificada, devolve o erro dela: o resultado estaria incompleto.
func (v *QuoteValidator) Validate(ctx context.Context, c QuoteCheck) error {
	// Cada regra escreve só na sua posição: dispensa trava e mantém a ordem da resposta.
	results := make([][]Violation, len(v.rules))

	tasks := make([]parallel.Task, len(v.rules))
	for i, rule := range v.rules {
		tasks[i] = func(ctx context.Context) error {
			violations, err := rule.Check(ctx, c)
			if err != nil {
				return fmt.Errorf("check %T: %w", rule, err)
			}
			results[i] = violations
			return nil
		}
	}
	if err := parallel.Run(ctx, tasks...); err != nil {
		return err
	}

	if violations := slices.Concat(results...); len(violations) > 0 {
		return &ValidationError{Violations: violations}
	}
	return nil
}
