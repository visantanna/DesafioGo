package kafka

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"testing"
	"testing/synctest"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/plugin/kotel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"insurance-quote-service/internal/domain"
)

type linkerFunc func(quoteID, policyID int64) (bool, error)

func (f linkerFunc) Link(_ context.Context, quoteID, policyID int64) (bool, error) {
	return f(quoteID, policyID)
}

func TestPolicyCreatedHandler(t *testing.T) {
	const valid = `{"insurance_policy_id": 756969, "quote_id": 22345, "issued_at": "2024-05-22T21:05:02Z", "campo_novo": 1}`
	errDB := errors.New("conexão perdida")

	tests := []struct {
		name        string
		payload     string
		linkErr     error
		wantInvalid bool
		wantErr     error
	}{
		{"válida, com campo desconhecido", valid, nil, false, nil},
		{"não é JSON", `{`, nil, true, nil},
		{"tipo errado", `{"insurance_policy_id": "abc", "quote_id": 1}`, nil, true, nil},
		{"sem cotação", `{"insurance_policy_id": 756969}`, nil, true, nil},
		{"sem apólice", `{"quote_id": 22345}`, nil, true, nil},
		{"cotação inexistente", valid, domain.ErrQuoteNotFound, true, domain.ErrQuoteNotFound},
		{"cotação com outra apólice", valid, domain.ErrPolicyConflict, true, domain.ErrPolicyConflict},
		{"banco fora do ar é passageiro", valid, errDB, false, errDB},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handle := NewPolicyCreatedHandler(linkerFunc(func(quoteID, policyID int64) (bool, error) {
				if quoteID != 22345 || policyID != 756969 {
					t.Errorf("cotação = %d, apólice = %d", quoteID, policyID)
				}
				return tt.linkErr == nil, tt.linkErr
			}))

			applied, err := handle(t.Context(), []byte(tt.payload))
			if applied != (err == nil) {
				t.Errorf("gravada = %t com erro = %v", applied, err)
			}
			if errors.Is(err, errInvalidMessage) != tt.wantInvalid {
				t.Errorf("erro = %v, inválida = %t", err, tt.wantInvalid)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Errorf("erro = %v, esperado %v", err, tt.wantErr)
			}
			if !tt.wantInvalid && tt.wantErr == nil && err != nil {
				t.Errorf("erro inesperado: %v", err)
			}
		})
	}
}

// results devolve quantas mensagens foram contadas em cada classificação.
func results(t *testing.T, reader *sdkmetric.ManualReader) map[messageResult]int64 {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &data); err != nil {
		t.Fatal(err)
	}
	counts := map[messageResult]int64{}
	for _, point := range data.ScopeMetrics[0].Metrics[0].Data.(metricdata.Sum[int64]).DataPoints {
		result, _ := point.Attributes.Value("message.result")
		counts[messageResult(result.AsString())] = point.Value
	}
	return counts
}

func TestNewPolicyConsumerPublishesEveryResultAsZero(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("")
	consumer, err := NewPolicyConsumer([]string{"127.0.0.1:1"}, nil, meter, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()

	want := map[messageResult]int64{resultValid: 0, resultDuplicate: 0, resultInvalid: 0, resultUnexpected: 0}
	if got := results(t, reader); !maps.Equal(got, want) {
		t.Errorf("métrica = %v, esperado %v", got, want)
	}
}

// failures devolve cada erro em uma chamada e depois sucesso.
func failures(errs ...error) func() error {
	return func() error {
		if len(errs) == 0 {
			return nil
		}
		err := errs[0]
		errs = errs[1:]
		return err
	}
}

func TestProcess(t *testing.T) {
	temporary := errors.New("falha passageira")

	tests := []struct {
		name         string
		handle       func() error
		wantAttempts int
		wantDuration time.Duration
		duplicate    bool
		wantResults  map[messageResult]int64
	}{
		{"válida", failures(), 1, 0, false, map[messageResult]int64{resultValid: 1}},
		{"repetida é ignorada", failures(), 1, 0, true, map[messageResult]int64{resultDuplicate: 1}},
		{"insiste com espera crescente", failures(temporary, temporary, temporary), 4, 7 * time.Second, false,
			map[messageResult]int64{resultUnexpected: 3, resultValid: 1}},
		{"inválida é descartada sem nova tentativa", failures(errInvalidMessage), 1, 0, false,
			map[messageResult]int64{resultInvalid: 1}},
		{"panic é descartado sem nova tentativa", func() error { panic("bug") }, 1, 0, false,
			map[messageResult]int64{resultUnexpected: 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // relógio simulado: o teste não espera de verdade
				attempts := 0
				consumer, reader := newTestConsumer(t, func() (bool, error) {
					attempts++
					err := tt.handle()
					return err == nil && !tt.duplicate, err
				})

				start := time.Now()
				if !consumer.process(t.Context(), &kgo.Record{}) {
					t.Error("a leitura da mensagem deveria ser confirmada")
				}
				if elapsed := time.Since(start); elapsed != tt.wantDuration {
					t.Errorf("duração = %s, esperado %s", elapsed, tt.wantDuration)
				}
				if attempts != tt.wantAttempts {
					t.Errorf("tentativas = %d, esperado %d", attempts, tt.wantAttempts)
				}
				if got := results(t, reader); !maps.Equal(got, tt.wantResults) {
					t.Errorf("métrica = %v, esperado %v", got, tt.wantResults)
				}
			})
		})
	}
}

func TestProcessStopsOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()

		consumer, _ := newTestConsumer(t, func() (bool, error) { return false, errors.New("banco fora do ar") })
		if consumer.process(ctx, &kgo.Record{}) {
			t.Error("uma mensagem não processada não pode ter a leitura confirmada")
		}
	})
}

func newTestConsumer(t *testing.T, handle func() (bool, error)) (*PolicyConsumer, *sdkmetric.ManualReader) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	messages, err := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("").Int64Counter("messages")
	if err != nil {
		t.Fatal(err)
	}
	return &PolicyConsumer{
		tracer:   kotel.NewTracer(),
		handle:   func(context.Context, []byte) (bool, error) { return handle() },
		messages: messages,
		logger:   slog.New(slog.DiscardHandler),
	}, reader
}
