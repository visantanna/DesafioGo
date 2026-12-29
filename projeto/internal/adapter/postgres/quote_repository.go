// Package postgres grava as cotações no PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"insurance-quote-service/internal/domain"
)

type QuoteRepository struct {
	pool *pgxpool.Pool
}

func NewQuoteRepository(pool *pgxpool.Pool) *QuoteRepository {
	return &QuoteRepository{pool: pool}
}

// customerJSON define o formato do cliente na coluna JSONB, para que o domínio
// não dependa de como os dados são gravados.
type customerJSON struct {
	DocumentNumber string `json:"document_number"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Gender         string `json:"gender"`
	DateOfBirth    string `json:"date_of_birth"`
	Email          string `json:"email"`
	PhoneNumber    int64  `json:"phone_number"`
}

const insertQuote = `
	INSERT INTO quotes (
		product_id, offer_id, category, total_monthly_premium_amount,
		total_coverage_amount, coverages, assistances, customer
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	RETURNING id, created_at, updated_at`

// Save grava a cotação e a devolve com o ID e as datas gerados pelo banco.
func (r *QuoteRepository) Save(ctx context.Context, q domain.Quote) (domain.Quote, error) {
	coverages, err := json.Marshal(q.Coverages)
	if err != nil {
		return domain.Quote{}, fmt.Errorf("encode coverages: %w", err)
	}
	assistances, err := json.Marshal(q.Assistances)
	if err != nil {
		return domain.Quote{}, fmt.Errorf("encode assistances: %w", err)
	}
	customer, err := json.Marshal(customerJSON(q.Customer))
	if err != nil {
		return domain.Quote{}, fmt.Errorf("encode customer: %w", err)
	}

	err = r.pool.QueryRow(ctx, insertQuote,
		q.ProductID, q.OfferID, q.Category, q.TotalMonthlyPremiumAmount,
		q.TotalCoverageAmount, coverages, assistances, customer,
	).Scan(&q.ID, &q.CreatedAt, &q.UpdatedAt)
	if err != nil {
		return domain.Quote{}, fmt.Errorf("insert quote: %w", err)
	}

	q.CreatedAt = q.CreatedAt.UTC()
	q.UpdatedAt = q.UpdatedAt.UTC()
	return q, nil
}

const selectQuote = `
	SELECT id, insurance_policy_id, product_id, offer_id, category, total_monthly_premium_amount,
	       total_coverage_amount, coverages, assistances, customer, created_at, updated_at
	FROM quotes
	WHERE id = $1`

// FindByID devolve domain.ErrQuoteNotFound se a cotação não existir.
func (r *QuoteRepository) FindByID(ctx context.Context, id int64) (domain.Quote, error) {
	var (
		q        domain.Quote
		customer customerJSON
	)
	// O pgx converte as colunas JSONB para os tipos de destino.
	err := r.pool.QueryRow(ctx, selectQuote, id).Scan(
		&q.ID, &q.InsurancePolicyID, &q.ProductID, &q.OfferID, &q.Category, &q.TotalMonthlyPremiumAmount,
		&q.TotalCoverageAmount, &q.Coverages, &q.Assistances, &customer, &q.CreatedAt, &q.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Quote{}, domain.ErrQuoteNotFound
	}
	if err != nil {
		return domain.Quote{}, fmt.Errorf("select quote %d: %w", id, err)
	}

	q.Customer = domain.Customer(customer)
	q.CreatedAt = q.CreatedAt.UTC()
	q.UpdatedAt = q.UpdatedAt.UTC()
	return q, nil
}
