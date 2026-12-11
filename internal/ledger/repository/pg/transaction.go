package pg

import (
	"context"
	"database/sql"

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

// Add вставляет расходную операцию и возвращает сохранённую сущность с ID.
func (r *TransactionRepository) Add(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	const query = `
		INSERT INTO expenses (amount, category, description, date)
		VALUES ($1, $2, $3, $4)
		RETURNING id
	`
	var id int64
	if err := r.db.QueryRowContext(ctx, query,
		transaction.Amount,
		transaction.Category,
		transaction.Description,
		transaction.Date,
	).Scan(&id); err != nil {
		return domain.Transaction{}, err
	}
	transaction.ID = id
	return transaction, nil
}

// List возвращает все операции: сначала новые по дате, затем по id.
func (r *TransactionRepository) List(ctx context.Context) ([]domain.Transaction, error) {
	const query = `
		SELECT id, amount::float8, category, description, date
		FROM expenses
		ORDER BY date DESC, id DESC
	`
	rows, err := r.db.QueryContext(ctx, query)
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

// SumByCategory возвращает сумму расходов по категории.
func (r *TransactionRepository) SumByCategory(ctx context.Context, category string) (float64, error) {
	const query = `
		SELECT COALESCE(SUM(amount), 0)::float8
		FROM expenses
		WHERE category = $1
	`
	var total float64
	if err := r.db.QueryRowContext(ctx, query, category).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// SummaryByCategory возвращает суммы расходов по категориям за период.
func (r *TransactionRepository) SummaryByCategory(ctx context.Context, from, to string) ([]domain.CategoryTotal, error) {
	const query = `
		SELECT category, SUM(amount)::float8
		FROM expenses
		WHERE date BETWEEN $1 AND $2
		GROUP BY category
		ORDER BY category
	`
	rows, err := r.db.QueryContext(ctx, query, from, to)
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
