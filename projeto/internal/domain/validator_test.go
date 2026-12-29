package domain

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var dec = decimal.RequireFromString

// validCheck monta uma cotação válida com os dados de exemplo do desafio.
func validCheck() QuoteCheck {
	productID := uuid.MustParse("1b2da7cc-b367-4196-8a78-9cfeec21f587")
	offerID := uuid.MustParse("adc56d77-348c-4bf0-908f-22d402ee715c")

	return QuoteCheck{
		Quote: Quote{
			ProductID:                 productID,
			OfferID:                   offerID,
			TotalMonthlyPremiumAmount: dec("75.25"),
			TotalCoverageAmount:       dec("825000.00"),
			Coverages: map[string]decimal.Decimal{
				"Incêndio":                dec("250000.00"),
				"Desastres naturais":      dec("500000.00"),
				"Responsabiliadade civil": dec("75000.00"),
			},
			Assistances: []string{"Encanador", "Eletricista", "Chaveiro 24h"},
		},
		Product: &Product{ID: productID, Active: true},
		Offer: &Offer{
			ID:        offerID,
			ProductID: productID,
			Active:    true,
			Coverages: map[string]decimal.Decimal{
				"Incêndio":                dec("500000.00"),
				"Desastres naturais":      dec("600000.00"),
				"Responsabiliadade civil": dec("80000.00"),
				"Roubo":                   dec("100000.00"),
			},
			Assistances:      []string{"Encanador", "Eletricista", "Chaveiro 24h", "Assistência Funerária"},
			MinPremiumAmount: dec("50.00"),
			MaxPremiumAmount: dec("100.74"),
		},
	}
}

func setCoverages(c *QuoteCheck, total string, coverages map[string]decimal.Decimal) {
	c.Quote.TotalCoverageAmount = dec(total)
	c.Quote.Coverages = coverages
}

// slowRule simula uma regra demorada.
type slowRule struct {
	delay time.Duration
	field string
}

func (r slowRule) Check(context.Context, QuoteCheck) ([]Violation, error) {
	time.Sleep(r.delay)
	return violation(r.field, "inválido"), nil
}

// brokenRule simula uma regra que não consegue verificar a cotação.
type brokenRule struct{ err error }

func (r brokenRule) Check(context.Context, QuoteCheck) ([]Violation, error) {
	if r.err == nil {
		panic("bug simulado")
	}
	return nil, r.err
}

func TestValidateReportsRuleThatCouldNotBeChecked(t *testing.T) {
	unavailable := errors.New("serviço indisponível")
	tests := []struct {
		name string
		rule QuoteRule
		want error
	}{
		{"erro na regra", brokenRule{unavailable}, unavailable},
		{"panic na regra não derruba a aplicação", brokenRule{}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validator := &QuoteValidator{rules: []QuoteRule{slowRule{0, "a"}, tt.rule}}

			err := validator.Validate(t.Context(), QuoteCheck{})

			var invalid *ValidationError
			if err == nil || errors.As(err, &invalid) {
				t.Fatalf("erro = %v, esperado um erro que não seja de cotação inválida", err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("erro = %v, esperado %v", err, tt.want)
			}
		})
	}
}

func TestValidateRunsRulesInParallelAndKeepsOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // relógio simulado: o teste não espera de verdade
		validator := &QuoteValidator{rules: []QuoteRule{slowRule{3 * time.Second, "a"}, slowRule{time.Second, "b"}}}
		start := time.Now()

		err := validator.Validate(t.Context(), QuoteCheck{})

		if elapsed := time.Since(start); elapsed != 3*time.Second {
			t.Errorf("duração = %s, esperado 3s, o tempo da regra mais lenta", elapsed)
		}
		var invalid *ValidationError
		if !errors.As(err, &invalid) {
			t.Fatalf("erro = %v, esperado *ValidationError", err)
		}
		if want := []Violation{{"a", "inválido"}, {"b", "inválido"}}; !reflect.DeepEqual(invalid.Violations, want) {
			t.Errorf("violações = %v, esperado %v", invalid.Violations, want)
		}
	})
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(c *QuoteCheck)
		want   []Violation
	}{
		{"exemplo do desafio", func(*QuoteCheck) {}, nil},

		{"produto inexistente", func(c *QuoteCheck) { c.Product = nil },
			[]Violation{{"product_id", "produto não encontrado"}}},
		{"produto inativo", func(c *QuoteCheck) { c.Product.Active = false },
			[]Violation{{"product_id", "produto inativo"}}},
		{"oferta inexistente", func(c *QuoteCheck) { c.Offer = nil },
			[]Violation{{"offer_id", "oferta não encontrada"}}},
		{"oferta inativa", func(c *QuoteCheck) { c.Offer.Active = false },
			[]Violation{{"offer_id", "oferta inativa"}}},
		{"oferta de outro produto", func(c *QuoteCheck) { c.Offer.ProductID = uuid.New() },
			[]Violation{{"offer_id", "oferta não pertence ao produto informado"}}},

		{"cobertura igual ao máximo", func(c *QuoteCheck) {
			setCoverages(c, "100000.00", map[string]decimal.Decimal{"Roubo": dec("100000.00")})
		}, nil},
		{"cobertura um centavo acima do máximo", func(c *QuoteCheck) {
			setCoverages(c, "100000.01", map[string]decimal.Decimal{"Roubo": dec("100000.01")})
		}, []Violation{{"coverages.Roubo", "valor acima do máximo de 100000.00"}}},
		{"coberturas fora da oferta, em ordem alfabética", func(c *QuoteCheck) {
			setCoverages(c, "3.00", map[string]decimal.Decimal{"Vidros": dec("1"), "Enchente": dec("2")})
		}, []Violation{
			{"coverages.Enchente", "cobertura não disponível na oferta"},
			{"coverages.Vidros", "cobertura não disponível na oferta"},
		}},

		{"assistência fora da oferta", func(c *QuoteCheck) { c.Quote.Assistances = []string{"Encanador", "Guincho"} },
			[]Violation{{"assistances", `assistência "Guincho" não disponível na oferta`}}},

		{"prêmio igual ao mínimo", func(c *QuoteCheck) { c.Quote.TotalMonthlyPremiumAmount = dec("50.00") }, nil},
		{"prêmio igual ao máximo", func(c *QuoteCheck) { c.Quote.TotalMonthlyPremiumAmount = dec("100.74") }, nil},
		{"prêmio abaixo do mínimo", func(c *QuoteCheck) { c.Quote.TotalMonthlyPremiumAmount = dec("49.99") },
			[]Violation{{"total_monthly_premium_amount", "valor deve estar entre 50.00 e 100.74"}}},
		{"prêmio acima do máximo", func(c *QuoteCheck) { c.Quote.TotalMonthlyPremiumAmount = dec("100.75") },
			[]Violation{{"total_monthly_premium_amount", "valor deve estar entre 50.00 e 100.74"}}},

		{"soma com centavos é exata", func(c *QuoteCheck) {
			setCoverages(c, "0.3", map[string]decimal.Decimal{"Roubo": dec("0.1"), "Incêndio": dec("0.2")})
		}, nil},
		{"total difere da soma", func(c *QuoteCheck) { c.Quote.TotalCoverageAmount = dec("825000.01") },
			[]Violation{{"total_coverage_amount", "valor difere da soma das coberturas, que é 825000.00"}}},

		{"todas as violações são devolvidas juntas", func(c *QuoteCheck) {
			c.Product = nil
			c.Offer = nil
			c.Quote.TotalCoverageAmount = dec("1")
		}, []Violation{
			{"product_id", "produto não encontrado"},
			{"offer_id", "oferta não encontrada"},
			{"total_coverage_amount", "valor difere da soma das coberturas, que é 825000.00"},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := validCheck()
			tt.change(&check)

			err := NewQuoteValidator().Validate(t.Context(), check)

			if tt.want == nil {
				if err != nil {
					t.Fatalf("erro inesperado: %+v", err)
				}
				return
			}
			var invalid *ValidationError
			if !errors.As(err, &invalid) {
				t.Fatalf("erro = %v, esperado *ValidationError", err)
			}
			if !reflect.DeepEqual(invalid.Violations, tt.want) {
				t.Errorf("violações\nobtido:   %v\nesperado: %v", invalid.Violations, tt.want)
			}
		})
	}
}
