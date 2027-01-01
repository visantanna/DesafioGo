package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/plugin/kotel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"insurance-quote-service/internal/platform/parallel"
)

const (
	consumerGroup  = "insurance-quote-service"
	maxPollRecords = 100
	handleTimeout  = 10 * time.Second
	commitTimeout  = 5 * time.Second
	minBackoff     = time.Second
	maxBackoff     = 30 * time.Second
)

// errInvalidMessage indica que tentar de novo não adianta: a mensagem é registrada no
// log e descartada. Qualquer outro erro é tratado como passageiro.
var errInvalidMessage = errors.New("invalid message")

// Handler processa o conteúdo de uma mensagem. Pode receber a mesma mais de uma vez e
// devolve false, sem erro, quando a ignora por ser repetida.
type Handler func(ctx context.Context, payload []byte) (applied bool, err error)

// messageResult classifica cada mensagem na métrica policy.messages.consumed.
type messageResult string

const (
	resultValid      messageResult = "valid"            // apólice gravada
	resultDuplicate  messageResult = "duplicate"        // já estava gravada, ignorada
	resultInvalid    messageResult = "invalid"          // malformada, sem cotação ou com outra apólice
	resultUnexpected messageResult = "unexpected_error" // banco fora do ar ou panic
)

// PolicyConsumer lê insurance-policy-created.
//
// A posição de leitura só avança depois de cada mensagem ser processada ou descartada.
// Assim, nenhuma mensagem válida se perde, mas uma queda pode repetir as últimas.
type PolicyConsumer struct {
	client   *kgo.Client
	tracer   *kotel.Tracer
	handle   Handler
	messages metric.Int64Counter
	logger   *slog.Logger
}

// NewPolicyConsumer não espera o Kafka responder. Quem o cria deve chamar Close.
func NewPolicyConsumer(brokers []string, handle Handler, meter metric.Meter, logger *slog.Logger) (*PolicyConsumer, error) {
	messages, err := meter.Int64Counter("policy.messages.consumed",
		metric.WithDescription("Policy created messages by result: valid, duplicate, invalid or unexpected_error (counted per attempt)."))
	if err != nil {
		return nil, fmt.Errorf("create consumed messages counter: %w", err)
	}

	tracer := kotel.NewTracer(kotel.ConsumerGroup(consumerGroup))
	client, err := newClient(brokers, tracer,
		kgo.ConsumerGroup(consumerGroup),
		kgo.ConsumeTopics(policyCreatedTopic),
		// Na primeira execução do grupo, lê também o que chegou antes dele.
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
	)
	if err != nil {
		return nil, err
	}

	consumer := &PolicyConsumer{client: client, tracer: tracer, handle: handle, messages: messages, logger: logger}
	// Publica todas as séries com zero. Sem isto, o Prometheus só conheceria cada uma a
	// partir do primeiro evento, que ficaria fora dos cálculos de aumento no período.
	for _, result := range []messageResult{resultValid, resultDuplicate, resultInvalid, resultUnexpected} {
		consumer.count(context.Background(), result, 0)
	}
	return consumer, nil
}

// Close sai do grupo, para que outra instância assuma as partições sem esperar.
func (c *PolicyConsumer) Close() {
	c.client.Close()
}

// Run consome até o contexto ser cancelado.
func (c *PolicyConsumer) Run(ctx context.Context) {
	for {
		fetches := c.client.PollRecords(ctx, maxPollRecords)
		if ctx.Err() != nil || fetches.IsClientClosed() {
			return
		}

		fetches.EachError(func(topic string, partition int32, err error) {
			c.logger.ErrorContext(ctx, "kafka fetch failed", "topic", topic, "partition", partition, "error", err)
		})

		var done []*kgo.Record
		for _, record := range fetches.Records() {
			if !c.process(ctx, record) {
				break // o serviço está encerrando
			}
			done = append(done, record)
		}
		c.commit(ctx, done)

		if fetches.Err() != nil && !sleep(ctx, minBackoff) {
			return
		}
	}
}

// commit usa um contexto próprio para registrar o que já foi processado mesmo durante
// o encerramento. Se falhar, as mensagens se repetem, o que o Handler já admite.
func (c *PolicyConsumer) commit(ctx context.Context, records []*kgo.Record) {
	if len(records) == 0 {
		return
	}
	commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commitTimeout)
	defer cancel()
	if err := c.client.CommitRecords(commitCtx, records...); err != nil {
		c.logger.WarnContext(ctx, "kafka commit failed", "error", err)
	}
}

// process insiste até processar ou descartar a mensagem e devolve false só se o
// contexto for cancelado antes. Não há limite de tentativas: com o banco fora do ar, um
// limite descartaria mensagens válidas.
func (c *PolicyConsumer) process(ctx context.Context, record *kgo.Record) bool {
	_, span := c.tracer.WithProcessSpan(record)
	defer span.End()
	ctx = trace.ContextWithSpan(ctx, span) // mantém o cancelamento de quem chamou
	logger := c.logger.With("topic", record.Topic, "partition", record.Partition, "offset", record.Offset)

	for delay := minBackoff; ; delay = min(delay*2, maxBackoff) {
		applied, err := c.attempt(ctx, record)
		if err == nil {
			result := resultValid
			if !applied {
				result = resultDuplicate
			}
			c.count(ctx, result, 1)
			return true
		}
		if ctx.Err() != nil {
			return false
		}

		result := resultUnexpected
		if errors.Is(err, errInvalidMessage) {
			result = resultInvalid
		}
		c.count(ctx, result, 1)

		// Repetir um panic levaria ao mesmo erro e travaria a fila.
		if result == resultInvalid || errors.Is(err, parallel.ErrPanic) {
			span.SetStatus(codes.Error, "message discarded")
			logger.ErrorContext(ctx, "message discarded", "error", err)
			return true
		}

		logger.ErrorContext(ctx, "message processing failed", "error", err, "retry_in", delay.String())
		if !sleep(ctx, delay) {
			return false
		}
	}
}

func (c *PolicyConsumer) attempt(ctx context.Context, record *kgo.Record) (applied bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, handleTimeout)
	defer cancel()
	// parallel.Run transforma um panic em erro, para não derrubar a API.
	err = parallel.Run(ctx, func(ctx context.Context) (err error) {
		applied, err = c.handle(ctx, record.Value)
		return err
	})
	return applied, err
}

func (c *PolicyConsumer) count(ctx context.Context, result messageResult, increment int64) {
	c.messages.Add(ctx, increment, metric.WithAttributes(attribute.String("message.result", string(result))))
}

// sleep devolve false se o contexto for cancelado durante a espera.
func sleep(ctx context.Context, delay time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(delay):
		return true
	}
}
