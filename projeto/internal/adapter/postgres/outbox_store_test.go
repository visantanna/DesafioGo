//go:build integration

package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/platform/outbox"
)

func countRows(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func keys(messages []outbox.Message) []string {
	result := make([]string, len(messages))
	for i, message := range messages {
		result[i] = message.Key
	}
	return result
}

// Os casos compartilham um contêiner e deixam a tabela limpa para o próximo.
func TestOutbox(t *testing.T) {
	previous := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(previous) })

	pool := newTestPool(t)
	db, err := NewDB(pool)
	if err != nil {
		t.Fatal(err)
	}
	store := NewOutboxStore(db)
	quote := domain.Quote{Status: domain.QuoteStatusPending, Coverages: map[string]decimal.Decimal{}, Assistances: []string{}}

	save := func(t *testing.T, count int) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), "TRUNCATE quotes, outbox_messages RESTART IDENTITY"); err != nil {
			t.Fatal(err)
		}
		for range count {
			if _, err := NewQuoteRepository(db, testMessage).Save(t.Context(), quote); err != nil {
				t.Fatal(err)
			}
		}
	}

	t.Run("a cotação não fica gravada sem a mensagem", func(t *testing.T) {
		save(t, 0)
		failure := errors.New("falha ao criar a mensagem")
		builders := map[string]MessageBuilder{
			"erro ao montar": func(domain.Quote) (outbox.Message, error) { return outbox.Message{}, failure },
			"erro ao gravar": func(domain.Quote) (outbox.Message, error) {
				return outbox.Message{Payload: []byte("não é JSON")}, nil
			},
		}
		for name, builder := range builders {
			if _, err := NewQuoteRepository(db, builder).Save(t.Context(), quote); err == nil {
				t.Errorf("%s: esperado erro", name)
			}
		}
		if quotes, messages := countRows(t, pool, "quotes"), countRows(t, pool, "outbox_messages"); quotes != 0 || messages != 0 {
			t.Errorf("cotações = %d, mensagens = %d, esperado nada gravado", quotes, messages)
		}
	})

	t.Run("a mensagem guarda o conteúdo e o trace da requisição", func(t *testing.T) {
		save(t, 0)
		span := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{7}, SpanID: trace.SpanID{7}, TraceFlags: trace.FlagsSampled})
		saved, err := NewQuoteRepository(db, testMessage).Save(trace.ContextWithSpanContext(t.Context(), span), quote)
		if err != nil {
			t.Fatal(err)
		}

		_, err = store.Process(t.Context(), 10, func(_ context.Context, messages []outbox.Message) []error {
			want, _ := testMessage(saved)
			got := messages[0]
			if got.Topic != want.Topic || got.Key != want.Key || string(got.Payload) != string(want.Payload) {
				t.Errorf("mensagem = %+v, esperado %+v", got, want)
			}
			restored := trace.SpanContextFromContext(propagation.TraceContext{}.Extract(t.Context(), propagation.MapCarrier(got.Headers)))
			if restored.TraceID() != span.TraceID() {
				t.Errorf("trace = %s, esperado %s", restored.TraceID(), span.TraceID())
			}
			return make([]error, len(messages))
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("cada resultado tem o seu destino", func(t *testing.T) {
		save(t, 3)
		count, err := store.Process(t.Context(), 10, func(_ context.Context, messages []outbox.Message) []error {
			return []error{nil, outbox.ErrRejected, errors.New("broker fora do ar")}
		})
		if err != nil || count != 3 {
			t.Fatalf("mensagens = %d, erro = %v", count, err)
		}

		// A publicada sai da tabela, a rejeitada fica guardada e só a que falhou volta.
		if rows := countRows(t, pool, "outbox_messages"); rows != 2 {
			t.Errorf("linhas = %d, esperado 2", rows)
		}
		if pending, err := store.CountPending(t.Context()); err != nil || pending != 1 {
			t.Errorf("pendentes = %d, erro = %v, esperado 1", pending, err)
		}
		_, err = store.Process(t.Context(), 10, func(_ context.Context, messages []outbox.Message) []error {
			if got := keys(messages); !slices.Equal(got, []string{"3"}) {
				t.Errorf("mensagens = %v, esperado só a 3", got)
			}
			return make([]error, len(messages))
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("duas instâncias não pegam a mesma mensagem", func(t *testing.T) {
		save(t, 4)
		var first, second []string
		_, err := store.Process(t.Context(), 2, func(ctx context.Context, messages []outbox.Message) []error {
			first = keys(messages)
			// A segunda instância entra enquanto a primeira ainda está publicando.
			_, err := store.Process(ctx, 10, func(_ context.Context, messages []outbox.Message) []error {
				second = keys(messages)
				return make([]error, len(messages))
			})
			if err != nil {
				t.Error(err)
			}
			return make([]error, len(messages))
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(first, []string{"1", "2"}) || !slices.Equal(second, []string{"3", "4"}) {
			t.Errorf("primeira = %v, segunda = %v", first, second)
		}
	})
}
