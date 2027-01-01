// Package catalog consulta produtos e ofertas no serviço de catálogo.
package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"

	"insurance-quote-service/internal/domain"
)

type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient cria o cliente. O timeout vale para cada consulta, incluindo a leitura da resposta.
func NewClient(baseURL string, timeout time.Duration) *Client {
	return &Client{baseURL: baseURL, httpClient: &http.Client{
		Timeout:   timeout,
		Transport: otelhttp.NewTransport(http.DefaultTransport), // leva o trace até o catálogo e mede a duração
	}}
}

// FindProduct devolve nil, sem erro, se o produto não existir.
func (c *Client) FindProduct(ctx context.Context, id uuid.UUID) (*domain.Product, error) {
	var body productJSON
	found, err := c.get(ctx, "product", "/products/"+id.String(), &body)
	if err != nil || !found {
		return nil, err
	}
	return body.toDomain(), nil
}

// FindOffer devolve nil, sem erro, se a oferta não existir.
func (c *Client) FindOffer(ctx context.Context, id uuid.UUID) (*domain.Offer, error) {
	var body offerJSON
	found, err := c.get(ctx, "offer", "/offers/"+id.String(), &body)
	if err != nil || !found {
		return nil, err
	}
	return body.toDomain(), nil
}

// get lê a resposta em dst e informa se o item existe. Qualquer outra falha, como
// timeout, status inesperado ou JSON inválido, vira domain.ErrCatalogUnavailable.
func (c *Client) get(ctx context.Context, item, path string, dst any) (found bool, err error) {
	// Separa produtos e ofertas em http.client.request.duration. O Labeler é novo porque
	// o do contexto pertence à requisição recebida pela API.
	labeler := &otelhttp.Labeler{}
	labeler.Add(attribute.String("catalog.item", item))
	ctx = otelhttp.ContextWithLabeler(ctx, labeler)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return false, fmt.Errorf("create catalog request: %w", err)
	}

	res, err := c.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("%w: %w", domain.ErrCatalogUnavailable, err)
	}
	defer res.Body.Close()

	switch res.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(res.Body).Decode(dst); err != nil {
			return false, fmt.Errorf("%w: decode %s: %w", domain.ErrCatalogUnavailable, path, err)
		}
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("%w: %s returned status %d", domain.ErrCatalogUnavailable, path, res.StatusCode)
	}
}
