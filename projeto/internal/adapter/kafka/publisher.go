package kafka

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"insurance-quote-service/internal/platform/outbox"
)

const publishTimeout = 10 * time.Second

// Publisher envia as mensagens do outbox ao Kafka.
type Publisher struct {
	client *kgo.Client
}

func NewPublisher(client *kgo.Client) *Publisher {
	return &Publisher{client: client}
}

// Publish espera a confirmação de todas as réplicas em sincronia, que é o padrão do cliente.
func (p *Publisher) Publish(ctx context.Context, messages []outbox.Message) []error {
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()

	results := make([]error, len(messages))
	var wg sync.WaitGroup
	for i, message := range messages {
		wg.Add(1)
		// Continua o trace da requisição que criou a mensagem.
		messageCtx := otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(message.Headers))
		record := &kgo.Record{Topic: message.Topic, Key: []byte(message.Key), Value: message.Payload}
		p.client.Produce(messageCtx, record, func(_ *kgo.Record, err error) {
			defer wg.Done()
			results[i] = translateError(err)
		})
	}
	wg.Wait()
	return results
}

// translateError separa as falhas que dependem só da mensagem das passageiras.
func translateError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, kerr.MessageTooLarge), errors.Is(err, kerr.InvalidRecord):
		return fmt.Errorf("%w: %w", outbox.ErrRejected, err)
	default:
		return fmt.Errorf("produce record: %w", err)
	}
}
