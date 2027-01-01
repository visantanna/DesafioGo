//go:build integration

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/platform/outbox"
)

// newTestPool sobe um PostgreSQL descartável com as migrations aplicadas.
func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()

	container, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithInitScripts(
			"../../../migrations/000001_create_quotes.up.sql",
			"../../../migrations/000002_create_outbox_messages.up.sql",
			"../../../migrations/000003_add_quote_status.up.sql",
		),
		tcpostgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("subir o PostgreSQL: %v", err)
	}

	url, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func testMessage(q domain.Quote) (outbox.Message, error) {
	return outbox.Message{Topic: "quotes", Key: fmt.Sprint(q.ID), Payload: []byte(`{"amount": 10.50}`)}, nil
}

func newTestRepository(t *testing.T, pool *pgxpool.Pool) *QuoteRepository {
	t.Helper()
	db, err := NewDB(pool)
	if err != nil {
		t.Fatal(err)
	}
	return NewQuoteRepository(db, testMessage)
}

func TestSave(t *testing.T) {
	ctx := context.Background()
	pool := newTestPool(t)
	repository := newTestRepository(t, pool)

	quote := domain.Quote{
		Status:                    domain.QuoteStatusPending,
		ProductID:                 uuid.MustParse("1b2da7cc-b367-4196-8a78-9cfeec21f587"),
		OfferID:                   uuid.MustParse("adc56d77-348c-4bf0-908f-22d402ee715c"),
		Category:                  "HOME",
		TotalMonthlyPremiumAmount: decimal.RequireFromString("75.25"),
		TotalCoverageAmount:       decimal.RequireFromString("999999999999999.99"), // o maior valor aceito pela API
		Coverages:                 map[string]decimal.Decimal{"Incêndio": decimal.RequireFromString("250000.10")},
		Assistances:               []string{"Encanador", "Chaveiro 24h"},
		Customer:                  domain.Customer{DocumentNumber: "36205578900", Name: "John Wick", PhoneNumber: 11950503030},
	}

	first, err := repository.Save(ctx, quote)
	if err != nil {
		t.Fatal(err)
	}
	second, err := repository.Save(ctx, quote)
	if err != nil {
		t.Fatal(err)
	}

	if first.ID <= 0 || second.ID == first.ID {
		t.Errorf("IDs = %d e %d, esperados positivos e diferentes", first.ID, second.ID)
	}
	if first.CreatedAt.IsZero() || first.CreatedAt.Location() != time.UTC || !first.UpdatedAt.Equal(first.CreatedAt) {
		t.Errorf("datas = %v e %v, esperadas iguais e em UTC", first.CreatedAt, first.UpdatedAt)
	}

	found, err := repository.FindByID(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !found.CreatedAt.Equal(first.CreatedAt) || found.CreatedAt.Location() != time.UTC || found.Customer != quote.Customer ||
		!reflect.DeepEqual(found.Assistances, quote.Assistances) || found.InsurancePolicyID != nil || found.Status != domain.QuoteStatusPending ||
		!found.Coverages["Incêndio"].Equal(quote.Coverages["Incêndio"]) || !found.TotalCoverageAmount.Equal(quote.TotalCoverageAmount) {
		t.Errorf("cotação lida = %+v", found)
	}
	if _, err := repository.FindByID(ctx, second.ID+1); !errors.Is(err, domain.ErrQuoteNotFound) {
		t.Errorf("erro = %v, esperado %v", err, domain.ErrQuoteNotFound)
	}

	// Lê direto da tabela para conferir o que foi gravado de fato.
	var (
		got                               domain.Quote
		coverages, assistances, customers []byte
	)
	err = pool.QueryRow(ctx, `
		SELECT insurance_policy_id, product_id, offer_id, category, total_monthly_premium_amount,
		       total_coverage_amount, coverages, assistances, customer
		FROM quotes WHERE id = $1`, first.ID,
	).Scan(&got.InsurancePolicyID, &got.ProductID, &got.OfferID, &got.Category, &got.TotalMonthlyPremiumAmount,
		&got.TotalCoverageAmount, &coverages, &assistances, &customers)
	if err != nil {
		t.Fatal(err)
	}

	if got.InsurancePolicyID != nil {
		t.Errorf("apólice = %d, esperado nulo", *got.InsurancePolicyID)
	}
	if got.ProductID != quote.ProductID || got.OfferID != quote.OfferID || got.Category != quote.Category {
		t.Errorf("produto, oferta ou categoria diferentes: %+v", got)
	}
	if !got.TotalMonthlyPremiumAmount.Equal(quote.TotalMonthlyPremiumAmount) || !got.TotalCoverageAmount.Equal(quote.TotalCoverageAmount) {
		t.Errorf("valores = %s e %s", got.TotalMonthlyPremiumAmount, got.TotalCoverageAmount)
	}

	var customer customerJSON
	for column, target := range map[*[]byte]any{&coverages: &got.Coverages, &assistances: &got.Assistances, &customers: &customer} {
		if err := json.Unmarshal(*column, target); err != nil {
			t.Fatal(err)
		}
	}
	if !got.Coverages["Incêndio"].Equal(quote.Coverages["Incêndio"]) || len(got.Coverages) != 1 {
		t.Errorf("coberturas = %v", got.Coverages)
	}
	if !reflect.DeepEqual(got.Assistances, quote.Assistances) {
		t.Errorf("assistências = %v", got.Assistances)
	}
	if domain.Customer(customer) != quote.Customer {
		t.Errorf("cliente = %+v", customer)
	}
}

func TestSaveReturnsDatabaseError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pool := newTestPool(t)
	cancel()

	if _, err := newTestRepository(t, pool).Save(ctx, domain.Quote{}); err == nil {
		t.Error("esperado erro ao gravar com o contexto cancelado")
	}
}

func TestLinkPolicy(t *testing.T) {
	ctx := t.Context()
	repository := newTestRepository(t, newTestPool(t))
	saved, err := repository.Save(ctx, domain.Quote{Status: domain.QuoteStatusPending, Coverages: map[string]decimal.Decimal{}, Assistances: []string{}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := repository.LinkPolicy(ctx, saved.ID+1, 756969); !errors.Is(err, domain.ErrQuoteNotFound) {
		t.Errorf("erro = %v, esperado %v", err, domain.ErrQuoteNotFound)
	}
	if updated, err := repository.LinkPolicy(ctx, saved.ID, 756969); err != nil || !updated {
		t.Fatalf("gravada = %t, erro = %v", updated, err)
	}
	linked, err := repository.FindByID(ctx, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if linked.InsurancePolicyID == nil || *linked.InsurancePolicyID != 756969 ||
		linked.Status != domain.QuoteStatusCompleted || !linked.UpdatedAt.After(saved.UpdatedAt) {
		t.Errorf("apólice = %v, status = %q, atualização = %s", linked.InsurancePolicyID, linked.Status, linked.UpdatedAt)
	}

	if updated, err := repository.LinkPolicy(ctx, saved.ID, 756969); err != nil || updated {
		t.Errorf("gravada = %t, erro = %v, a repetição deveria ser ignorada", updated, err)
	}
	if _, err := repository.LinkPolicy(ctx, saved.ID, 1); !errors.Is(err, domain.ErrPolicyConflict) {
		t.Errorf("erro = %v, esperado %v", err, domain.ErrPolicyConflict)
	}
	if after, err := repository.FindByID(ctx, saved.ID); err != nil || !reflect.DeepEqual(after, linked) {
		t.Errorf("a cotação não deveria mudar: %+v, erro = %v", after, err)
	}
}
