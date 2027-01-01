package usecase

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"insurance-quote-service/internal/domain"
)

var (
	productID = uuid.MustParse("1b2da7cc-b367-4196-8a78-9cfeec21f587")
	offerID   = uuid.MustParse("adc56d77-348c-4bf0-908f-22d402ee715c")
	errDB     = errors.New("conexão perdida")
)

type fakeCatalog struct {
	product    *domain.Product
	offer      *domain.Offer
	productErr error
	offerErr   error
}

func (f fakeCatalog) FindProduct(_ context.Context, id uuid.UUID) (*domain.Product, error) {
	if f.product == nil || f.product.ID != id {
		return nil, f.productErr
	}
	return f.product, f.productErr
}

func (f fakeCatalog) FindOffer(_ context.Context, id uuid.UUID) (*domain.Offer, error) {
	if f.offer == nil || f.offer.ID != id {
		return nil, f.offerErr
	}
	return f.offer, f.offerErr
}

type fakeSaver struct {
	err   error
	saved []domain.Quote
}

func (f *fakeSaver) Save(_ context.Context, q domain.Quote) (domain.Quote, error) {
	f.saved = append(f.saved, q)
	q.ID = 22345
	return q, f.err
}

func validCatalog() fakeCatalog {
	return fakeCatalog{
		product: &domain.Product{ID: productID, Active: true},
		offer: &domain.Offer{
			ID: offerID, ProductID: productID, Active: true,
			Coverages:        map[string]decimal.Decimal{"Incêndio": decimal.NewFromInt(500000)},
			Assistances:      []string{"Encanador"},
			MinPremiumAmount: decimal.NewFromInt(50),
			MaxPremiumAmount: decimal.NewFromInt(100),
		},
	}
}

func validInput() CreateQuoteInput {
	return CreateQuoteInput{
		ProductID: productID, OfferID: offerID, Category: "HOME",
		TotalMonthlyPremiumAmount: decimal.NewFromInt(75),
		TotalCoverageAmount:       decimal.NewFromInt(250000),
		Coverages:                 map[string]decimal.Decimal{"Incêndio": decimal.NewFromInt(250000)},
		Assistances:               []string{"Encanador"},
		Customer:                  domain.Customer{Name: "John Wick"},
	}
}

// slowCatalog demora para responder, mas para se o contexto for cancelado.
type slowCatalog struct {
	fakeCatalog
	productDelay, offerDelay time.Duration
}

func wait(ctx context.Context, delay time.Duration) error {
	select {
	case <-time.After(delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c slowCatalog) FindProduct(ctx context.Context, id uuid.UUID) (*domain.Product, error) {
	if err := wait(ctx, c.productDelay); err != nil {
		return nil, err
	}
	return c.fakeCatalog.FindProduct(ctx, id)
}

func (c slowCatalog) FindOffer(ctx context.Context, id uuid.UUID) (*domain.Offer, error) {
	if err := wait(ctx, c.offerDelay); err != nil {
		return nil, err
	}
	return c.fakeCatalog.FindOffer(ctx, id)
}

func TestCreateQueriesCatalogInParallel(t *testing.T) {
	unavailable := validCatalog()
	unavailable.productErr = domain.ErrCatalogUnavailable

	tests := []struct {
		name    string
		catalog slowCatalog
		want    time.Duration
		wantErr error
	}{
		{"espera só a consulta mais lenta", slowCatalog{validCatalog(), 2 * time.Second, 3 * time.Second}, 3 * time.Second, nil},
		{"uma falha cancela a outra consulta", slowCatalog{unavailable, time.Second, time.Hour}, time.Second, domain.ErrCatalogUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // relógio simulado: o teste não espera de verdade
				start := time.Now()
				_, err := NewCreateQuote(tt.catalog, domain.NewQuoteValidator(), &fakeSaver{}).Create(t.Context(), validInput())
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("erro = %v, esperado %v", err, tt.wantErr)
				}
				if elapsed := time.Since(start); elapsed != tt.want {
					t.Errorf("duração = %s, esperado %s", elapsed, tt.want)
				}
			})
		})
	}
}

func TestCreateSavesValidQuote(t *testing.T) {
	saver := &fakeSaver{}

	got, err := NewCreateQuote(validCatalog(), domain.NewQuoteValidator(), saver).Create(context.Background(), validInput())

	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got.ID != 22345 || got.Category != "HOME" || got.Customer.Name != "John Wick" {
		t.Errorf("cotação devolvida = %+v", got)
	}
	if len(saver.saved) != 1 {
		t.Fatalf("gravações = %d, esperado 1", len(saver.saved))
	}
	if status := saver.saved[0].Status; status != domain.QuoteStatusPending {
		t.Errorf("status = %q, esperado %q", status, domain.QuoteStatusPending)
	}
}

func TestCreateDoesNotSaveRejectedQuote(t *testing.T) {
	saver := &fakeSaver{}
	input := validInput()
	input.TotalMonthlyPremiumAmount = decimal.NewFromInt(101)

	_, err := NewCreateQuote(validCatalog(), domain.NewQuoteValidator(), saver).Create(context.Background(), input)

	var invalid *domain.ValidationError
	if !errors.As(err, &invalid) {
		t.Errorf("erro = %v, esperado *domain.ValidationError", err)
	}
	if len(saver.saved) != 0 {
		t.Error("uma cotação inválida não deveria ser gravada")
	}
}

func TestCreateReturnsDependencyErrors(t *testing.T) {
	tests := []struct {
		name      string
		catalog   fakeCatalog
		saver     *fakeSaver
		want      error
		wantSaves int
	}{
		{"produto indisponível", fakeCatalog{productErr: domain.ErrCatalogUnavailable}, &fakeSaver{}, domain.ErrCatalogUnavailable, 0},
		{"oferta indisponível", fakeCatalog{offerErr: domain.ErrCatalogUnavailable}, &fakeSaver{}, domain.ErrCatalogUnavailable, 0},
		{"falha ao gravar", validCatalog(), &fakeSaver{err: errDB}, errDB, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewCreateQuote(tt.catalog, domain.NewQuoteValidator(), tt.saver).Create(context.Background(), validInput())
			if !errors.Is(err, tt.want) {
				t.Errorf("erro = %v, esperado %v", err, tt.want)
			}
			if len(tt.saver.saved) != tt.wantSaves {
				t.Errorf("gravações = %d, esperado %d", len(tt.saver.saved), tt.wantSaves)
			}
		})
	}
}
