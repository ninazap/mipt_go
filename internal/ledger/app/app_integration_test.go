package app_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/ninazap/mipt_go/internal/config"
	"github.com/ninazap/mipt_go/internal/ledger/app"
	"github.com/ninazap/mipt_go/internal/ledger/domain"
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

	ctx := context.Background()
	ledgerService, closeFn, err := app.New(ctx, cfg)
	if err != nil {
		t.Fatalf("app.New failed: %v", err)
	}
	defer func() {
		if err := closeFn(); err != nil {
			t.Errorf("closeFn failed: %v", err)
		}
	}()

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
