package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

// BudgetRepository - реализация domain.BudgetRepository поверх PostgreSQL.
type BudgetRepository struct {
	db *sql.DB
}

// BudgetRepository реализует доменный контракт хранения бюджетов.
var _ domain.BudgetRepository = (*BudgetRepository)(nil)

// NewBudgetRepository создаёт репозиторий бюджетов.
func NewBudgetRepository(database *sql.DB) *BudgetRepository {
	return &BudgetRepository{db: database}
}

// Set делает upsert бюджета пользователя по категории.
func (r *BudgetRepository) Set(ctx context.Context, budget domain.Budget) error {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return err
	}
	const query = `
		INSERT INTO budgets (user_id, category, limit_amount)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, category)
		DO UPDATE SET limit_amount = EXCLUDED.limit_amount, updated_at = CURRENT_TIMESTAMP
	`
	_, err = r.db.ExecContext(ctx, query, userID, budget.Category, budget.Limit)
	return err
}

// GetByCategory возвращает бюджет пользователя по категории или domain.ErrBudgetNotFound.
func (r *BudgetRepository) GetByCategory(ctx context.Context, category string) (domain.Budget, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return domain.Budget{}, err
	}
	const query = `
		SELECT category, limit_amount::float8
		FROM budgets
		WHERE user_id = $1 AND category = $2
	`
	var budget domain.Budget
	err = r.db.QueryRowContext(ctx, query, userID, category).Scan(&budget.Category, &budget.Limit)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Budget{}, domain.ErrBudgetNotFound
	}
	if err != nil {
		return domain.Budget{}, fmt.Errorf("failed to get budget: %w", err)
	}
	return budget, nil
}

// List возвращает все бюджеты пользователя, упорядоченные по категории.
func (r *BudgetRepository) List(ctx context.Context) ([]domain.Budget, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	const query = `
		SELECT category, limit_amount::float8
		FROM budgets
		WHERE user_id = $1
		ORDER BY category
	`
	rows, err := r.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var budgets []domain.Budget
	for rows.Next() {
		var budget domain.Budget
		if err := rows.Scan(&budget.Category, &budget.Limit); err != nil {
			return nil, err
		}
		budgets = append(budgets, budget)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return budgets, nil
}
