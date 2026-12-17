package app_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/ninazap/mipt_go/internal/config"
	"github.com/ninazap/mipt_go/internal/ledger/app"
	"github.com/ninazap/mipt_go/internal/ledger/domain"
	"github.com/ninazap/mipt_go/internal/storage"
)

// TestFactoryIntegration проверяет сборку зависимостей и работу сервиса
// с реальным PostgreSQL. Запускается только при заданном DATABASE_URL.
func TestFactoryIntegration(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("Skipping integration test: DATABASE_URL is not set")
	}

	cfg := config.Ledger{
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		RedisAddr:      "127.0.0.1:1", // заведомо недоступный Redis: кэш опционален
		ReportCacheTTL: 30 * time.Second,
		CSVMaxBytes:    1 << 20,
		CSVWorkers:     4,
	}

	baseCtx := context.Background()
	ledgerService, closeFn, err := app.New(baseCtx, cfg)
	if err != nil {
		t.Fatalf("app.New failed: %v", err)
	}
	defer func() {
		if err := closeFn(); err != nil {
			t.Errorf("closeFn failed: %v", err)
		}
	}()

	database, err := storage.Open(baseCtx, cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("storage.Open failed: %v", err)
	}
	defer func() { _ = database.Close() }()

	userID := createTestUser(t, database)
	ctx := domain.WithUserID(baseCtx, userID)

	category := "IT-" + time.Now().Format("150405.000000000")
	from, to := "2099-01-01", "2099-12-31"

	if err := ledgerService.SetBudget(ctx, domain.Budget{Category: category, Limit: 100, Period: "month"}); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}
	saved, err := ledgerService.AddTransaction(ctx, domain.Transaction{
		Amount: 40, Category: category, Description: "integration", Date: "2099-06-01",
	})
	if err != nil {
		t.Fatalf("AddTransaction failed: %v", err)
	}
	if saved.ID == 0 {
		t.Error("expected saved transaction to have an ID from PostgreSQL")
	}
	_, err = ledgerService.AddTransaction(ctx, domain.Transaction{
		Amount: 70, Category: category, Description: "over limit", Date: "2099-06-02",
	})
	if !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("expected domain.ErrBudgetExceeded, got %v", err)
	}

	budgets, err := ledgerService.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets failed: %v", err)
	}
	foundBudget := false
	for _, budget := range budgets {
		if budget.Category == category {
			foundBudget = true
			if budget.Limit != 100 {
				t.Errorf("expected limit 100, got %v", budget.Limit)
			}
			if budget.Period != domain.PeriodMonth {
				t.Errorf("expected period %q, got %q", domain.PeriodMonth, budget.Period)
			}
		}
	}
	if !foundBudget {
		t.Errorf("budget %q not found in list", category)
	}

	transactions, err := ledgerService.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions failed: %v", err)
	}
	foundTransactions := 0
	for _, transaction := range transactions {
		if transaction.Category == category {
			foundTransactions++
		}
	}
	if foundTransactions != 1 {
		t.Errorf("expected 1 stored transaction, got %d", foundTransactions)
	}

	summary, err := ledgerService.GetReportSummary(ctx, from, to)
	if err != nil {
		t.Fatalf("GetReportSummary failed: %v", err)
	}
	if summary.ByCategory[category] != 40 {
		t.Errorf("expected %q total 40, got %v", category, summary.ByCategory[category])
	}
	foundUsage := false
	for _, usage := range summary.Budgets {
		if usage.Category == category {
			foundUsage = true
			if usage.Limit != 100 || usage.Spent != 40 || usage.Percent != 40 {
				t.Errorf("unexpected budget usage: %+v", usage)
			}
		}
	}
	if !foundUsage {
		t.Errorf("budget usage for %q not found in report", category)
	}

	// Повторная установка бюджета той же категории обновляет лимит (upsert).
	upsertCategory := category + "-upsert"
	if err := ledgerService.SetBudget(ctx, domain.Budget{Category: upsertCategory, Limit: 100, Period: "month"}); err != nil {
		t.Fatalf("SetBudget (upsert, first) failed: %v", err)
	}
	if err := ledgerService.SetBudget(ctx, domain.Budget{Category: upsertCategory, Limit: 250, Period: "month"}); err != nil {
		t.Fatalf("SetBudget (upsert, second) failed: %v", err)
	}
	budgets, err = ledgerService.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets after upsert failed: %v", err)
	}
	upsertCount := 0
	for _, budget := range budgets {
		if budget.Category == upsertCategory {
			upsertCount++
			if budget.Limit != 250 {
				t.Errorf("expected upserted limit 250, got %v", budget.Limit)
			}
		}
	}
	if upsertCount != 1 {
		t.Errorf("expected exactly one budget row after upsert, got %d", upsertCount)
	}

	t.Run("user isolation", func(t *testing.T) {
		otherUserID := createTestUser(t, database)
		otherCtx := domain.WithUserID(baseCtx, otherUserID)

		otherBudgets, err := ledgerService.ListBudgets(otherCtx)
		if err != nil {
			t.Fatalf("ListBudgets for other user failed: %v", err)
		}
		if len(otherBudgets) != 0 {
			t.Errorf("other user must not see someone else's budgets: %+v", otherBudgets)
		}
		otherTransactions, err := ledgerService.ListTransactions(otherCtx)
		if err != nil {
			t.Fatalf("ListTransactions for other user failed: %v", err)
		}
		if len(otherTransactions) != 0 {
			t.Errorf("other user must not see someone else's transactions: %+v", otherTransactions)
		}
		otherSummary, err := ledgerService.GetReportSummary(otherCtx, from, to)
		if err != nil {
			t.Fatalf("GetReportSummary for other user failed: %v", err)
		}
		if otherSummary.TotalAmount != 0 || len(otherSummary.Budgets) != 0 {
			t.Errorf("other user's report must be empty: %+v", otherSummary)
		}

		// Одинаковая категория у разных пользователей - разные бюджеты.
		if err := ledgerService.SetBudget(otherCtx, domain.Budget{Category: category, Limit: 999, Period: "month"}); err != nil {
			t.Fatalf("SetBudget for other user failed: %v", err)
		}
		ownBudgets, err := ledgerService.ListBudgets(ctx)
		if err != nil {
			t.Fatalf("ListBudgets for owner failed: %v", err)
		}
		for _, budget := range ownBudgets {
			if budget.Category == category && budget.Limit != 100 {
				t.Errorf("owner's budget limit changed through another user: %v", budget.Limit)
			}
		}
	})

	t.Run("atomic budget check under concurrency", func(t *testing.T) {
		atomicCategory := "atomic-" + time.Now().Format("150405.000000000")
		if err := ledgerService.SetBudget(ctx, domain.Budget{Category: atomicCategory, Limit: 100, Period: "month"}); err != nil {
			t.Fatalf("SetBudget for atomic category failed: %v", err)
		}

		const workers = 8
		const amount = 40.0
		start := make(chan struct{})
		results := make(chan error, workers)
		var waitGroup sync.WaitGroup
		waitGroup.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer waitGroup.Done()
				<-start
				_, err := ledgerService.AddTransaction(ctx, domain.Transaction{
					Amount: amount, Category: atomicCategory, Description: "concurrent", Date: "2099-06-03",
				})
				results <- err
			}()
		}
		close(start)
		waitGroup.Wait()
		close(results)

		succeeded, exceeded := 0, 0
		for err := range results {
			switch {
			case err == nil:
				succeeded++
			case errors.Is(err, domain.ErrBudgetExceeded):
				exceeded++
			default:
				t.Errorf("unexpected concurrent add error: %v", err)
			}
		}
		if succeeded != 2 || exceeded != workers-2 {
			t.Errorf("expected 2 successful and %d exceeded transactions, got %d and %d",
				workers-2, succeeded, exceeded)
		}
		transactions, err := ledgerService.ListTransactions(ctx)
		if err != nil {
			t.Fatalf("ListTransactions failed: %v", err)
		}
		var spent float64
		for _, transaction := range transactions {
			if transaction.Category == atomicCategory {
				spent += transaction.Amount
			}
		}
		if spent != 80 {
			t.Errorf("expected spent 80 after concurrent adds, got %v", spent)
		}
	})
}

// createTestUser создаёт отдельного пользователя для интеграционного теста.
func createTestUser(t *testing.T, database *sql.DB) int64 {
	t.Helper()
	email := fmt.Sprintf("ledger-it-%d@example.com", time.Now().UnixNano())
	var userID int64
	err := database.QueryRowContext(context.Background(),
		`INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id`,
		email, "integration-test-hash",
	).Scan(&userID)
	if err != nil {
		t.Fatalf("failed to create test user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = database.ExecContext(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})
	return userID
}

// TestFactoryRejectsUnreachableDatabase проверяет, что фабрика возвращает ошибку,
// если PostgreSQL недоступен.
func TestFactoryRejectsUnreachableDatabase(t *testing.T) {
	cfg := config.Ledger{
		DatabaseURL:    "postgres://postgres:postgres@127.0.0.1:1/cashapp?sslmode=disable",
		RedisAddr:      "127.0.0.1:1",
		ReportCacheTTL: time.Second,
		CSVWorkers:     2,
		CSVMaxBytes:    1024,
	}
	if _, _, err := app.New(context.Background(), cfg); err == nil {
		t.Fatal("expected error for unreachable database")
	}
}
