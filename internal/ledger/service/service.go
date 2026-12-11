// Package service содержит интерфейс приложения Ledger и его реализацию.
//
// Сервис знает только доменные сущности и доменные контракты хранения:
// правила валидации и бюджета, расчёт отчёта и импорт/экспорт CSV выполняются
// здесь, а не в HTTP/gRPC-транспорте и не в репозиториях.
package service

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

const (
	defaultCSVWorkers  = 4
	defaultCSVMaxBytes = 5 << 20 // 5 MiB
)

// Options - настройки приложения Ledger, влияющие на обработку CSV.
type Options struct {
	CSVWorkers  int
	CSVMaxBytes int64
}

// Service - интерфейс приложения Ledger, который использует gRPC-транспорт.
type Service interface {
	// SetBudget создаёт или обновляет бюджет категории.
	SetBudget(ctx context.Context, budget domain.Budget) error
	// ListBudgets возвращает все бюджеты.
	ListBudgets(ctx context.Context) ([]domain.Budget, error)
	// AddTransaction валидирует транзакцию, проверяет лимит бюджета и сохраняет её.
	AddTransaction(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error)
	// ListTransactions возвращает все транзакции.
	ListTransactions(ctx context.Context) ([]domain.Transaction, error)
	// GetReportSummary возвращает сводку расходов и выполнение бюджетов за период.
	GetReportSummary(ctx context.Context, from, to string) (*domain.ReportSummary, error)
	// ExportTransactionsCSV выгружает все транзакции в CSV.
	ExportTransactionsCSV(ctx context.Context) ([]byte, error)
	// ImportTransactionsCSV загружает транзакции из CSV и возвращает отчёт об ошибках.
	ImportTransactionsCSV(ctx context.Context, data []byte) (*domain.ImportResult, error)
}

// ledgerService - реализация Service поверх доменных репозиториев.
type ledgerService struct {
	budgets      domain.BudgetRepository
	transactions domain.TransactionRepository
	options      Options
}

var _ Service = (*ledgerService)(nil)

// New собирает сервис из доменных контрактов хранения.
func New(budgets domain.BudgetRepository, transactions domain.TransactionRepository, options Options) Service {
	if options.CSVWorkers <= 0 {
		options.CSVWorkers = defaultCSVWorkers
	}
	if options.CSVMaxBytes <= 0 {
		options.CSVMaxBytes = defaultCSVMaxBytes
	}
	return &ledgerService{
		budgets:      budgets,
		transactions: transactions,
		options:      options,
	}
}

func (s *ledgerService) SetBudget(ctx context.Context, budget domain.Budget) error {
	if err := budget.Validate(); err != nil {
		return fmt.Errorf("invalid budget: %w", err)
	}
	if err := s.budgets.Set(ctx, budget); err != nil {
		return fmt.Errorf("failed to set budget: %w", err)
	}
	return nil
}

func (s *ledgerService) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	budgets, err := s.budgets.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list budgets: %w", err)
	}
	for i := range budgets {
		budgets[i].Period = domain.PeriodMonth
	}
	if budgets == nil {
		budgets = []domain.Budget{}
	}
	return budgets, nil
}

func (s *ledgerService) AddTransaction(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	if err := validateTransaction(transaction); err != nil {
		return domain.Transaction{}, fmt.Errorf("invalid transaction: %w", err)
	}
	if err := s.checkBudget(ctx, transaction); err != nil {
		return domain.Transaction{}, err
	}
	saved, err := s.transactions.Add(ctx, transaction)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("failed to add transaction: %w", err)
	}
	return saved, nil
}

// checkBudget применяет бизнес-правило бюджета: сумма расходов по категории
// вместе с новой транзакцией не должна превышать лимит. Если бюджет
// для категории не задан, ограничение не применяется.
func (s *ledgerService) checkBudget(ctx context.Context, transaction domain.Transaction) error {
	budget, err := s.budgets.GetByCategory(ctx, transaction.Category)
	if errors.Is(err, domain.ErrBudgetNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to check budget: %w", err)
	}

	spent, err := s.transactions.SumByCategory(ctx, transaction.Category)
	if err != nil {
		return fmt.Errorf("failed to calculate spent amount: %w", err)
	}
	if spent+transaction.Amount > budget.Limit {
		return domain.ErrBudgetExceeded
	}
	return nil
}

func (s *ledgerService) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	transactions, err := s.transactions.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list transactions: %w", err)
	}
	if transactions == nil {
		transactions = []domain.Transaction{}
	}
	return transactions, nil
}

func (s *ledgerService) GetReportSummary(ctx context.Context, from, to string) (*domain.ReportSummary, error) {
	fromTime, err := domain.ParseDate(from)
	if err != nil {
		return nil, fmt.Errorf("invalid report period: %w", domain.NewValidationError("from must be in YYYY-MM-DD format"))
	}
	toTime, err := domain.ParseDate(to)
	if err != nil {
		return nil, fmt.Errorf("invalid report period: %w", domain.NewValidationError("to must be in YYYY-MM-DD format"))
	}
	if toTime.Before(fromTime) {
		return nil, fmt.Errorf("invalid report period: %w", domain.NewValidationError("to must be greater than or equal to from"))
	}

	totals, err := s.transactions.SummaryByCategory(ctx, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to calculate report: %w", err)
	}
	budgets, err := s.budgets.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list budgets: %w", err)
	}

	summary := &domain.ReportSummary{
		ByCategory: make(map[string]float64, len(totals)),
		From:       from,
		To:         to,
		Budgets:    make([]domain.BudgetUsage, 0, len(budgets)),
	}
	for _, total := range totals {
		summary.ByCategory[total.Category] = total.Amount
		summary.TotalAmount += total.Amount
	}
	for _, budget := range budgets {
		spent := summary.ByCategory[budget.Category]
		percent := 0.0
		if budget.Limit > 0 {
			percent = math.Round(spent/budget.Limit*10000) / 100
		}
		summary.Budgets = append(summary.Budgets, domain.BudgetUsage{
			Category: budget.Category,
			Limit:    budget.Limit,
			Spent:    spent,
			Percent:  percent,
		})
	}
	return summary, nil
}

// validateTransaction проверяет сумму, категорию и дату операции.
func validateTransaction(transaction domain.Transaction) error {
	if err := transaction.Validate(); err != nil {
		return err
	}
	if _, err := domain.ParseDate(transaction.Date); err != nil {
		return domain.NewValidationError("date must be in YYYY-MM-DD format")
	}
	return nil
}
