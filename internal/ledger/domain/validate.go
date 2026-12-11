package domain

// Validate проверяет инварианты расходной операции.
func (t Transaction) Validate() error {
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
	if b.Limit <= 0 {
		return NewValidationError("budget limit must be positive")
	}
	if b.Category == "" {
		return NewValidationError("budget category cannot be empty")
	}
	return nil
}
