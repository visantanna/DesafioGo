//go:build integration

package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/twmb/franz-go/pkg/kgo"
)

const validQuote = `{
  "product_id": "1b2da7cc-b367-4196-8a78-9cfeec21f587",
  "offer_id": "adc56d77-348c-4bf0-908f-22d402ee715c",
  "category": "HOME",
  "total_monthly_premium_amount": 75.25,
  "total_coverage_amount": 825000.00,
  "coverages": {"Incêndio": 250000.00, "Desastres naturais": 500000.00, "Responsabiliadade civil": 75000.00},
  "assistances": ["Encanador", "Eletricista", "Chaveiro 24h"],
  "customer": {
    "document_number": "36205578900", "name": "John Wick", "type": "NATURAL", "gender": "MALE",
    "date_of_birth": "1973-05-02", "email": "johnwick@gmail.com", "phone_number": 11950503030
  }
}`

// scenario guarda o que os passos de um mesmo cenário compartilham. Cada cenário recebe
// um novo, para que não dependa da ordem de execução.
type scenario struct {
	app     *application
	draft   string         // corpo da cotação a enviar
	quoteID string         // cotação criada ou a consultar
	status  int            // última resposta
	body    map[string]any // última resposta
	linked  map[string]any // cotação com a apólice, antes da ação do cenário
}

func (app *application) initializeScenario(sc *godog.ScenarioContext) {
	s := &scenario{app: app}

	sc.Given(`^uma cotação válida$`, func() { s.draft = validQuote })
	sc.Given(`^uma cotação válida, exceto por:$`, s.changeDraft)
	sc.Given(`^uma cotação com o corpo:$`, func(body *godog.DocString) { s.draft = body.Content })
	sc.Given(`^que existe uma cotação$`, s.createQuote)
	sc.Given(`^que ela já tem a apólice (\d+)$`, func(ctx context.Context, policy int) error {
		if err := s.issuePolicy(ctx, policy, s.quoteID); err != nil {
			return err
		}
		if err := s.waitPolicy(ctx, policy); err != nil {
			return err
		}
		s.linked = s.body
		return nil
	})
	sc.Given(`^o ID de cotação "([^"]*)"$`, func(id string) { s.quoteID = id })

	sc.When(`^envio a cotação$`, s.post)
	sc.When(`^consulto a cotação$`, s.get)
	sc.When(`^o serviço de apólices emite a apólice (\d+) para ela$`, func(ctx context.Context, policy int) error {
		return s.issuePolicy(ctx, policy, s.quoteID)
	})
	sc.When(`^o serviço de apólices emite a apólice (\d+) para a cotação (\d+)$`, s.issuePolicy)
	sc.When(`^o serviço de apólices publica o texto "([^"]*)"$`, s.publish)

	sc.Then(`^recebo o status (\d+)$`, s.assertStatus)
	sc.Then(`^o código do erro é "([^"]*)"$`, func(want string) error { return assertEqual("código", s.body["code"], any(want)) })
	sc.Then(`^as violações são:$`, s.assertViolations)
	sc.Then(`^a resposta repete os dados enviados e traz um ID$`, s.assertEcho)
	sc.Then(`^a cotação ainda não tem apólice$`, func() error {
		return assertEqual("apólice", s.body["insurance_policy_id"], nil)
	})
	sc.Then(`^a cotação é publicada em "([^"]*)" sem os dados do cliente$`, s.assertPublished)
	sc.Then(`^a resposta traz a apólice (\d+)$`, func(want string) error {
		return assertEqual("apólice", fmt.Sprint(s.body["insurance_policy_id"]), want)
	})
	sc.Then(`^ela passa a ter a apólice (\d+)$`, s.waitPolicy)
	sc.Then(`^as apólices seguintes continuam sendo processadas$`, s.assertQueueMoves)
	sc.Then(`^a cotação não é alterada$`, func(ctx context.Context) error {
		if err := s.get(ctx); err != nil {
			return err
		}
		return assertEqual("cotação", s.body, s.linked)
	})
}

func (s *scenario) createQuote(ctx context.Context) error {
	s.draft = validQuote
	if err := s.post(ctx); err != nil {
		return err
	}
	return s.assertStatus(http.StatusCreated)
}

func (s *scenario) post(ctx context.Context) error {
	if err := s.do(ctx, http.MethodPost, "/v1/quotes", s.draft); err != nil {
		return err
	}
	if s.status == http.StatusCreated {
		s.quoteID = fmt.Sprint(s.body["id"])
	}
	return nil
}

// changeDraft troca campos da cotação válida. Os valores da tabela são JSON.
func (s *scenario) changeDraft(changes *godog.Table) error {
	var quote map[string]json.RawMessage
	if err := json.Unmarshal([]byte(validQuote), &quote); err != nil {
		return err
	}
	for _, row := range changes.Rows {
		field, value := row.Cells[0].Value, row.Cells[1].Value
		if _, exists := quote[field]; !exists {
			return fmt.Errorf("o campo %q não existe na cotação válida", field)
		}
		quote[field] = json.RawMessage(value)
	}
	body, err := json.Marshal(quote)
	s.draft = string(body)
	return err
}

func (s *scenario) get(ctx context.Context) error {
	return s.do(ctx, http.MethodGet, "/v1/quotes/"+s.quoteID, "")
}

func (s *scenario) do(ctx context.Context, method, path, body string) error {
	request, err := http.NewRequestWithContext(ctx, method, s.app.url+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	s.status = response.StatusCode
	s.body, err = decode(data)
	return err
}

func (s *scenario) issuePolicy(ctx context.Context, policy int, quoteID string) error {
	return s.publish(ctx, fmt.Sprintf(`{"insurance_policy_id": %d, "quote_id": %s, "issued_at": "2024-05-22T21:05:02Z"}`, policy, quoteID))
}

func (s *scenario) publish(ctx context.Context, value string) error {
	client, err := kgo.NewClient(kgo.SeedBrokers(s.app.broker))
	if err != nil {
		return err
	}
	defer client.Close()
	// A chave fixa põe tudo na mesma partição, e assertQueueMoves depende dessa ordem.
	return client.ProduceSync(ctx, &kgo.Record{Topic: policyCreatedTopic, Key: []byte("bdd"), Value: []byte(value)}).FirstErr()
}

func (s *scenario) assertStatus(want int) error {
	if s.status != want {
		return fmt.Errorf("status = %d, esperado %d; resposta: %v", s.status, want, s.body)
	}
	return nil
}

func (s *scenario) assertViolations(table *godog.Table) error {
	var want []any
	for _, row := range table.Rows[1:] { // a primeira linha é o cabeçalho
		want = append(want, map[string]any{"field": row.Cells[0].Value, "message": row.Cells[1].Value})
	}
	got, _ := s.body["violations"].([]any)
	return assertEqual("violações", got, want)
}

func (s *scenario) assertEcho() error {
	want, err := decode([]byte(s.draft))
	if err != nil {
		return err
	}
	got := maps.Clone(s.body)
	for _, generated := range []string{"id", "insurance_policy_id", "created_at", "updated_at"} {
		if _, exists := got[generated]; !exists {
			return fmt.Errorf("a resposta não traz %q", generated)
		}
		delete(got, generated)
	}
	if err := assertEqual("ID", fmt.Sprint(s.body["id"]), s.quoteID); err != nil {
		return err
	}
	return assertEqual("resposta", got, want)
}

func (s *scenario) assertPublished(ctx context.Context, topic string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	client, err := kgo.NewClient(kgo.SeedBrokers(s.app.broker), kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		return err
	}
	defer client.Close()

	for {
		fetches := client.PollFetches(ctx)
		if err := fetches.Err(); err != nil {
			return fmt.Errorf("cotação %s não publicada: %w", s.quoteID, err)
		}
		for _, record := range fetches.Records() {
			if string(record.Key) != s.quoteID {
				continue
			}
			event, err := decode(record.Value)
			if err != nil {
				return err
			}
			if _, exists := event["customer"]; exists || bytes.Contains(record.Value, []byte("John Wick")) {
				return errors.New("a mensagem traz dados do cliente")
			}
			return assertEqual("quote_id", fmt.Sprint(event["quote_id"]), s.quoteID)
		}
	}
}

func (s *scenario) waitPolicy(ctx context.Context, policy int) error {
	return eventually(func() error {
		if err := s.get(ctx); err != nil {
			return err
		}
		return assertEqual("apólice", fmt.Sprint(s.body["insurance_policy_id"]), fmt.Sprint(policy))
	})
}

// assertQueueMoves emite uma apólice para outra cotação e espera por ela. Como as
// mensagens são lidas em ordem, isso prova que a anterior foi tratada e não travou a fila.
func (s *scenario) assertQueueMoves(ctx context.Context) error {
	next := &scenario{app: s.app}
	if err := next.createQuote(ctx); err != nil {
		return err
	}
	if err := next.issuePolicy(ctx, 333333, next.quoteID); err != nil {
		return err
	}
	return next.waitPolicy(ctx, 333333)
}

func decode(data []byte) (map[string]any, error) {
	var body map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&body); err != nil {
		return nil, fmt.Errorf("decodificar %q: %w", data, err)
	}
	return body, nil
}

func assertEqual[T any](what string, got, want T) error {
	if !reflect.DeepEqual(got, want) {
		return fmt.Errorf("%s = %v, esperado %v", what, got, want)
	}
	return nil
}
