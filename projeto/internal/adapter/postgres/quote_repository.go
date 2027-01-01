// Package postgres grava as cotações no PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"gorm.io/gorm"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/platform/outbox"
)

// MessageBuilder cria a mensagem que anuncia uma cotação já gravada.
type MessageBuilder func(domain.Quote) (outbox.Message, error)

type QuoteRepository struct {
	db         *gorm.DB
	newMessage MessageBuilder
}

// NewQuoteRepository recebe o MessageBuilder pronto para não conhecer o formato das
// mensagens, que pertence ao adaptador do broker.
func NewQuoteRepository(db *gorm.DB, newMessage MessageBuilder) *QuoteRepository {
	return &QuoteRepository{db: db, newMessage: newMessage}
}

// quoteRecord mapeia a tabela quotes, para que o domínio não dependa do GORM.
// O esquema é definido pelas migrations, e não por estas tags.
type quoteRecord struct {
	ID                        int64 `gorm:"primaryKey"`
	InsurancePolicyID         *int64
	Status                    domain.QuoteStatus
	ProductID                 uuid.UUID
	OfferID                   uuid.UUID
	Category                  string
	TotalMonthlyPremiumAmount decimal.Decimal
	TotalCoverageAmount       decimal.Decimal
	Coverages                 map[string]decimal.Decimal `gorm:"serializer:json"`
	Assistances               []string                   `gorm:"serializer:json"`
	Customer                  customerJSON               `gorm:"serializer:json"`
	// As datas vêm do banco: sem isto, o GORM usaria o relógio da aplicação.
	CreatedAt time.Time `gorm:"default:now();autoCreateTime:false"`
	UpdatedAt time.Time `gorm:"default:now();autoUpdateTime:false"`
}

// TableName informa ao GORM o nome da tabela.
func (quoteRecord) TableName() string { return "quotes" }

// customerJSON define o formato do cliente na coluna JSONB.
type customerJSON struct {
	DocumentNumber string `json:"document_number"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Gender         string `json:"gender"`
	DateOfBirth    string `json:"date_of_birth"`
	Email          string `json:"email"`
	PhoneNumber    int64  `json:"phone_number"`
}

func newQuoteRecord(q domain.Quote) quoteRecord {
	return quoteRecord{
		ID:                        q.ID,
		InsurancePolicyID:         q.InsurancePolicyID,
		Status:                    q.Status,
		ProductID:                 q.ProductID,
		OfferID:                   q.OfferID,
		Category:                  q.Category,
		TotalMonthlyPremiumAmount: q.TotalMonthlyPremiumAmount,
		TotalCoverageAmount:       q.TotalCoverageAmount,
		Coverages:                 q.Coverages,
		Assistances:               q.Assistances,
		Customer:                  customerJSON(q.Customer),
		CreatedAt:                 q.CreatedAt,
		UpdatedAt:                 q.UpdatedAt,
	}
}

func (r quoteRecord) toDomain() domain.Quote {
	return domain.Quote{
		ID:                        r.ID,
		InsurancePolicyID:         r.InsurancePolicyID,
		Status:                    r.Status,
		ProductID:                 r.ProductID,
		OfferID:                   r.OfferID,
		Category:                  r.Category,
		TotalMonthlyPremiumAmount: r.TotalMonthlyPremiumAmount,
		TotalCoverageAmount:       r.TotalCoverageAmount,
		Coverages:                 r.Coverages,
		Assistances:               r.Assistances,
		Customer:                  domain.Customer(r.Customer),
		CreatedAt:                 r.CreatedAt.UTC(),
		UpdatedAt:                 r.UpdatedAt.UTC(),
	}
}

// Save grava a cotação e a sua mensagem na mesma transação: ou as duas ficam gravadas,
// ou nenhuma. Devolve a cotação com o ID e as datas gerados pelo banco.
func (r *QuoteRepository) Save(ctx context.Context, q domain.Quote) (domain.Quote, error) {
	var saved domain.Quote
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		record := newQuoteRecord(q)
		// O GORM preenche o ID e as datas em record com o RETURNING do INSERT.
		// InsurancePolicyID fica de fora: a apólice só é vinculada depois da emissão.
		if err := tx.Omit("ID", "InsurancePolicyID").Create(&record).Error; err != nil {
			return fmt.Errorf("insert quote: %w", err)
		}
		saved = record.toDomain()

		message, err := r.newMessage(saved)
		if err != nil {
			return fmt.Errorf("build quote message: %w", err)
		}
		// Guarda o contexto do trace, para que a publicação apareça no trace da requisição.
		message.Headers = map[string]string{}
		otel.GetTextMapPropagator().Inject(ctx, propagation.MapCarrier(message.Headers))
		return insertMessage(tx, message)
	})
	if err != nil {
		return domain.Quote{}, fmt.Errorf("save quote with message: %w", err)
	}
	return saved, nil
}

// FindByID devolve domain.ErrQuoteNotFound se a cotação não existir.
func (r *QuoteRepository) FindByID(ctx context.Context, id int64) (domain.Quote, error) {
	var record quoteRecord
	err := r.db.WithContext(ctx).Where("id = ?", id).Take(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Quote{}, domain.ErrQuoteNotFound
	}
	if err != nil {
		return domain.Quote{}, fmt.Errorf("select quote %d: %w", id, err)
	}
	return record.toDomain(), nil
}

// LinkPolicy grava a apólice e conclui a cotação só se ela ainda não tiver uma. A condição fica no
// próprio UPDATE para que duas mensagens simultâneas não sobrescrevam uma à outra.
func (r *QuoteRepository) LinkPolicy(ctx context.Context, quoteID, policyID int64) (linked bool, err error) {
	result := r.db.WithContext(ctx).Model(&quoteRecord{}).
		Where("id = ? AND insurance_policy_id IS NULL", quoteID).
		Updates(map[string]any{
			"insurance_policy_id": policyID,
			"status":              domain.QuoteStatusCompleted,
			"updated_at":          gorm.Expr("now()"),
		})
	if result.Error != nil {
		return false, fmt.Errorf("update policy of quote %d: %w", quoteID, result.Error)
	}
	if result.RowsAffected == 1 {
		return true, nil
	}

	// Nada mudou: ou a cotação não existe, ou ela já tem uma apólice.
	quote, err := r.FindByID(ctx, quoteID)
	if err != nil {
		return false, err
	}
	if quote.InsurancePolicyID == nil || *quote.InsurancePolicyID != policyID {
		return false, domain.ErrPolicyConflict
	}
	return false, nil // mensagem repetida
}
