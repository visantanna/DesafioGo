package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"insurance-quote-service/internal/platform/parallel"
)

const (
	batchSize    = 100
	batchTimeout = 30 * time.Second
	maxBackoff   = 30 * time.Second
)

// Relay leva as mensagens do Store ao Publisher.
type Relay struct {
	store     Store
	publisher Publisher
	interval  time.Duration
	attempts  metric.Int64Counter
	gauge     metric.Registration
	logger    *slog.Logger
}

// NewRelay cria um Relay que procura mensagens novas a cada interval.
func NewRelay(store Store, publisher Publisher, interval time.Duration, meter metric.Meter, logger *slog.Logger) (*Relay, error) {
	attempts, err := meter.Int64Counter("outbox.publish.attempts",
		metric.WithDescription("Outbox publish attempts by result: published, failed or rejected."))
	if err != nil {
		return nil, fmt.Errorf("create outbox attempts counter: %w", err)
	}

	pending, err := meter.Int64ObservableGauge("outbox.messages.pending",
		metric.WithDescription("Outbox messages waiting to be published."))
	if err != nil {
		return nil, fmt.Errorf("create outbox pending gauge: %w", err)
	}
	gauge, err := meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		count, err := store.CountPending(withoutTracing(ctx))
		if err != nil {
			return fmt.Errorf("count pending outbox messages: %w", err)
		}
		observer.ObserveInt64(pending, count)
		return nil
	}, pending)
	if err != nil {
		return nil, fmt.Errorf("register outbox pending gauge: %w", err)
	}

	return &Relay{
		store: store, publisher: publisher, interval: interval,
		attempts: attempts, gauge: gauge, logger: logger,
	}, nil
}

// Run publica até o contexto ser cancelado. Uma falha não encerra o Relay: a espera
// dobra a cada falha seguida, até maxBackoff, e volta ao normal no primeiro sucesso.
// Deve ser chamado uma única vez.
func (r *Relay) Run(ctx context.Context) {
	// A última coleta de métricas ocorre depois de o banco fechar, e não pode consultá-lo.
	defer func() {
		if err := r.gauge.Unregister(); err != nil {
			r.logger.WarnContext(ctx, "outbox gauge unregister failed", "error", err)
		}
	}()

	delay := r.interval
	for ctx.Err() == nil {
		var count int
		// parallel.Run transforma um panic em erro, para não derrubar a API.
		err := parallel.Run(ctx, func(ctx context.Context) (err error) {
			count, err = r.publishBatch(ctx)
			return err
		})

		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			r.logger.ErrorContext(ctx, "outbox publish failed", "error", err, "retry_in", delay.String())
		case count == batchSize:
			delay = r.interval
			continue // o lote veio cheio: provavelmente há mais mensagens
		default:
			delay = r.interval
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if err != nil {
			delay = max(r.interval, min(delay*2, maxBackoff))
		}
	}
}

func (r *Relay) publishBatch(ctx context.Context) (int, error) {
	batchCtx, cancel := context.WithTimeout(withoutTracing(ctx), batchTimeout)
	defer cancel()

	var (
		failed    int
		firstFail error
	)
	count, err := r.store.Process(batchCtx, batchSize, func(publishCtx context.Context, messages []Message) []error {
		results := r.publisher.Publish(publishCtx, messages)
		for i, err := range results {
			result := "published"
			switch {
			case errors.Is(err, ErrRejected):
				result = "rejected"
				r.logger.ErrorContext(ctx, "outbox message rejected",
					"message_id", messages[i].ID, "topic", messages[i].Topic, "key", messages[i].Key, "error", err)
			case err != nil:
				result = "failed"
				failed++
				if firstFail == nil {
					firstFail = err
				}
			}
			r.attempts.Add(ctx, 1, metric.WithAttributes(attribute.String("outbox.result", result)))
		}
		return results
	})
	if err != nil {
		return count, fmt.Errorf("process outbox batch: %w", err)
	}
	if failed > 0 {
		return count, fmt.Errorf("publish %d of %d messages: %w", failed, count, firstFail)
	}
	return count, nil
}

// withoutTracing marca o contexto como fora da amostragem. Sem isto, cada busca por
// mensagens criaria um trace, mesmo sem nada a publicar.
func withoutTracing(ctx context.Context) context.Context {
	return trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1},
		SpanID:  trace.SpanID{1},
	}))
}
