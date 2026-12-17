package domain

import "math"

// Validate проверяет инварианты расходной операции.
func (t Transaction) Validate() error {
	if math.IsNaN(t.Amount) || math.IsInf(t.Amount, 0) {
		return NewValidationError("transaction amount must be a finite number")
	}
	if t.Amount <= 0 {
		return NewValidationError("transaction amount must be greater than zero")
	}
	if t.Category == "" {
		return NewValidationError("transaction category cannot be empty")
	}
	return nil
}

// Validate проверяет инварианты бюджета.
func (b Budget) Validate() error {
	if math.IsNaN(b.Limit) || math.IsInf(b.Limit, 0) {
		return NewValidationError("budget limit must be a finite number")
	}
	if b.Limit <= 0 {
		return NewValidationError("budget limit must be positive")
	}
	if b.Category == "" {
		return NewValidationError("budget category cannot be empty")
	}
	return nil
}
