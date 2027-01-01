//go:build integration

package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/metric/noop"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/testsupport"
)

func TestPolicyConsumer(t *testing.T) {
	address := testsupport.StartKafka(t, policyCreatedTopic)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	client, err := NewClient([]string{address})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	send := func(values ...string) {
		t.Helper()
		for _, value := range values {
			// A mesma chave mantém as mensagens na mesma partição e, portanto, em ordem.
			record := &kgo.Record{Topic: policyCreatedTopic, Key: []byte("k"), Value: []byte(value)}
			if err := client.ProduceSync(ctx, record).FirstErr(); err != nil {
				t.Fatal(err)
			}
		}
	}

	linked := make(chan int64, 10)
	attempts := 0
	handler := NewPolicyCreatedHandler(linkerFunc(func(quoteID, _ int64) (bool, error) {
		switch quoteID {
		case 2:
			return false, domain.ErrQuoteNotFound
		case 3:
			if attempts++; attempts == 1 {
				return false, errors.New("banco fora do ar")
			}
		}
		linked <- quoteID
		return true, nil
	}))
	// run consome até as cotações esperadas chegarem e então encerra, como em um deploy.
	run := func(want ...int64) {
		t.Helper()
		consumer, err := NewPolicyConsumer([]string{address}, handler, noop.NewMeterProvider().Meter(""), slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		defer consumer.Close()
		runCtx, stop := context.WithCancel(ctx)
		finished := make(chan struct{})
		go func() { defer close(finished); consumer.Run(runCtx) }()
		defer func() { stop(); <-finished }()

		var got []int64
		for len(got) < len(want) {
			select {
			case id := <-linked:
				got = append(got, id)
			case <-ctx.Done():
				t.Fatalf("cotações = %v, esperado %v", got, want)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("cotações = %v, esperado %v", got, want)
		}
	}
	message := func(quoteID int) string {
		return fmt.Sprintf(`{"insurance_policy_id": 756969, "quote_id": %d}`, quoteID)
	}

	// Mensagens ruins não bloqueiam as seguintes, e a falha passageira é repetida.
	send(message(1), "não é JSON", message(2), message(3))
	run(1, 3)

	// Outra instância continua de onde a primeira parou, sem repetir.
	send(message(4))
	run(4)
}
