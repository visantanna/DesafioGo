package outbox

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// memoryStore segue o mesmo contrato do banco: só as falhas passageiras continuam pendentes.
type memoryStore struct {
	pending []Message
	calls   []time.Time
}

func (s *memoryStore) Process(ctx context.Context, limit int, publish PublishFunc) (int, error) {
	s.calls = append(s.calls, time.Now())
	batch := slices.Clone(s.pending[:min(limit, len(s.pending))])
	if len(batch) == 0 {
		return 0, nil
	}
	var kept []Message
	for i, err := range publish(ctx, batch) {
		if err != nil && !errors.Is(err, ErrRejected) {
			kept = append(kept, batch[i])
		}
	}
	s.pending = append(kept, s.pending[len(batch):]...)
	return len(batch), nil
}

func (s *memoryStore) CountPending(context.Context) (int64, error) {
	return int64(len(s.pending)), nil
}

type publisherFunc func(ctx context.Context, messages []Message) []error

func (f publisherFunc) Publish(ctx context.Context, messages []Message) []error {
	return f(ctx, messages)
}

func messages(count int) []Message {
	result := make([]Message, count)
	for i := range result {
		result[i].ID = int64(i + 1)
	}
	return result
}

// runFor executa o Relay pelo tempo informado, com relógio simulado, e devolve em que
// momentos o Store foi consultado.
func runFor(t *testing.T, duration time.Duration, store *memoryStore, publisher publisherFunc) []time.Duration {
	t.Helper()
	relay, err := NewRelay(store, publisher, time.Second, noop.NewMeterProvider().Meter(""), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), duration)
	defer cancel()
	start := time.Now()
	relay.Run(ctx)

	var elapsed []time.Duration
	for _, call := range store.calls {
		elapsed = append(elapsed, call.Sub(start))
	}
	return elapsed
}

func assertCalls(t *testing.T, got, want []time.Duration) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("consultas em %v, esperado %v", got, want)
	}
}

func TestRelayDrainsFullBatchesWithoutWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memoryStore{pending: messages(2*batchSize + 1)}
		published := 0

		calls := runFor(t, 1500*time.Millisecond, store, func(_ context.Context, batch []Message) []error {
			published += len(batch)
			return make([]error, len(batch))
		})

		if published != 2*batchSize+1 || len(store.pending) != 0 {
			t.Errorf("publicadas = %d, pendentes = %d", published, len(store.pending))
		}
		assertCalls(t, calls, []time.Duration{0, 0, 0, time.Second})
	})
}

func TestRelayBacksOffAndRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memoryStore{pending: messages(1)}
		attempts := 0

		calls := runFor(t, 8500*time.Millisecond, store, func(context.Context, []Message) []error {
			if attempts++; attempts <= 3 {
				return []error{errors.New("broker fora do ar")}
			}
			return []error{nil}
		})

		// Esperas de 1s, 2s e 4s após as falhas e de volta a 1s após o sucesso.
		assertCalls(t, calls, []time.Duration{0, time.Second, 3 * time.Second, 7 * time.Second, 8 * time.Second})
		if len(store.pending) != 0 {
			t.Error("a mensagem deveria ter sido publicada após a recuperação")
		}
	})
}

func TestRelayDoesNotRetryRejectedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memoryStore{pending: messages(2)}

		calls := runFor(t, 1500*time.Millisecond, store, func(_ context.Context, batch []Message) []error {
			return []error{ErrRejected, nil}
		})

		if len(store.pending) != 0 {
			t.Errorf("pendentes = %v, a mensagem rejeitada não deveria bloquear a fila", store.pending)
		}
		assertCalls(t, calls, []time.Duration{0, time.Second})
	})
}

func TestRelaySurvivesPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memoryStore{pending: messages(1)}
		attempts := 0

		runFor(t, 1500*time.Millisecond, store, func(context.Context, []Message) []error {
			if attempts++; attempts == 1 {
				panic("bug no publicador")
			}
			return []error{nil}
		})

		if attempts != 2 || len(store.pending) != 0 {
			t.Errorf("tentativas = %d, pendentes = %d", attempts, len(store.pending))
		}
	})
}

func TestRelayStopsReportingPendingWhenItEnds(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("")
	relay, err := NewRelay(&memoryStore{pending: messages(3)}, nil, time.Second, meter, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	var before, after metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &before); err != nil {
		t.Fatal(err)
	}
	gauge, ok := before.ScopeMetrics[0].Metrics[0].Data.(metricdata.Gauge[int64])
	if !ok || len(gauge.DataPoints) != 1 || gauge.DataPoints[0].Value != 3 {
		t.Errorf("métricas = %+v, esperado 3 pendentes", before.ScopeMetrics)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	relay.Run(ctx)

	if err := reader.Collect(t.Context(), &after); err != nil {
		t.Fatal(err)
	}
	if len(after.ScopeMetrics) != 0 {
		t.Errorf("métricas = %+v, o banco não deveria mais ser consultado", after.ScopeMetrics)
	}
}
