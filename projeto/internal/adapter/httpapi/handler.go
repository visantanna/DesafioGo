package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"insurance-quote-service/internal/domain"
	"insurance-quote-service/internal/usecase"
)

const maxBodyBytes = 1 << 20 // 1 MiB

type QuoteCreator interface {
	Create(ctx context.Context, input usecase.CreateQuoteInput) (domain.Quote, error)
}

type QuoteFinder interface {
	FindByID(ctx context.Context, id int64) (domain.Quote, error)
}

type QuoteHandler struct {
	creator QuoteCreator
	finder  QuoteFinder
	logger  *slog.Logger
}

func NewQuoteHandler(creator QuoteCreator, finder QuoteFinder, logger *slog.Logger) *QuoteHandler {
	return &QuoteHandler{creator: creator, finder: finder, logger: logger}
}

func (h *QuoteHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createQuoteRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	input, violations := req.toInput()
	if len(violations) > 0 {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "a requisição tem campos ausentes ou inválidos", violations)
		return
	}

	quote, err := h.creator.Create(r.Context(), input)
	if err != nil {
		h.writeUseCaseError(w, r, err)
		return
	}

	w.Header().Set("Location", fmt.Sprintf("/v1/quotes/%d", quote.ID))
	writeJSON(w, http.StatusCreated, newQuoteResponse(quote))
}

func (h *QuoteHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "o ID da cotação deve ser um número inteiro positivo", nil)
		return
	}

	quote, err := h.finder.FindByID(r.Context(), id)
	if err != nil {
		h.writeUseCaseError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, newQuoteResponse(quote))
}

//limitado o máximo de leitura do body a maxBodyBytes 
//para proteger o servidor de ataques (evita envios de grandes payloads que usariam memoria do servidor)
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err := decoder.Decode(dst); err != nil {
		return err
	}

	var extra json.RawMessage
	switch err := decoder.Decode(&extra); {
	case errors.Is(err, io.EOF):
		return nil
	case err != nil:
		return err
	default:
		return errors.New("unexpected data after JSON body")
	}
}
