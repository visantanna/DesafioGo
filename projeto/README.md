# API de cotação de seguros

API REST em Go que recebe, valida, grava e consulta cotações de seguro.

> **Status:** em desenvolvimento. Este README descreve a solução planejada.

## Como executar

O único requisito é o Docker. Na pasta do projeto:

```
docker compose up -d --build   sobe a API e toda a infraestrutura
docker compose logs -f api     acompanha os logs da API
docker compose down            encerra e mantém os dados
docker compose down -v         encerra e apaga os dados
```

| Serviço | Endereço |
| --- | --- |
| API | `http://localhost:8080/v1/quotes` |
| Grafana, com o dashboard na página inicial | `http://localhost:3000` |
| Mock do catálogo | `http://localhost:8081/catalog-service` |
| Kafka UI, para ler e publicar mensagens | `http://localhost:8082` |

As migrations do banco são aplicadas e os tópicos do Kafka são criados automaticamente antes de a API subir. O mock tem o produto e a oferta do exemplo abaixo, além de produtos e ofertas que violam cada regra, para testar as rejeições.

### Demonstração com o Insomnia

Importe o arquivo `insomnia/insurance-quote.json` no Insomnia. O nome de cada requisição diz a regra testada e o status esperado:

| Pasta | O que mostra |
| --- | --- |
| POST - Cotação válida | Criação e valores nos limites da oferta |
| POST - Regras de negócio | Uma requisição por regra, e uma com várias violações |
| POST - Formato da requisição | JSON inválido, campos ausentes e tipos errados |
| POST - Catálogo indisponível | Resposta 503 |
| GET - Consulta | Cotação existente, inexistente e ID inválido |
| KAFKA - Evento insurance-policy-created | Emissão da apólice, repetição e eventos descartados |

A cotação válida guarda o seu ID, usado nas consultas e nos eventos. Os eventos são publicados pela API do Kafka UI.

## Como funciona

1. O cliente envia a cotação para a API.
2. O serviço busca o produto e a oferta no catálogo em paralelo, com cache.
3. O serviço executa as regras de validação em paralelo. Se houver erro, responde com todas as violações encontradas.
4. Se for válida, grava a cotação com um ID numérico e publica em `insurance-quote-received`.
5. O serviço de apólices emite a apólice e publica em `insurance-policy-created`.
6. O serviço consome essa mensagem e grava o número da apólice na cotação.

O catálogo e o serviço de apólices são externos: o primeiro é um mock server e o segundo é simulado pelo broker.

## API

| Rota | Sucesso | Erros |
| --- | --- | --- |
| `POST /v1/quotes` | 201 com a cotação criada | 400 requisição malformada, 413 corpo acima de 1 MiB, 422 regra violada, 503 catálogo indisponível |
| `GET /v1/quotes/{id}` | 200 com a cotação | 400 ID inválido, 404 não encontrada |

Exemplo de requisição para `POST /v1/quotes`:

```json
{
  "product_id": "1b2da7cc-b367-4196-8a78-9cfeec21f587",
  "offer_id": "adc56d77-348c-4bf0-908f-22d402ee715c",
  "category": "HOME",
  "total_monthly_premium_amount": 75.25,
  "total_coverage_amount": 825000.00,
  "coverages": {
    "Incêndio": 250000.00,
    "Desastres naturais": 500000.00,
    "Responsabiliadade civil": 75000.00
  },
  "assistances": ["Encanador", "Eletricista", "Chaveiro 24h"],
  "customer": {
    "document_number": "36205578900",
    "name": "John Wick",
    "type": "NATURAL",
    "gender": "MALE",
    "date_of_birth": "1973-05-02",
    "email": "johnwick@gmail.com",
    "phone_number": 11950503030
  }
}
```

A resposta traz os mesmos campos, mais `id`, `insurance_policy_id`, `created_at` e `updated_at`.

## Validações

| Item | Regra |
| --- | --- |
| Produto e oferta | Existem, estão ativos e a oferta pertence ao produto |
| Coberturas | Constam na oferta e respeitam o valor máximo de cada uma |
| Assistências | Constam na oferta |
| Prêmio mensal total | Está entre o mínimo e o máximo da oferta |
| Total de coberturas | É igual à soma das coberturas informadas |
| Dados do cliente | Campos livres, sem validação |

## Mensagens

As mensagens são em JSON e trafegam em dois tópicos do Kafka:

| Tópico | Quem publica | Quem consome |
| --- | --- | --- |
| `insurance-quote-received` | Serviço de cotação | Serviço de apólices e qualquer outra área interessada |
| `insurance-policy-created` | Serviço de apólices (simulado) | Serviço de cotação |

A chave das mensagens é o ID da cotação, o que mantém em ordem os eventos de uma mesma cotação dentro de cada tópico.

O evento de cotação recebida leva o ID da cotação, os dados do seguro e uma versão do contrato, que só recebe mudanças compatíveis. Ele não leva dados pessoais do cliente, porque várias áreas podem ler o tópico. Quem precisar desses dados consulta a API.

### Garantia de entrega: pelo menos uma vez

A entrega é *at-least-once*: toda cotação gravada tem a sua mensagem publicada em `insurance-quote-received`, mas **a mesma mensagem pode chegar mais de uma vez**. Isso ocorre quando o Kafka grava a mensagem e o serviço não consegue registrar esse envio, por exemplo:

- a API cai depois da confirmação do Kafka e antes de concluir a transação no banco;
- a confirmação do Kafka se perde ou passa do prazo, e o serviço envia de novo.

Cada consumidor deve ser idempotente, ou seja, processar a mesma mensagem duas vezes deve ter o mesmo efeito que processá-la uma vez. Em `insurance-quote-received`, a repetição é identificada pelo `quote_id`, porque cada cotação gera um único evento. Este serviço segue a mesma regra ao consumir `insurance-policy-created`.

A exceção é uma mensagem que o Kafka recusa em definitivo, como uma acima do tamanho permitido. Ela não é publicada e fica guardada no banco para análise.

### Formato

Exemplo de cotação recebida:

```json
{
  "version": 1,
  "quote_id": 22345,
  "product_id": "1b2da7cc-b367-4196-8a78-9cfeec21f587",
  "offer_id": "adc56d77-348c-4bf0-908f-22d402ee715c",
  "category": "HOME",
  "total_monthly_premium_amount": 75.25,
  "total_coverage_amount": 250000.00,
  "coverages": { "Incêndio": 250000.00 },
  "assistances": ["Encanador"],
  "created_at": "2024-05-22T20:37:17Z"
}
```

A mensagem de apólice emitida tem, no mínimo, estes campos:

```json
{
  "insurance_policy_id": 756969,
  "quote_id": 22345,
  "issued_at": "2024-05-22T21:05:02Z"
}
```

### Publicar e ler manualmente

Pela coleção do Insomnia, pelo Kafka UI, em `http://localhost:8082`, ou pelo terminal, na pasta do projeto. Para simular a emissão da apólice da cotação 1:

```
echo '{"insurance_policy_id": 756969, "quote_id": 1, "issued_at": "2024-05-22T21:05:02Z"}' | docker compose exec -T kafka /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server kafka:9092 --topic insurance-policy-created
```

Em seguida, `GET /v1/quotes/1` devolve o `insurance_policy_id`. Para ler um tópico desde o início:

```
docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server kafka:9092 --topic insurance-quote-received --from-beginning
```

## Arquitetura

O serviço segue Clean Architecture. O domínio não conhece HTTP, banco, ORM, cache nem broker: as dependências apontam sempre para dentro.

```
cmd/api/                   ponto de entrada: sinais do sistema e código de saída
insomnia/                  requisições de demonstração
internal/app/              montagem das dependências e ciclo de vida
internal/domain/           entidades e regras de validação
internal/usecase/          criar cotação, consultar, vincular apólice
internal/adapter/httpapi/  rotas, handlers e tradução de erros
internal/adapter/postgres/ repositório com GORM e outbox
internal/adapter/catalog/  cliente REST do catálogo e cache Redis
internal/adapter/kafka/    contratos, publicação e consumo de mensagens
internal/platform/         base técnica, sem regras de negócio:
  config/                    variáveis de ambiente
  outbox/                    publicação das mensagens gravadas no banco
  telemetry/                 logs, métricas e traces com OpenTelemetry
  parallel/                  execução paralela com isolamento de falhas
migrations/                esquema do banco
mocks/catalog/             respostas do mock server
observability/             dashboard do Grafana
tests/                     testes de aceitação (BDD) com godog
  features/                  cenários em Gherkin
```

### Padrões de projeto

Cada link leva ao trecho que melhor mostra o padrão no código.

**Estrutura**

| Padrão | Por quê | Código |
| --- | --- | --- |
| Ports and Adapters | O caso de uso declara o que precisa, e os adaptadores atendem. Nenhum detalhe externo entra na regra de negócio | [`Catalog` e `QuoteSaver`](internal/usecase/create_quote.go#L27-L38) |
| Injeção de dependência | As dependências chegam pelos construtores e são montadas em um só lugar, sem framework | [`app.Run`](internal/app/app.go#L76-L81) |
| Strategy | Uma regra nova não altera as existentes | [`QuoteRule` e `NewQuoteValidator`](internal/domain/validator.go#L19-L46) |
| Decorator | O cache envolve o cliente do catálogo com a mesma interface, e o caso de uso não sabe que ele existe | [`CachedFinder`](internal/adapter/catalog/cache.go#L31-L40) |
| Repository | O caso de uso não depende do PostgreSQL nem do GORM | [`QuoteRepository.FindByID`](internal/adapter/postgres/quote_repository.go#L131-L142) |
| Data Mapper | A tabela pode mudar sem obrigar a mudar a entidade de negócio | [`quoteRecord.toDomain`](internal/adapter/postgres/quote_repository.go#L85-L101) |
| DTO | O contrato da API fica separado do domínio, e o formato é conferido na entrada | [`createQuoteRequest`](internal/adapter/httpapi/request.go#L22-L31) |
| Middleware (Chain of Responsibility) | Rastreio, métricas e recuperação de panic valem para todas as rotas, na ordem declarada | [`NewRouter`](internal/adapter/httpapi/router.go#L18-L22) |

**Mensageria e dados**

| Padrão | Por quê | Código |
| --- | --- | --- |
| Transactional Outbox | Cotação e mensagem são gravadas na mesma transação: uma falha do broker não perde a mensagem | [`QuoteRepository.Save`](internal/adapter/postgres/quote_repository.go#L103-L129) |
| Polling Publisher | Um processo em segundo plano publica o que está pendente no outbox | [`Relay.Run`](internal/platform/outbox/relay.go#L64-L105) |
| Competing Consumers | Com `SKIP LOCKED`, várias instâncias dividem as mensagens pendentes sem esperar umas pelas outras | [`OutboxStore.Process`](internal/adapter/postgres/outbox_store.go#L52-L59) |
| Idempotent Consumer | A mesma apólice pode chegar mais de uma vez sem efeito duplicado | [`QuoteRepository.LinkPolicy`](internal/adapter/postgres/quote_repository.go#L144-L170) |
| Tolerant Reader | O serviço de apólices pode acrescentar campos sem quebrar este consumidor | [`policyCreatedJSON`](internal/adapter/kafka/policy_created.go#L14-L19) |
| Cache-Aside | O catálogo só é consultado quando o item não está no cache, que é preenchido em seguida | [`CachedFinder.FindProduct`](internal/adapter/catalog/cache.go#L74-L89) |

**Resiliência e concorrência**

| Padrão | Por quê | Código |
| --- | --- | --- |
| Retry com backoff exponencial | Uma queda do banco não descarta apólices, e as novas tentativas não o sobrecarregam | [`PolicyConsumer.process`](internal/adapter/kafka/consumer.go#L142-L173) |
| Fallback | Se o Redis falhar, a consulta segue para o catálogo | [`CachedFinder.lookup`](internal/adapter/catalog/cache.go#L125-L145) |
| Fan-out/Fan-in | As regras rodam em paralelo, e as violações são reunidas no final | [`QuoteValidator.Validate`](internal/domain/validator.go#L48-L74) |
| Isolamento de falhas | Um panic em uma goroutine vira erro, em vez de derrubar a aplicação | [`parallel.Run`](internal/platform/parallel/parallel.go#L19-L37) |
| Graceful Shutdown | Ao encerrar, o serviço termina as requisições em andamento antes de parar | [`serve`](internal/app/app.go#L138-L166) |

## Decisões técnicas

### Roteador HTTP: chi

| Critério | chi | net/http | Gin |
| --- | --- | --- | --- |
| Handlers padrão do Go | Sim | Sim | Não, usa `gin.Context` |
| Grupos de rotas com middlewares próprios | Sim | Montagem manual | Sim |
| Middlewares prontos | Sim | Não | Sim |
| Dependência extra | Sim | Não | Sim |

As duas rotas atuais caberiam no `net/http`. Escolhi o chi para que a API cresça sem reorganizar a camada HTTP:

- **Grupos de rotas:** autenticação e limites são aplicados a um grupo inteiro, e toda rota nova herda as regras do seu grupo. As rotas atuais ficam em `/v1`, e uma `/v2` pode conviver com elas sem quebrar os clientes.
- **Middlewares em cadeia:** rastreio, log, timeout e recuperação de erros ficam declarados em um só lugar, na ordem em que executam.
- **Baixo acoplamento:** os handlers são os do `net/http`. O OpenTelemetry e o `httptest` funcionam sem adaptação, e trocar de roteador afeta pouco além do registro das rotas.

O Gin oferece recursos parecidos, mas prende os handlers ao seu próprio contexto.

**Em troca:** há uma dependência a mais. Em um serviço que fosse permanecer com duas rotas, eu usaria só o `net/http`.

### Banco de dados: PostgreSQL

| Critério | PostgreSQL | DynamoDB | MongoDB |
| --- | --- | --- | --- |
| ID único numérico | Nativo (`IDENTITY`) | Contador ou gerador próprio | Contador ou gerador próprio |
| Cotação e mensagem na mesma transação | Sim | Sim, com o dobro do custo de escrita | Sim, exige replica set |
| Novas consultas | Um índice novo | Um índice global planejado por consulta | Um índice novo |
| Custo | Fixo, mesmo ocioso | Por requisição | Fixo, mesmo ocioso |

Os três atenderiam ao desafio. Escolhi o PostgreSQL por:

- **ID numérico nativo:** o desafio exige um identificador único em formato numérico. Uma coluna `IDENTITY` resolve isso sem peça extra.
- **Outbox simples de operar:** uma transação grava a cotação e a mensagem pendente, e um processo separado publica no broker. Se o broker cair, a mensagem não se perde. Com várias instâncias, `FOR UPDATE SKIP LOCKED` evita que duas peguem a mesma mensagem ao mesmo tempo.
- **Consultas futuras:** buscar cotações por cliente ou período exige só um índice novo, sem remodelar os dados.

O MongoDB também tem consultas flexíveis, mas não traria ganho: o formato da cotação é fixo, e o JSONB do PostgreSQL já guarda coberturas e assistências.

**Em troca:** o PostgreSQL custa o mesmo com ou sem uso. Pela minha estimativa, o DynamoDB sai mais barato até cerca de 13 cotações por segundo, na média do mês. Eu o reconsideraria com uso esporádico e acesso só por ID.

### Acesso ao banco: ORM com GORM

| Critério | GORM | pgx direto |
| --- | --- | --- |
| Gravação e leitura de uma entidade | Geradas a partir do mapeamento | SQL e `Scan` escritos à mão |
| Coluna nova | Um campo no mapeamento e nas conversões | Também o SQL e a ordem dos parâmetros |
| SQL executado | Gerado pela biblioteca | Explícito no código |
| Recursos específicos do PostgreSQL | Por cláusulas próprias ou SQL direto | Acesso completo |

Escolhi um ORM para o repositório de cotações pelas seguintes vantagens:

- **Menos código repetitivo:** não há listas de colunas, parâmetros e campos de leitura que precisam seguir a mesma ordem.
- **Manutenção:** o mapeamento da tabela fica em um só lugar, e uma coluna nova não exige revisar cada comando SQL.
- **Conversão automática:** coberturas, assistências e cliente são convertidos de e para JSONB pelo próprio mapeamento.
- **Consultas parametrizadas:** os valores são enviados separados do SQL, o que evita injeção.
- **Transações:** a cotação e a mensagem do outbox são gravadas juntas com `Transaction`, que desfaz tudo se houver erro.

O ORM é um detalhe de infraestrutura e, pela Clean Architecture, fica restrito à camada de adaptadores:

| Camada | O que contém | Conhece o GORM |
| --- | --- | --- |
| `domain` | `Quote`, sem tags de banco | Não |
| `usecase` | Interfaces `QuoteSaver` e `QuoteFinder` | Não |
| `adapter/postgres` | `QuoteRepository`, que atende às interfaces, e `quoteRecord`, que mapeia a tabela | Sim |

- **Modelos separados:** o repositório converte `Quote` em `quoteRecord` e vice-versa. Uma mudança na tabela não obriga a mudar a entidade de negócio.
- **Erros traduzidos:** o "não encontrado" do GORM vira `domain.ErrQuoteNotFound`, e o caso de uso não trata erros da biblioteca.
- **Troca isolada:** substituir o GORM afeta o adaptador e a montagem em `internal/app`, sem tocar nas regras de negócio.
- **Testes sem banco:** os casos de uso são testados com implementações simples das interfaces.

A configuração preserva o controle sobre o banco:

- **Mesmo pool:** o GORM usa as conexões do pgx, o que mantém os traces do banco.
- **Esquema nas migrations:** o `AutoMigrate` não é usado. Toda mudança no banco fica versionada em SQL.
- **Log desligado:** o log padrão do GORM escreve os valores do SQL, o que exporia dados do cliente. Os erros voltam para a aplicação, que os registra.

**Em troca:** o SQL deixa de estar visível no código, há conversões entre a entidade e o registro, reflexão a cada operação e mais uma dependência. Em consultas complexas ou de alto volume, eu usaria SQL direto sobre o mesmo pool, dentro do mesmo adaptador.

### Cache do catálogo: Redis

| Critério | Redis | Cache em memória |
| --- | --- | --- |
| Valor entre instâncias | O mesmo para todas | Pode variar até o cache expirar |
| Chamadas ao catálogo | Cache compartilhado | Uma por instância |
| Após um deploy | Continua preenchido | Começa vazio |
| Latência | Uma leitura de rede | Praticamente zero |
| Dependência extra | Sim | Não |

O serviço deve rodar em várias instâncias, por isso escolhi o Redis:

- **Mesma visão:** duas instâncias não dão respostas diferentes à mesma cotação só porque seus caches expiraram em momentos distintos.
- **Menos carga no catálogo:** o que uma instância busca serve para todas, inclusive as recém-iniciadas.
- **Invalidação central:** se uma oferta for desativada, basta apagar uma chave.

O cache guarda só produtos e ofertas que existem. Um item recém-cadastrado no catálogo fica disponível na primeira consulta, sem esperar um "não encontrado" expirar.

**Em troca:** há uma leitura de rede e mais um componente que pode falhar. Se o Redis cair, a API consulta o catálogo diretamente, com timeout curto. Em uma única instância, eu usaria o cache em memória.

**Premissa:** uma oferta desativada pode ser aceita até o cache expirar. O TTL é configurável para ajustar essa janela.

### Mensageria: Kafka

| Critério | Kafka | RabbitMQ (filas comuns) |
| --- | --- | --- |
| Várias áreas recebem o mesmo evento | Sim, um consumer group por área | Sim, uma fila por área |
| Nova área entra sem mudar este serviço | Sim | Sim |
| Nova área lê eventos anteriores à sua entrada | Sim, dentro da retenção | Não |
| Uma área relê eventos já processados | Sim, dentro da retenção | Não, é preciso republicar |
| Retentativas e fila de erros | Implementadas na aplicação | Fila de erros nativa |

Os dois entregam o mesmo evento a várias áreas. Escolhi o Kafka porque ele mantém os eventos gravados depois da leitura:

- **Consumidores futuros:** não sabemos quais áreas vão se interessar pelas cotações. Uma área de fraude que chegue meses depois, por exemplo, pode ler as cotações anteriores que ainda estiverem retidas no tópico. Em uma fila comum do RabbitMQ, ela receberia só as novas.
- **Reprocessamento:** após corrigir um erro, cada área volta a sua posição de leitura e processa de novo, sem depender deste serviço.

O RabbitMQ Streams também permite reler mensagens. Preferi o Kafka porque esse é o seu modelo central e pelo ecossistema em volta, como Kafka Connect e Schema Registry.

**Em troca:** as retentativas e o tratamento de mensagens com erro ficam por conta da aplicação, e o paralelismo de cada área é limitado ao número de partições. Se houvesse um único consumidor e nenhuma necessidade de reler eventos, eu usaria o RabbitMQ.

### Publicação confiável: Transactional Outbox

| Critério | Outbox com consulta periódica | Publicar direto após gravar | Outbox com CDC (Debezium) |
| --- | --- | --- | --- |
| Cotação gravada sem mensagem | Não ocorre | Ocorre se a API ou o broker cair | Não ocorre |
| API aceita cotações com o broker fora | Sim | Não, ou perde a mensagem | Sim |
| Atraso até publicar | Até o intervalo de consulta | Imediato | Quase imediato |
| Componente extra | Uma tabela | Nenhum | Tabela, Kafka Connect e Debezium |

O banco e o Kafka não participam da mesma transação. Sem o outbox, uma queda entre a gravação e a publicação deixaria uma cotação que o serviço de apólices nunca receberia. O fluxo é este:

1. `QuoteRepository.Save` grava a cotação e a mensagem em uma única transação.
2. O `Relay`, em segundo plano, reserva até 100 mensagens com `FOR UPDATE SKIP LOCKED`.
3. Ele as publica no Kafka e espera a confirmação de cada uma.
4. As confirmadas são apagadas da tabela. As que falharam ficam para a próxima tentativa.

- **Várias instâncias:** cada uma pula as mensagens reservadas pelas outras, sem fila de espera nem eleição de líder.
- **Broker fora do ar:** a API continua aceitando cotações. A espera entre tentativas dobra a cada falha, até 30 segundos.
- **Mensagem que o Kafka nunca aceitará:** uma mensagem acima do tamanho permitido, por exemplo, é marcada em `rejected_at` e registrada no log. Ela não bloqueia as demais e fica disponível para análise.
- **Trace completo:** o contexto do trace é gravado com a mensagem. A publicação aparece no trace da requisição que criou a cotação.
- **Clean Architecture:** o caso de uso só pede para salvar a cotação. O formato da mensagem pertence ao adaptador do Kafka, a gravação ao do PostgreSQL, e `platform/outbox` liga os dois por interfaces.
- **Cliente Kafka:** o franz-go é escrito em Go puro. A imagem final continua sem bibliotecas em C e tem integração pronta com o OpenTelemetry.

**Em troca:** a entrega é "pelo menos uma vez", e os consumidores precisam tratar repetições, como descrito em [Garantia de entrega](#garantia-de-entrega-pelo-menos-uma-vez). Entre perder e repetir uma mensagem, escolhi repetir: uma cotação perdida nunca viraria apólice. Há também uma consulta por intervalo em cada instância e uma transação aberta durante o envio. Com um volume que tornasse isso um gargalo, eu usaria o Debezium.

**Premissa:** cada cotação gera um único evento neste tópico. Se passar a gerar vários, duas instâncias poderiam publicá-los fora de ordem, e a reserva precisaria ser feita por cotação.

### Consumo de apólices: repetição e falhas

O consumidor de `insurance-policy-created` decide o destino de cada mensagem pelo tipo de falha:

| Situação | Destino |
| --- | --- |
| Apólice gravada na cotação | Leitura confirmada |
| A mesma apólice já estava gravada | Ignorada, com a leitura confirmada |
| JSON inválido, cotação inexistente ou cotação já com outra apólice | Registrada no log e descartada |
| Banco fora do ar | Nova tentativa, com espera que dobra até 30 segundos |

- **Sem perda de apólices válidas:** a leitura só é confirmada depois de a mensagem ser processada ou descartada. Se a API cair antes, o Kafka a entrega de novo.
- **Sem duplicidade:** o `UPDATE` só grava a apólice se a cotação ainda não tiver uma. A condição no próprio comando protege também contra duas instâncias simultâneas.
- **Sem limite de tentativas nas falhas passageiras:** com um limite, uma queda do banco descartaria apólices válidas.
- **Fila livre:** uma mensagem com erro, ou que cause um panic no processamento, não derruba a API nem trava as seguintes.
- **Várias instâncias:** todas usam o mesmo consumer group, e o Kafka divide as três partições entre elas.
- **Clean Architecture:** o adaptador do Kafka lê e traduz a mensagem, e o caso de uso `LinkPolicy` não sabe de onde ela veio.

**Em troca:** enquanto uma falha passageira dura, as mensagens seguintes daquela instância esperam. Como todas dependem do mesmo banco, avançar para a próxima não ajudaria. As mensagens também são processadas uma por vez em cada instância. Para um volume maior, eu processaria as partições em paralelo.

### Observabilidade: OpenTelemetry e Grafana

A aplicação gera logs, métricas e traces com o SDK do OpenTelemetry e os envia por OTLP. No ambiente local, a imagem `grafana/otel-lgtm` recebe e exibe os dados:

| Componente | Papel |
| --- | --- |
| OpenTelemetry Collector | Recebe os dados da aplicação e os distribui |
| Loki | Armazena os logs |
| Prometheus | Armazena as métricas |
| Tempo | Armazena os traces |
| Grafana | Exibe os dashboards |

- **OpenTelemetry:** é um padrão aberto. Trocar a ferramenta de observabilidade muda a configuração, não o código.
- **Grafana:** reúne os três sinais em uma só interface, e o `trace_id` liga cada log ao trace da sua requisição.
- **Imagem única:** um contêiner sobe toda a pilha local, sem depender de serviço pago.

**Em troca:** a imagem é voltada para desenvolvimento e demonstração. Em produção, o Collector enviaria os dados para a plataforma de observabilidade da empresa.

### Paralelismo: consultas e validações

| Etapa | Em paralelo | Tempo total |
| --- | --- | --- |
| Consulta ao catálogo | Produto e oferta | O da consulta mais lenta, e não a soma das duas |
| Validação | Todas as regras | O da regra mais lenta, e não a soma de todas |

- **Independência:** nenhuma consulta ou regra depende do resultado de outra. As violações são reunidas no final, sempre na mesma ordem.
- **Crescimento:** o número de regras tende a aumentar com novos produtos. O tempo de validação acompanha a regra mais lenta, e não a quantidade de regras.
- **Falha rápida:** se uma consulta ao catálogo falhar, a outra é cancelada e a API responde 503 sem esperar.
- **Isolamento:** um panic em uma regra ou consulta vira erro 500 só daquela requisição, sem derrubar a aplicação.
- **Regra não verificada:** uma regra pode consultar outro serviço e informar que não conseguiu verificar, o que é tratado como erro, e não como cotação inválida.

**Em troca:** as regras atuais só comparam valores em memória, e nelas a execução em sequência seria alguns microssegundos mais rápida. Aceitei esse custo para que o modelo comporte regras mais demoradas.

### Clean Code e convenções do Go

O código segue o Clean Code, exceto onde ele diverge das convenções do Go. Nesses pontos, preferi a forma usada pela própria linguagem e por sua biblioteca padrão:

| Clean Code recomenda | Convenção do Go adotada | Exemplo no projeto |
| --- | --- | --- |
| Retornar o resultado em vez de alterar um argumento | Funções de leitura preenchem o objeto recebido por ponteiro, indicado por `&` | `decodeJSON(w, r, &req)` |
| Lançar exceções em vez de retornar erros | O erro é um valor de retorno, conferido logo após a chamada | `if err != nil { ... }` |
| Usar nomes descritivos | Nomes curtos para variáveis de uso local e consagrado | `w` (resposta), `r` (requisição), `err` (erro) |

- **Consistência:** o código se comporta como a biblioteca padrão. `decodeJSON`, por exemplo, tem a mesma forma do `Decode` do pacote `encoding/json`.
- **Manutenção:** quem já trabalha com Go reconhece os padrões sem precisar aprender uma convenção própria do projeto.

**Em troca:** quem vem de linguagens como Java encontra um estilo menos familiar, com a conferência de erros repetida a cada chamada.

## Premissas

O enunciado deixa alguns pontos em aberto. Assumi o seguinte:

| Ponto em aberto | Premissa | Motivo |
| --- | --- | --- |
| Cobertura igual ao valor máximo | É aceita | O enunciado fala em "máximos permitidos" |
| Oferta de outro produto | É rejeitada | A oferta do catálogo já informa o seu `product_id` |
| Rotas do catálogo | `GET /catalog-service/products/{productId}` e `GET /catalog-service/offers/{offerId}` | O exemplo do enunciado devolve uma única oferta, e a cotação já informa o seu ID |
| Ordem das consultas ao catálogo | São feitas em paralelo | Nenhuma depende da outra, e o cliente recebe todas as violações de uma vez |
| Categoria | É gravada sem validação | O catálogo não retorna categoria |
| Cotação ainda sem apólice | `insurance_policy_id` é `null` | A emissão é assíncrona |
| Apólice recusada ou nunca emitida | Não é tratada: a cotação continua com `insurance_policy_id` nulo | O enunciado só define a mensagem de apólice emitida. Ver [Apólice que não é emitida](#apólice-que-não-é-emitida) |
| Datas sem fuso horário no exemplo | São gravadas e retornadas em UTC | Evita ambiguidade entre sistemas |
| Mensagem de cotação repetida | Pode ocorrer, e cada consumidor a ignora pelo `quote_id` | O outbox garante a entrega pelo menos uma vez, e não exatamente uma |
| Mensagem de apólice repetida | É ignorada se a apólice já estiver vinculada | O broker pode entregar a mesma mensagem mais de uma vez |
| Cotação que já tem outra apólice | A primeira é mantida, e a mensagem é registrada no log e descartada | Sobrescrever esconderia uma emissão em duplicidade |
| Mensagem inválida ou de cotação inexistente | É registrada no log e descartada, sem bloquear as demais | O enunciado não define o tratamento. Ver [Mensagem de apólice com erro](#mensagem-de-apólice-com-erro) |
| Dados do cliente no evento de cotação | Não são publicados | Várias áreas podem ler o tópico |
| "Persistir somente os campos informados" | O banco guarda a cotação e o necessário para processá-la. Produtos e ofertas não são copiados | Eles pertencem ao serviço de catálogo, e este serviço só os consulta e mantém em cache temporário |

### Apólice que não é emitida

O enunciado define apenas o caminho de sucesso, em que o serviço de apólices publica em `insurance-policy-created`. Ele não informa o que ocorre quando a apólice é recusada ou a emissão falha. Hoje, essa cotação fica sem apólice por tempo indeterminado, e não há como diferenciar uma emissão em andamento de uma que nunca vai ocorrer.

Em produção, esse ponto precisaria ser resolvido antes da entrega, em conjunto com a equipe do serviço de apólices. Há duas formas de receber essa informação:

- **Um novo tópico**, como `insurance-policy-rejected`, com o `quote_id` e o motivo da recusa.
- **Um campo de status na mensagem atual**, que indicaria se a apólice foi emitida ou recusada.

Nos dois casos, a cotação registraria a recusa, e a consulta passaria a informá-la. Como o contrato pertence a outro serviço e não foi especificado, preferi registrar a lacuna a criar uma regra por conta própria.

### Mensagem de apólice com erro

O enunciado também não define o que fazer com uma mensagem inválida, de uma cotação inexistente ou de uma cotação que já tem outra apólice. Hoje ela é registrada no log, com o motivo e a posição no tópico, e descartada.

Em produção, o ideal seria enviá-la a um tópico de erros (DLQ), para análise e reprocessamento. Isso depende de definir, com as equipes envolvidas, quem acompanha esse tópico e como cada erro é resolvido. Sem essa definição, preferi não criar uma fila que ninguém trataria.

## Testes

- **Unidade:** regras de validação e casos de uso, incluindo os valores de limite.
- **Integração:** banco, cache, broker e cliente do catálogo, com contêineres reais.
- **Aceitação (BDD):** cenários em português que executam a aplicação completa, da requisição HTTP até a apólice recebida pelo Kafka.

### Cenários de aceitação com godog

Os cenários ficam em `tests/features/`, no formato Dado, Quando e Então, e são executados pelo [godog](https://github.com/cucumber/godog), a implementação oficial do Cucumber para Go:

```gherkin
Cenário: Oferta deve estar ativa (422)
  Dado uma cotação válida, exceto por:
    | offer_id | "bdc56d77-348c-4bf0-908f-22d402ee715c" |
  Quando envio a cotação
  Então recebo o status 422
  E as violações são:
    | campo    | mensagem       |
    | offer_id | oferta inativa |
```

- **Leitura pelo negócio:** quem define as regras da cotação consegue ler e revisar os cenários.
- **Aplicação real:** a API sobe pela mesma função usada em produção, com PostgreSQL, Redis, Kafka e o mock do catálogo em contêineres.
- **Alinhado à demonstração:** cada requisição do Insomnia tem um cenário com o mesmo nome, e um teste falha se algum faltar.

**Em troca:** há uma dependência a mais, usada só nos testes, e uma camada entre a frase e o código. Por isso o BDD cobre apenas o comportamento da API, e os testes de unidade seguem o estilo padrão do Go.

### Organização e execução

Os testes de unidade e de integração ficam na mesma pasta do código testado, em arquivos terminados em `_test.go`. Essa é a convenção do Go, diferente do `src/test` do Java:

- **Acesso:** em Go, cada pasta é um pacote. Na mesma pasta, o teste alcança o que é privado do pacote, sem torná-lo público só para ser testado.
- **Programa final:** arquivos `_test.go` só são compilados pelo `go test` e não entram no executável.

Os testes de aceitação ficam à parte, em `tests/`, porque não pertencem a um pacote: tratam a aplicação como uma caixa-preta e a acessam só por HTTP e Kafka. Como o Go não permite importar o pacote `main`, a montagem fica em `internal/app`, usada pelo `main` e pelos testes.

```
go test ./...                          executa os testes de unidade
go test ./... -cover                   mostra também a cobertura por pacote
go test -tags=integration -p 1 ./...   inclui integração e aceitação, um pacote por vez
go test -tags=integration -v ./tests   executa só os cenários de aceitação e mostra os passos
```

Os testes de integração exigem o Docker em execução. A tag `integration` os separa para que os de unidade rodem em qualquer máquina.

## Observabilidade

- **Logs:** em JSON, com ID de rastreio e sem dados pessoais do cliente.
- **Métricas:** latência e erros por rota, acertos de cache, cotações criadas e rejeitadas, mensagens publicadas e consumidas.
- **Métrica HTTP:** um middleware do chi mede todas as rotas em `http.server.request.duration`, o nome definido pela convenção do OpenTelemetry. Os painéis de tráfego, erros e latência saem dela.
- **Latência das dependências:** `http.client.request.duration` mede cada chamada ao catálogo, separando produtos e ofertas. `db.client.operation.duration` mede as operações do PostgreSQL e do Redis. Ao comparar as duas com a latência da rota, fica visível qual dependência é o gargalo. A publicação no Kafka fica fora da comparação porque ocorre depois da resposta ao cliente.
- **Métrica de cache:** `catalog.cache.lookups` conta cada consulta ao Redis como acerto, ausência ou falha, separando produtos e ofertas.
- **Métricas do outbox:** `outbox.messages.pending` mostra quantas mensagens esperam publicação, e `outbox.publish.attempts` conta as tentativas como publicada, falha ou rejeitada.
- **Métrica do consumo:** `policy.messages.consumed` classifica as mensagens de apólice como válida, repetida, inválida (malformada, de cotação inexistente ou com outra apólice) ou erro inesperado, como o banco fora do ar. O erro inesperado conta cada tentativa.
- **Traces:** da requisição HTTP até o catálogo, o banco e o broker.

O dashboard do Grafana fica versionado em JSON no repositório e é carregado automaticamente ao subir o ambiente:

| Painel | O que mostra |
| --- | --- |
| Tráfego | Requisições por segundo, por rota |
| Erros | Taxa de erro, por rota |
| Latência | p95, por rota |
| Latência das dependências | p95 do catálogo, do Redis e do PostgreSQL |
| Cache | Taxa de acerto do Redis |
| Cotações | Criadas e rejeitadas, por regra violada |
| Outbox | Mensagens pendentes de publicação |
| Apólices recebidas | Válidas, repetidas, inválidas e erros inesperados |
| Kafka | Atraso do consumidor de apólices emitidas |

## A completar durante a implementação

- [ ] Painéis de cotações e Kafka no dashboard
- [ ] Cobertura de testes obtida
