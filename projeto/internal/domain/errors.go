package domain

import "errors"

var (
	ErrQuoteNotFound      = errors.New("quote not found")
	ErrCatalogUnavailable = errors.New("catalog unavailable")
)

// Violation descreve uma regra de negócio não atendida por um campo.
type Violation struct {
	Field   string
	Message string
}

// ValidationError reúne todas as violações de uma cotação.
type ValidationError struct {
	Violations []Violation
}

func (e *ValidationError) Error() string {
	return "quote violates business rules"
}
