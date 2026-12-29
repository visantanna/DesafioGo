package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"

	"insurance-quote-service/internal/domain"
)

type errorResponse struct {
	Code       string              `json:"code"`
	Message    string              `json:"message"`
	Violations []violationResponse `json:"violations,omitempty"`
}

type violationResponse struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string, violations []violationResponse) {
	writeJSON(w, status, errorResponse{Code: code, Message: message, Violations: violations})
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "o corpo da requisição excede 1 MiB", nil)
		return
	}

	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) && wrongType.Field != "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "a requisição tem campos ausentes ou inválidos",
			[]violationResponse{{Field: wrongType.Field, Message: "tipo de dado inválido"}})
		return
	}

	writeError(w, http.StatusBadRequest, "MALFORMED_JSON", "o corpo da requisição não é um JSON válido", nil)
}

// writeUseCaseError traduz os erros de negócio para HTTP. Erros inesperados são
// registrados no log e não têm detalhes expostos ao cliente.
func (h *QuoteHandler) writeUseCaseError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *domain.ValidationError

	switch {
	case errors.As(err, &invalid):
		violations := make([]violationResponse, len(invalid.Violations))
		for i, v := range invalid.Violations {
			violations[i] = violationResponse(v)
		}
		writeError(w, http.StatusUnprocessableEntity, "QUOTE_REJECTED", "a cotação não atende às regras da oferta", violations)
	case errors.Is(err, domain.ErrQuoteNotFound):
		writeError(w, http.StatusNotFound, "QUOTE_NOT_FOUND", "cotação não encontrada", nil)
	case errors.Is(err, domain.ErrCatalogUnavailable):
		h.logError(r, "catalog unavailable", err)
		writeError(w, http.StatusServiceUnavailable, "CATALOG_UNAVAILABLE", "catálogo indisponível, tente novamente", nil)
	default:
		h.logError(r, "unexpected error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "erro interno", nil)
	}
}

func (h *QuoteHandler) logError(r *http.Request, message string, err error) {
	h.logger.ErrorContext(r.Context(), message,
		"error", err,
		"request_id", middleware.GetReqID(r.Context()),
	)
}
