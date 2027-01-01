package kafka

import (
	"fmt"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/plugin/kotel"
)

// NewClient cria o cliente de publicação. Não espera o Kafka responder: a API sobe e
// grava cotações sem ele. Quem cria o cliente é responsável por fechá-lo.
func NewClient(brokers []string) (*kgo.Client, error) {
	return newClient(brokers, kotel.NewTracer())
}

func newClient(brokers []string, tracer *kotel.Tracer, options ...kgo.Opt) (*kgo.Client, error) {
	client, err := kgo.NewClient(append(options,
		kgo.SeedBrokers(brokers...),
		// Respeita o prazo mesmo com um envio em andamento. A mensagem pode se repetir,
		// o que a garantia "pelo menos uma vez" já admite.
		kgo.AllowIdempotentProduceCancellation(),
		kgo.WithHooks(kotel.NewKotel(kotel.WithTracer(tracer)).Hooks()...),
	)...)
	if err != nil {
		return nil, fmt.Errorf("create kafka client: %w", err)
	}
	return client, nil
}
