package domain

import "context"

// BudgetRepository - контракт хранения бюджетов, необходимый бизнес-логике.
//
// Описывает доменные операции, а не SQL: реализация может быть в PostgreSQL,
// в памяти или в другом хранилище.
type BudgetRepository interface {
	// Set создаёт бюджет или обновляет лимит существующего бюджета категории.
	Set(ctx context.Context, budget Budget) error
	// GetByCategory возвращает бюджет категории или ErrBudgetNotFound.
	GetByCategory(ctx context.Context, category string) (Budget, error)
	// List возвращает все бюджеты.
	List(ctx context.Context) ([]Budget, error)
}

// TransactionRepository - контракт хранения расходных операций.
type TransactionRepository interface {
	// Add сохраняет транзакцию и возвращает сохранённую сущность с ID.
	Add(ctx context.Context, transaction Transaction) (Transaction, error)
	// List возвращает все транзакции в порядке, пригодном для отдачи клиенту.
	List(ctx context.Context) ([]Transaction, error)
	// SumByCategory возвращает сумму расходов по категории (0, если расходов нет).
	SumByCategory(ctx context.Context, category string) (float64, error)
	// SummaryByCategory возвращает суммы расходов по категориям за период.
	SummaryByCategory(ctx context.Context, from, to string) ([]CategoryTotal, error)
}
