package kafka

import (
	"context"
	"errors"
	"testing"
	"time"

	"insurance-quote-service/internal/platform/outbox"
)

func TestPublishFailsWhenKafkaIsUnavailable(t *testing.T) {
	client, err := NewClient([]string{"127.0.0.1:1"}) // porta sem ninguém escutando
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	results := NewPublisher(client).Publish(ctx, []outbox.Message{{Topic: quoteReceivedTopic}, {Topic: quoteReceivedTopic}})

	for _, err := range results {
		if err == nil || errors.Is(err, outbox.ErrRejected) {
			t.Errorf("erro = %v, esperada uma falha passageira", err)
		}
	}
}
