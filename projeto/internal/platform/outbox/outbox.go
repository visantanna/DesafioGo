// Package outbox publica mensagens gravadas no banco (padrão Transactional Outbox).
//
// A mensagem é gravada na mesma transação dos dados de negócio, e o Relay a publica
// depois. A entrega é "pelo menos uma vez": em uma falha, a mensagem pode se repetir.
package outbox

import (
	"context"
	"errors"
)

// Message é uma mensagem pendente de publicação.
type Message struct {
	ID      int64
	Topic   string
	Key     string
	Payload []byte
	Headers map[string]string
}

// ErrRejected indica que o broker nunca aceitará a mensagem, e repetir não adianta.
var ErrRejected = errors.New("message permanently rejected")

// PublishFunc publica as mensagens e devolve um erro por mensagem, na mesma ordem.
type PublishFunc func(ctx context.Context, messages []Message) []error

// Store guarda as mensagens pendentes.
type Store interface {
	// Process reserva até limit mensagens, chama publish e, conforme o resultado de
	// cada uma, remove as publicadas, separa as rejeitadas e mantém as demais.
	// Devolve quantas foram reservadas. Outras instâncias não recebem as reservadas.
	Process(ctx context.Context, limit int, publish PublishFunc) (int, error)
	CountPending(ctx context.Context) (int64, error)
}

// Publisher envia mensagens ao broker.
type Publisher interface {
	Publish(ctx context.Context, messages []Message) []error
}
