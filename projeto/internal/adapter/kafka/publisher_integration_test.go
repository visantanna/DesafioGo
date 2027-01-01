//go:build integration

package kafka

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"insurance-quote-service/internal/platform/outbox"
	"insurance-quote-service/internal/testsupport"
)

func TestPublish(t *testing.T) {
	previousProvider, previousPropagator := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(previousProvider)
		otel.SetTextMapPropagator(previousPropagator)
	})

	address := testsupport.StartKafka(t, quoteReceivedTopic)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	client, err := NewClient([]string{address})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	const traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	results := NewPublisher(client).Publish(ctx, []outbox.Message{
		{ID: 1, Topic: quoteReceivedTopic, Key: "1", Payload: []byte(`{"quote_id":1}`),
			Headers: map[string]string{"traceparent": "00-" + traceID + "-00f067aa0ba902b7-01"}},
		{ID: 2, Topic: quoteReceivedTopic, Key: "2", Payload: []byte(strings.Repeat("x", 2<<20))},
		{ID: 3, Topic: quoteReceivedTopic, Key: "3", Payload: []byte(`{"quote_id":3}`)},
	})

	if results[0] != nil || results[2] != nil {
		t.Errorf("erros = %v e %v, esperado sucesso", results[0], results[2])
	}
	if !errors.Is(results[1], outbox.ErrRejected) {
		t.Errorf("erro = %v, uma mensagem acima do limite deveria ser rejeitada", results[1])
	}

	consumer, err := kgo.NewClient(kgo.SeedBrokers(address), kgo.ConsumeTopics(quoteReceivedTopic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()

	received := map[string]*kgo.Record{}
	for len(received) < 2 {
		fetches := consumer.PollFetches(ctx)
		if err := fetches.Err(); err != nil {
			t.Fatal(err)
		}
		fetches.EachRecord(func(r *kgo.Record) { received[string(r.Key)] = r })
	}

	first, third := received["1"], received["3"]
	if first == nil || third == nil || string(first.Value) != `{"quote_id":1}` || string(third.Value) != `{"quote_id":3}` {
		t.Fatalf("mensagens recebidas = %v", received)
	}
	var traceparent string
	for _, header := range first.Headers {
		if header.Key == "traceparent" {
			traceparent = string(header.Value)
		}
	}
	if !strings.Contains(traceparent, traceID) {
		t.Errorf("traceparent = %q, deveria continuar o trace %s", traceparent, traceID)
	}
}
