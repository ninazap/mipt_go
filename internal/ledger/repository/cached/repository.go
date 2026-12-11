// Package cached содержит декораторы доменных репозиториев, которые добавляют
// кэширование, не меняя бизнес-логику сервиса.
package cached

import (
	"context"
	"fmt"
	"time"

	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

const (
	budgetsKey       = "budgets:all"
	reportSummaryKey = "report:summary:%s:%s"
)

// Store - минимальный контракт кэша; его реализует Redis-клиент.
type Store interface {
	Get(ctx context.Context, key string, value any) error
	Set(ctx context.Context, key string, value any, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}

// BudgetRepository кэширует список бюджетов и сбрасывает кэш при обновлении.
type BudgetRepository struct {
	inner domain.BudgetRepository
	store Store
	ttl   time.Duration
}

var _ domain.BudgetRepository = (*BudgetRepository)(nil)

// NewBudgetRepository оборачивает репозиторий бюджетов кэшем.
func NewBudgetRepository(inner domain.BudgetRepository, store Store, ttl time.Duration) *BudgetRepository {
	return &BudgetRepository{inner: inner, store: store, ttl: ttl}
}

// Set обновляет бюджет и инвалидирует кэш списка бюджетов.
func (r *BudgetRepository) Set(ctx context.Context, budget domain.Budget) error {
	if err := r.inner.Set(ctx, budget); err != nil {
		return err
	}
	// Ошибку кэша не возвращаем: данные уже сохранены, кэш - оптимизация.
	_ = r.store.Delete(ctx, budgetsKey)
	return nil
}

// GetByCategory не кэшируется: по этому методу сервис проверяет лимит бюджета,
// и данные должны быть актуальными.
func (r *BudgetRepository) GetByCategory(ctx context.Context, category string) (domain.Budget, error) {
	return r.inner.GetByCategory(ctx, category)
}

// List отдаёт список бюджетов из кэша или из хранилища.
func (r *BudgetRepository) List(ctx context.Context) ([]domain.Budget, error) {
	var budgets []domain.Budget
	if err := r.store.Get(ctx, budgetsKey, &budgets); err == nil {
		return budgets, nil
	}

	budgets, err := r.inner.List(ctx)
	if err != nil {
		return nil, err
	}
	_ = r.store.Set(ctx, budgetsKey, budgets, r.ttl)
	return budgets, nil
}

// TransactionRepository кэширует агрегированный отчёт за период.
// Сумма по категории и список транзакций не кэшируются, чтобы правило бюджета
// и ответы API работали на актуальных данных.
type TransactionRepository struct {
	inner domain.TransactionRepository
	store Store
	ttl   time.Duration
}

var _ domain.TransactionRepository = (*TransactionRepository)(nil)

// NewTransactionRepository оборачивает репозиторий транзакций кэшем отчётов.
func NewTransactionRepository(inner domain.TransactionRepository, store Store, ttl time.Duration) *TransactionRepository {
	return &TransactionRepository{inner: inner, store: store, ttl: ttl}
}

// Add сохраняет транзакцию.
func (r *TransactionRepository) Add(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	return r.inner.Add(ctx, transaction)
}

// List возвращает список транзакций.
func (r *TransactionRepository) List(ctx context.Context) ([]domain.Transaction, error) {
	return r.inner.List(ctx)
}

// SumByCategory не кэшируется: используется в правиле бюджета.
func (r *TransactionRepository) SumByCategory(ctx context.Context, category string) (float64, error) {
	return r.inner.SumByCategory(ctx, category)
}

// SummaryByCategory отдаёт отчёт из кэша или считает его в хранилище.
func (r *TransactionRepository) SummaryByCategory(ctx context.Context, from, to string) ([]domain.CategoryTotal, error) {
	key := fmt.Sprintf(reportSummaryKey, from, to)

	var totals []domain.CategoryTotal
	if err := r.store.Get(ctx, key, &totals); err == nil {
		return totals, nil
	}

	totals, err := r.inner.SummaryByCategory(ctx, from, to)
	if err != nil {
		return nil, err
	}
	_ = r.store.Set(ctx, key, totals, r.ttl)
	return totals, nil
}
