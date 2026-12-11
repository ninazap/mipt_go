package domain

import (
	"errors"
)

var (
	// ErrBudgetExceeded - нарушено бизнес-правило: сумма расходов по категории
	// вместе с новой транзакцией превысила лимит бюджета.
	ErrBudgetExceeded = errors.New("budget exceeded")

	// ErrBudgetNotFound - бюджет по категории не задан.
	ErrBudgetNotFound = errors.New("budget not found")

	// ErrPayloadTooLarge - загруженный CSV превышает допустимый размер.
	ErrPayloadTooLarge = errors.New("payload too large")
)

// ValidationError - ошибка валидации доменной сущности или входных данных.
//
// Error возвращает исходный текст правила без служебных префиксов, чтобы
// транспорты могли отдать его клиенту в прежнем формате.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// NewValidationError создаёт ошибку валидации с заданным текстом правила.
func NewValidationError(message string) error {
	return &ValidationError{Message: message}
}
