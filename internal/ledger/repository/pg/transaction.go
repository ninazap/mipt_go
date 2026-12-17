package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

// TransactionRepository - реализация domain.TransactionRepository поверх PostgreSQL.
type TransactionRepository struct {
	db *sql.DB
}

// TransactionRepository реализует доменный контракт хранения транзакций.
var _ domain.TransactionRepository = (*TransactionRepository)(nil)

// NewTransactionRepository создаёт репозиторий расходных операций.
func NewTransactionRepository(database *sql.DB) *TransactionRepository {
	return &TransactionRepository{db: database}
}

// Add вставляет расходную операцию, атомарно проверяя лимит бюджета.
//
// Строка бюджета блокируется через SELECT ... FOR UPDATE, поэтому две
// параллельные операции одной категории выполняются по очереди: вторая видит
// уже зафиксированную сумму первой. Без бюджета ограничение не применяется.
func (r *TransactionRepository) Add(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return domain.Transaction{}, err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var limit float64
	err = tx.QueryRowContext(ctx, `
		SELECT limit_amount::float8
		FROM budgets
		WHERE user_id = $1 AND category = $2
		FOR UPDATE
	`, userID, transaction.Category).Scan(&limit)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Бюджет не задан: ограничение не применяется.
	case err != nil:
		return domain.Transaction{}, fmt.Errorf("failed to lock budget: %w", err)
	default:
		var spent float64
		if err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(amount), 0)::float8
			FROM expenses
			WHERE user_id = $1 AND category = $2
		`, userID, transaction.Category).Scan(&spent); err != nil {
			return domain.Transaction{}, fmt.Errorf("failed to calculate spent amount: %w", err)
		}
		if spent+transaction.Amount > limit {
			return domain.Transaction{}, domain.ErrBudgetExceeded
		}
	}

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO expenses (user_id, amount, category, description, date)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`, userID, transaction.Amount, transaction.Category, transaction.Description, transaction.Date).Scan(&id)
	if err != nil {
		return domain.Transaction{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Transaction{}, fmt.Errorf("failed to commit transaction: %w", err)
	}
	transaction.ID = id
	return transaction, nil
}

// List возвращает все операции пользователя: сначала новые по дате, затем по id.
func (r *TransactionRepository) List(ctx context.Context) ([]domain.Transaction, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	const query = `
		SELECT id, amount::float8, category, description, date
		FROM expenses
		WHERE user_id = $1
		ORDER BY date DESC, id DESC
	`
	rows, err := r.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var transactions []domain.Transaction
	for rows.Next() {
		var transaction domain.Transaction
		if err := rows.Scan(
			&transaction.ID,
			&transaction.Amount,
			&transaction.Category,
			&transaction.Description,
			&transaction.Date,
		); err != nil {
			return nil, err
		}
		transactions = append(transactions, transaction)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return transactions, nil
}

// SumByCategory возвращает сумму расходов пользователя по категории.
func (r *TransactionRepository) SumByCategory(ctx context.Context, category string) (float64, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return 0, err
	}
	const query = `
		SELECT COALESCE(SUM(amount), 0)::float8
		FROM expenses
		WHERE user_id = $1 AND category = $2
	`
	var total float64
	if err := r.db.QueryRowContext(ctx, query, userID, category).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// SummaryByCategory возвращает суммы расходов пользователя по категориям за период.
func (r *TransactionRepository) SummaryByCategory(ctx context.Context, from, to string) ([]domain.CategoryTotal, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	const query = `
		SELECT category, SUM(amount)::float8
		FROM expenses
		WHERE user_id = $1 AND date BETWEEN $2 AND $3
		GROUP BY category
		ORDER BY category
	`
	rows, err := r.db.QueryContext(ctx, query, userID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var totals []domain.CategoryTotal
	for rows.Next() {
		var total domain.CategoryTotal
		if err := rows.Scan(&total.Category, &total.Amount); err != nil {
			return nil, err
		}
		totals = append(totals, total)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return totals, nil
}
