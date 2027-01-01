package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"insurance-quote-service/internal/platform/outbox"
)

// OutboxStore lê as mensagens gravadas junto com as cotações.
type OutboxStore struct {
	db *gorm.DB
}

func NewOutboxStore(db *gorm.DB) *OutboxStore {
	return &OutboxStore{db: db}
}

// outboxRecord mapeia a tabela outbox_messages.
type outboxRecord struct {
	ID         int64 `gorm:"primaryKey"`
	Topic      string
	MessageKey string
	Payload    []byte
	Headers    map[string]string `gorm:"serializer:json"`
	CreatedAt  time.Time         `gorm:"default:now();autoCreateTime:false"`
	RejectedAt *time.Time
}

// TableName informa ao GORM o nome da tabela.
func (outboxRecord) TableName() string { return "outbox_messages" }

// insertMessage recebe a transação que grava os dados de negócio.
func insertMessage(tx *gorm.DB, message outbox.Message) error {
	record := outboxRecord{
		Topic:      message.Topic,
		MessageKey: message.Key,
		Payload:    message.Payload,
		Headers:    message.Headers,
	}
	if err := tx.Create(&record).Error; err != nil {
		return fmt.Errorf("insert outbox message: %w", err)
	}
	return nil
}

// Process mantém as mensagens bloqueadas até o fim da transação. Com SKIP LOCKED, as
// outras instâncias pulam as linhas bloqueadas em vez de esperar por elas.
func (s *OutboxStore) Process(ctx context.Context, limit int, publish outbox.PublishFunc) (int, error) {
	var count int
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var records []outboxRecord
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("rejected_at IS NULL").Order("id").Limit(limit).Find(&records).Error
		if err != nil {
			return fmt.Errorf("select outbox messages: %w", err)
		}
		if count = len(records); count == 0 {
			return nil
		}

		messages := make([]outbox.Message, count)
		for i, record := range records {
			messages[i] = record.toMessage()
		}

		var published, rejected []int64
		for i, err := range publish(ctx, messages) {
			switch {
			case err == nil:
				published = append(published, messages[i].ID)
			case errors.Is(err, outbox.ErrRejected):
				rejected = append(rejected, messages[i].ID)
			}
		}

		if len(published) > 0 {
			if err := tx.Where("id IN ?", published).Delete(&outboxRecord{}).Error; err != nil {
				return fmt.Errorf("delete published messages: %w", err)
			}
		}
		if len(rejected) > 0 {
			err := tx.Model(&outboxRecord{}).Where("id IN ?", rejected).Update("rejected_at", gorm.Expr("now()")).Error
			if err != nil {
				return fmt.Errorf("mark rejected messages: %w", err)
			}
		}
		return nil
	})
	return count, err
}

// CountPending não conta as mensagens rejeitadas.
func (s *OutboxStore) CountPending(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&outboxRecord{}).Where("rejected_at IS NULL").Count(&count).Error
	if err != nil {
		return 0, fmt.Errorf("count outbox messages: %w", err)
	}
	return count, nil
}

func (r outboxRecord) toMessage() outbox.Message {
	return outbox.Message{ID: r.ID, Topic: r.Topic, Key: r.MessageKey, Payload: r.Payload, Headers: r.Headers}
}
