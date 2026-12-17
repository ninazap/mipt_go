package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ninazap/mipt_go/internal/ledger/domain"
	"github.com/ninazap/mipt_go/internal/ledger/service"
)

// testCtx - контекст запроса с идентификатором владельца данных.
func testCtx() context.Context {
	return domain.WithUserID(context.Background(), 1)
}

// fakeBudgetRepository - in-memory реализация domain.BudgetRepository.
type fakeBudgetRepository struct {
	budgets map[string]domain.Budget
	err     error
}

func newFakeBudgetRepository() *fakeBudgetRepository {
	return &fakeBudgetRepository{budgets: make(map[string]domain.Budget)}
}

func (r *fakeBudgetRepository) Set(_ context.Context, budget domain.Budget) error {
	if r.err != nil {
		return r.err
	}
	r.budgets[budget.Category] = budget
	return nil
}

func (r *fakeBudgetRepository) GetByCategory(_ context.Context, category string) (domain.Budget, error) {
	if r.err != nil {
		return domain.Budget{}, r.err
	}
	budget, ok := r.budgets[category]
	if !ok {
		return domain.Budget{}, domain.ErrBudgetNotFound
	}
	return budget, nil
}

func (r *fakeBudgetRepository) List(_ context.Context) ([]domain.Budget, error) {
	if r.err != nil {
		return nil, r.err
	}
	budgets := make([]domain.Budget, 0, len(r.budgets))
	for _, budget := range r.budgets {
		budgets = append(budgets, budget)
	}
	return budgets, nil
}

// fakeTransactionRepository - in-memory реализация domain.TransactionRepository.
type fakeTransactionRepository struct {
	transactions []domain.Transaction
	nextID       int64
	err          error
	budgets      *fakeBudgetRepository
}

// Add имитирует атомарную проверку лимита: в PostgreSQL она выполняется
// в транзакции с блокировкой строки бюджета.
func (r *fakeTransactionRepository) Add(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	if r.err != nil {
		return domain.Transaction{}, r.err
	}
	if r.budgets != nil {
		if budget, ok := r.budgets.budgets[transaction.Category]; ok {
			var spent float64
			for _, existing := range r.transactions {
				if existing.Category == transaction.Category {
					spent += existing.Amount
				}
			}
			if spent+transaction.Amount > budget.Limit {
				return domain.Transaction{}, domain.ErrBudgetExceeded
			}
		}
	}
	r.nextID++
	transaction.ID = r.nextID
	r.transactions = append(r.transactions, transaction)
	return transaction, nil
}

func (r *fakeTransactionRepository) List(_ context.Context) ([]domain.Transaction, error) {
	if r.err != nil {
		return nil, r.err
	}
	return append([]domain.Transaction(nil), r.transactions...), nil
}

func (r *fakeTransactionRepository) SumByCategory(_ context.Context, category string) (float64, error) {
	if r.err != nil {
		return 0, r.err
	}
	var total float64
	for _, transaction := range r.transactions {
		if transaction.Category == category {
			total += transaction.Amount
		}
	}
	return total, nil
}

func (r *fakeTransactionRepository) SummaryByCategory(_ context.Context, from, to string) ([]domain.CategoryTotal, error) {
	if r.err != nil {
		return nil, r.err
	}
	byCategory := make(map[string]float64)
	for _, transaction := range r.transactions {
		if transaction.Date >= from && transaction.Date <= to {
			byCategory[transaction.Category] += transaction.Amount
		}
	}
	totals := make([]domain.CategoryTotal, 0, len(byCategory))
	for category, amount := range byCategory {
		totals = append(totals, domain.CategoryTotal{Category: category, Amount: amount})
	}
	return totals, nil
}

func newTestService(options ...service.Options) (service.Service, *fakeBudgetRepository, *fakeTransactionRepository) {
	budgets := newFakeBudgetRepository()
	transactions := &fakeTransactionRepository{budgets: budgets}
	opts := service.Options{CSVWorkers: 4, CSVMaxBytes: 1 << 20}
	if len(options) > 0 {
		opts = options[0]
	}
	return service.New(budgets, transactions, opts), budgets, transactions
}

func TestServiceRequiresUser(t *testing.T) {
	ledgerService, _, _ := newTestService()
	if err := ledgerService.SetBudget(context.Background(), domain.Budget{Category: "Food", Limit: 100}); !errors.Is(err, domain.ErrUserIDRequired) {
		t.Fatalf("expected ErrUserIDRequired, got %v", err)
	}
	if _, err := ledgerService.ListBudgets(context.Background()); !errors.Is(err, domain.ErrUserIDRequired) {
		t.Fatalf("expected ErrUserIDRequired, got %v", err)
	}
}

func TestAddTransactionBudgetExceeded(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, repo := newTestService()

	if err := ledgerService.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 5000.0, Period: "month"}); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}

	tx1 := domain.Transaction{Amount: 3000.0, Category: "Food", Description: "Groceries", Date: "2025-01-01"}
	saved, err := ledgerService.AddTransaction(ctx, tx1)
	if err != nil {
		t.Fatalf("AddTransaction tx1 failed: %v", err)
	}
	if saved.ID == 0 {
		t.Error("expected saved transaction to have an ID")
	}

	txs, err := ledgerService.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions failed: %v", err)
	}
	if len(txs) != 1 {
		t.Errorf("expected 1 transaction, got %d", len(txs))
	}

	tx2 := domain.Transaction{Amount: 2500.0, Category: "Food", Description: "Expensive dinner", Date: "2025-01-02"}
	_, err = ledgerService.AddTransaction(ctx, tx2)
	if !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("expected domain.ErrBudgetExceeded, got %v", err)
	}

	txs, err = ledgerService.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions failed: %v", err)
	}
	if len(txs) != 1 {
		t.Errorf("expected 1 transaction after failed add, got %d", len(txs))
	}
	if len(repo.transactions) != 1 {
		t.Errorf("expected repository to receive only 1 transaction, got %d", len(repo.transactions))
	}
}

func TestAddTransactionWithoutBudget(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, _ := newTestService()

	tx := domain.Transaction{Amount: 1000.0, Category: "Transport", Description: "Metro", Date: "2025-01-01"}
	if _, err := ledgerService.AddTransaction(ctx, tx); err != nil {
		t.Fatalf("AddTransaction without budget failed: %v", err)
	}
}

func TestAddTransactionValidation(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, repo := newTestService()

	tests := []struct {
		name string
		tx   domain.Transaction
		want string
	}{
		{"zero amount", domain.Transaction{Amount: 0, Category: "Food", Date: "2025-01-01"}, "transaction amount must be greater than zero"},
		{"empty category", domain.Transaction{Amount: 100, Category: "", Date: "2025-01-01"}, "transaction category cannot be empty"},
		{"bad date", domain.Transaction{Amount: 100, Category: "Food", Date: "01.01.2025"}, "date must be in YYYY-MM-DD format"},
		{"empty date", domain.Transaction{Amount: 100, Category: "Food", Date: ""}, "date must be in YYYY-MM-DD format"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, err := ledgerService.AddTransaction(ctx, tt.tx)
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			var validationErr *domain.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("expected domain.ValidationError, got %T: %v", err, err)
			}
			if validationErr.Error() != tt.want {
				t.Errorf("expected message %q, got %q", tt.want, validationErr.Error())
			}
		})
	}
	if len(repo.transactions) != 0 {
		t.Errorf("repository must not be called for invalid transactions")
	}
}

func TestSetBudgetValidation(t *testing.T) {
	ctx := testCtx()
	ledgerService, budgets, _ := newTestService()

	err := ledgerService.SetBudget(ctx, domain.Budget{Category: "", Limit: -100.0})
	if err == nil {
		t.Fatal("expected error for invalid budget, got nil")
	}
	var validationErr *domain.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected domain.ValidationError, got %T: %v", err, err)
	}
	if len(budgets.budgets) != 0 {
		t.Error("invalid budget must not be stored")
	}

	if err := ledgerService.SetBudget(ctx, domain.Budget{Category: "Transport", Limit: 2000.0, Period: "month"}); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}
	budgetsList, err := ledgerService.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets failed: %v", err)
	}

	found := false
	for _, budget := range budgetsList {
		if budget.Category == "Transport" {
			found = true
			if budget.Period != domain.PeriodMonth {
				t.Errorf("expected period %q, got %q", domain.PeriodMonth, budget.Period)
			}
			if budget.Limit != 2000.0 {
				t.Errorf("expected limit 2000, got %v", budget.Limit)
			}
		}
	}
	if !found {
		t.Error("expected 'Transport' budget to exist")
	}
}

func TestGetReportSummary(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, _ := newTestService()

	if err := ledgerService.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 1000.0}); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}
	if err := ledgerService.SetBudget(ctx, domain.Budget{Category: "Transport", Limit: 500.0}); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}
	for _, tx := range []domain.Transaction{
		{Amount: 500.0, Category: "Food", Description: "Test", Date: "2025-09-15"},
		{Amount: 300.0, Category: "Food", Description: "Test", Date: "2025-10-01"},
		{Amount: 250.0, Category: "Transport", Description: "Test", Date: "2025-09-20"},
	} {
		if _, err := ledgerService.AddTransaction(ctx, tx); err != nil {
			t.Fatalf("AddTransaction failed: %v", err)
		}
	}

	summary, err := ledgerService.GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatalf("GetReportSummary failed: %v", err)
	}
	if summary.TotalAmount != 750.0 {
		t.Errorf("expected total 750, got %v", summary.TotalAmount)
	}
	if summary.ByCategory["Food"] != 500.0 {
		t.Errorf("expected Food 500, got %v", summary.ByCategory["Food"])
	}
	if summary.From != "2025-09-01" || summary.To != "2025-09-30" {
		t.Errorf("unexpected period: %s - %s", summary.From, summary.To)
	}

	usage := make(map[string]domain.BudgetUsage)
	for _, budgetUsage := range summary.Budgets {
		usage[budgetUsage.Category] = budgetUsage
	}
	if usage["Food"].Spent != 500.0 || usage["Food"].Percent != 50.0 {
		t.Errorf("unexpected Food usage: %+v", usage["Food"])
	}
	if usage["Transport"].Spent != 250.0 || usage["Transport"].Percent != 50.0 {
		t.Errorf("unexpected Transport usage: %+v", usage["Transport"])
	}
}

func TestGetReportSummaryInvalidPeriod(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, _ := newTestService()

	tests := []struct {
		name string
		from string
		to   string
	}{
		{"bad from", "01.09.2025", "2025-09-30"},
		{"bad to", "2025-09-01", "30.09.2025"},
		{"from after to", "2025-10-01", "2025-09-01"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, err := ledgerService.GetReportSummary(ctx, tt.from, tt.to)
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			var validationErr *domain.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("expected domain.ValidationError, got %T: %v", err, err)
			}
		})
	}
}

func TestServicePropagatesRepositoryError(t *testing.T) {
	ctx := testCtx()
	ledgerService, budgets, _ := newTestService()
	budgets.err = errors.New("storage is unavailable")

	if _, err := ledgerService.ListBudgets(ctx); err == nil {
		t.Fatal("expected error from repository, got nil")
	}
}
