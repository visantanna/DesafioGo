//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"insurance-quote-service/internal/app"
	"insurance-quote-service/internal/testsupport"
)

const (
	quoteReceivedTopic = "insurance-quote-received"
	policyCreatedTopic = "insurance-policy-created"
)

// TestFeatures executa os cenários de features/ contra a aplicação completa, montada
// pela mesma função que o main usa, com banco, cache, broker e catálogo em contêineres.
func TestFeatures(t *testing.T) {
	target := startApplication(t)

	suite := godog.TestSuite{
		Name:                "features",
		ScenarioInitializer: target.initializeScenario,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"features"},
			Strict:   true, // um passo sem implementação falha o teste
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatal("há cenários com falha")
	}
}

// TestEveryInsomniaRequestHasScenario mantém a demonstração e os testes alinhados: toda
// requisição do Insomnia precisa de um cenário com o mesmo nome.
func TestEveryInsomniaRequestHasScenario(t *testing.T) {
	data, err := os.ReadFile("../insomnia/insurance-quote.json")
	if err != nil {
		t.Fatal(err)
	}
	var export struct {
		Resources []struct {
			Type string `json:"_type"`
			Name string `json:"name"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(data, &export); err != nil {
		t.Fatal(err)
	}

	files, err := filepath.Glob("features/*.feature")
	if err != nil {
		t.Fatal(err)
	}
	var scenarios []string
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range regexp.MustCompile(`(?m)^\s*Cenário: (.+?)\s*$`).FindAllStringSubmatch(string(content), -1) {
			scenarios = append(scenarios, match[1])
		}
	}

	requests := 0
	for _, resource := range export.Resources {
		if resource.Type != "request" {
			continue
		}
		requests++
		if !slices.Contains(scenarios, resource.Name) {
			t.Errorf("a requisição %q do Insomnia não tem cenário", resource.Name)
		}
	}
	if requests == 0 {
		t.Error("nenhuma requisição encontrada no Insomnia")
	}
}

// application guarda os endereços da aplicação em teste.
type application struct {
	url    string
	broker string
}

func startApplication(t *testing.T) *application {
	t.Helper()
	// O destino da telemetria só precisa aceitar os envios.
	collector := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(collector.Close)

	target := &application{broker: testsupport.StartKafka(t, quoteReceivedTopic, policyCreatedTopic)}
	address := freeAddress(t)
	target.url = "http://" + address

	t.Setenv("HTTP_ADDRESS", address)
	t.Setenv("DATABASE_URL", startPostgres(t))
	t.Setenv("REDIS_ADDRESS", startContainer(t, "redis:7-alpine", "6379/tcp", wait.ForLog("Ready to accept connections")))
	t.Setenv("CATALOG_URL", "http://"+startCatalog(t)+"/catalog-service")
	t.Setenv("KAFKA_BROKERS", target.broker)
	t.Setenv("OUTBOX_INTERVAL", "100ms")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)

	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- app.Run(ctx) }()
	// Os Cleanups executam na ordem inversa: a aplicação para antes dos contêineres.
	t.Cleanup(func() {
		stop()
		if err := <-stopped; err != nil {
			t.Errorf("a aplicação encerrou com erro: %v", err)
		}
	})

	err := eventually(func() error {
		select {
		case err := <-stopped:
			stopped <- err
			t.Fatalf("a aplicação não subiu: %v", err)
		default:
		}
		response, err := http.Get(target.url + "/v1/quotes/1")
		if err != nil {
			return err
		}
		return response.Body.Close()
	})
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func startPostgres(t *testing.T) string {
	t.Helper()
	migrations, err := filepath.Glob("../migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine",
		tcpostgres.WithOrderedInitScripts(migrations...), tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("subir o PostgreSQL: %v", err)
	}
	url, err := container.ConnectionString(t.Context(), "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	return url
}

// startCatalog usa os mesmos arquivos do mock que sobe com o Docker Compose.
func startCatalog(t *testing.T) string {
	t.Helper()
	return startContainer(t, "wiremock/wiremock:3.13.1", "8080/tcp",
		wait.ForHTTP("/__admin/mappings").WithPort("8080/tcp"),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath: "../mocks/catalog/mappings", ContainerFilePath: "/home/wiremock/", FileMode: 0o755,
		}))
}

func startContainer(t *testing.T, image, port string, ready wait.Strategy, options ...testcontainers.ContainerCustomizer) string {
	t.Helper()
	options = append(options, testcontainers.WithExposedPorts(port), testcontainers.WithWaitStrategy(ready))
	container, err := testcontainers.Run(t.Context(), image, options...)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("subir %s: %v", image, err)
	}
	address, err := container.PortEndpoint(t.Context(), port, "")
	if err != nil {
		t.Fatal(err)
	}
	return address
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

// eventually repete a verificação até ela passar, porque a apólice é processada em
// segundo plano. Devolve o último erro se o prazo acabar.
func eventually(check func() error) error {
	deadline := time.Now().Add(20 * time.Second)
	for {
		err := check()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("prazo esgotado: %w", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
