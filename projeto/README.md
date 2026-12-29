# API de cotação de seguros

API REST em Go que recebe, valida, grava e consulta cotações de seguro.

> **Status:** em desenvolvimento. Este README descreve a solução planejada.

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

A mensagem de apólice emitida tem, no mínimo, estes campos:

```json
{
  "insurance_policy_id": 756969,
  "quote_id": 22345,
  "issued_at": "2024-05-22T21:05:02Z"
}
```

## Arquitetura

O serviço segue Clean Architecture. O domínio não conhece HTTP, banco, cache nem broker: as dependências apontam sempre para dentro.

```
cmd/api/                   montagem das dependências
internal/domain/           entidades e regras de validação
internal/usecase/          criar cotação, consultar, vincular apólice
internal/parallel/         execução paralela com cancelamento e isolamento de falhas
internal/adapter/httpapi/  rotas, handlers e tradução de erros
internal/adapter/postgres/ repositório e outbox
internal/adapter/catalog/  cliente REST do catálogo e cache Redis
internal/adapter/kafka/    publicação e consumo de mensagens
migrations/                esquema do banco
mocks/catalog/             respostas do mock server
observability/             dashboard do Grafana
```

| Padrão | Onde | Por quê |
| --- | --- | --- |
| Strategy | Regras de validação | Uma regra nova não altera as existentes |
| Decorator | Cache sobre o cliente do catálogo | O caso de uso não sabe que há cache |
| Repository | Acesso às cotações | O caso de uso não depende do PostgreSQL |
| Transactional Outbox | Publicação da cotação | Uma falha do broker não perde a mensagem |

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

**Em troca:** as retentativas e o tópico de erros ficam por conta da aplicação, e o paralelismo de cada área é limitado ao número de partições. Se houvesse um único consumidor e nenhuma necessidade de reler eventos, eu usaria o RabbitMQ.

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
| Datas sem fuso horário no exemplo | São gravadas e retornadas em UTC | Evita ambiguidade entre sistemas |
| Mensagem de apólice repetida | É ignorada se a apólice já estiver vinculada | O broker pode entregar a mesma mensagem mais de uma vez |
| Mensagem inválida ou de cotação inexistente | Vai para um tópico de erros | Não bloqueia as demais e permite análise |
| Dados do cliente no evento de cotação | Não são publicados | Várias áreas podem ler o tópico |
| "Persistir somente os campos informados" | Vale para a cotação | A tabela de outbox é técnica e fica separada |

## Testes

- **Unidade:** regras de validação e casos de uso, incluindo os valores de limite.
- **Integração:** banco, cache, broker e cliente do catálogo, com contêineres reais.

Os testes ficam na mesma pasta do código testado, em arquivos terminados em `_test.go`. Essa é a convenção do Go, e não há uma pasta separada como o `src/test` do Java:

- **Acesso:** em Go, cada pasta é um pacote. Na mesma pasta, o teste alcança o que é privado do pacote, sem torná-lo público só para ser testado.
- **Programa final:** arquivos `_test.go` só são compilados pelo `go test` e não entram no executável.

```
go test ./...                          executa os testes de unidade
go test ./... -cover                   mostra também a cobertura por pacote
go test -tags=integration -p 1 ./...   inclui os testes de integração, um pacote por vez
```

Os testes de integração exigem o Docker em execução. A tag `integration` os separa para que os de unidade rodem em qualquer máquina.

## Observabilidade

- **Logs:** em JSON, com ID de rastreio e sem dados pessoais do cliente.
- **Métricas:** latência e erros por rota, acertos de cache, cotações criadas e rejeitadas, mensagens publicadas e consumidas.
- **Métrica HTTP:** um middleware do chi mede todas as rotas em `http.server.request.duration`, o nome definido pela convenção do OpenTelemetry. Os painéis de tráfego, erros e latência saem dela.
- **Métrica de cache:** `catalog.cache.lookups` conta cada consulta ao Redis como acerto, ausência ou falha, separando produtos e ofertas.
- **Traces:** da requisição HTTP até o catálogo, o banco e o broker.

O dashboard do Grafana fica versionado em JSON no repositório e é carregado automaticamente ao subir o ambiente:

| Painel | O que mostra |
| --- | --- |
| Tráfego | Requisições por segundo, por rota |
| Erros | Taxa de erro, por rota |
| Latência | p95, por rota |
| Cache | Taxa de acerto do Redis |
| Cotações | Criadas e rejeitadas, por regra violada |
| Outbox | Mensagens pendentes de publicação |
| Kafka | Atraso do consumidor de apólices emitidas |

## A completar durante a implementação

- [ ] Como executar com `docker-compose`
- [ ] Como ler e publicar mensagens manualmente, com exemplos
- [ ] Cobertura de testes obtida
