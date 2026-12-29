//go:build integration

package catalog

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"insurance-quote-service/internal/domain"
)

// TestClientReadsMockCatalog usa os mesmos arquivos do mock que sobe com a aplicação.
func TestClientReadsMockCatalog(t *testing.T) {
	ctx := t.Context()
	container, err := testcontainers.Run(ctx, "wiremock/wiremock:3.13.1",
		testcontainers.WithExposedPorts("8080/tcp"),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath: "../../../mocks/catalog/mappings", ContainerFilePath: "/home/wiremock/", FileMode: 0o755,
		}),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/__admin/mappings").WithPort("8080/tcp")),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("subir o WireMock: %v", err)
	}
	endpoint, err := container.PortEndpoint(ctx, "8080/tcp", "http")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(endpoint+"/catalog-service", 5*time.Second)
	productID := uuid.MustParse("1b2da7cc-b367-4196-8a78-9cfeec21f587")

	product, err := client.FindProduct(ctx, productID)
	if err != nil {
		t.Fatal(err)
	}
	if want := (&domain.Product{ID: productID, Active: true}); !reflect.DeepEqual(product, want) {
		t.Errorf("produto = %+v, esperado %+v", product, want)
	}

	offer, err := client.FindOffer(ctx, anyID)
	if err != nil {
		t.Fatal(err)
	}
	if offer == nil || offer.ID != anyID || offer.ProductID != productID || !offer.Active ||
		len(offer.Coverages) != 4 || len(offer.Assistances) != 4 ||
		!offer.Coverages["Incêndio"].Equal(decimal.NewFromInt(500000)) ||
		!offer.MinPremiumAmount.Equal(decimal.RequireFromString("50.00")) ||
		!offer.MaxPremiumAmount.Equal(decimal.RequireFromString("100.74")) {
		t.Errorf("oferta = %+v", offer)
	}

	inactive, err := client.FindOffer(ctx, uuid.MustParse("bdc56d77-348c-4bf0-908f-22d402ee715c"))
	if err != nil || inactive == nil || inactive.Active {
		t.Errorf("oferta inativa = %+v, erro = %v", inactive, err)
	}

	missing, err := client.FindProduct(ctx, uuid.New())
	if missing != nil || err != nil {
		t.Errorf("produto inexistente = %v, erro = %v, esperado nil e nil", missing, err)
	}
}
