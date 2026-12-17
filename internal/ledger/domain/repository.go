package domain

import "context"

// BudgetRepository - контракт хранения бюджетов, необходимый бизнес-логике.
//
// Описывает доменные операции, а не SQL: реализация может быть в PostgreSQL,
// в памяти или в другом хранилище.
type BudgetRepository interface {
	// Set создаёт бюджет или обновляет лимит существующего бюджета категории
	// текущего пользователя (user_id берётся из контекста).
	Set(ctx context.Context, budget Budget) error
	// GetByCategory возвращает бюджет пользователя по категории или ErrBudgetNotFound.
	GetByCategory(ctx context.Context, category string) (Budget, error)
	// List возвращает все бюджеты текущего пользователя.
	List(ctx context.Context) ([]Budget, error)
}

// TransactionRepository - контракт хранения расходных операций.
type TransactionRepository interface {
	// Add атомарно проверяет лимит бюджета и сохраняет транзакцию пользователя,
	// возвращая сущность с ID. Если лимит превышен, возвращает ErrBudgetExceeded.
	Add(ctx context.Context, transaction Transaction) (Transaction, error)
	// List возвращает все транзакции текущего пользователя в порядке для клиента.
	List(ctx context.Context) ([]Transaction, error)
	// SumByCategory возвращает сумму расходов пользователя по категории
	// (0, если расходов нет).
	SumByCategory(ctx context.Context, category string) (float64, error)
	// SummaryByCategory возвращает суммы расходов пользователя по категориям за период.
	SummaryByCategory(ctx context.Context, from, to string) ([]CategoryTotal, error)
}
