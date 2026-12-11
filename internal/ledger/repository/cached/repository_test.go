package cached

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

// memoryStore - in-memory реализация Store для тестов кэш-декораторов.
type memoryStore struct {
	values map[string][]byte
}

func newMemoryStore() *memoryStore {
	return &memoryStore{values: make(map[string][]byte)}
}

func (s *memoryStore) Get(_ context.Context, key string, value any) error {
	data, ok := s.values[key]
	if !ok {
		return errors.New("cache miss")
	}
	return json.Unmarshal(data, value)
}

func (s *memoryStore) Set(_ context.Context, key string, value any, _ time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.values[key] = data
	return nil
}

func (s *memoryStore) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

type fakeBudgetRepository struct {
	budgets   map[string]domain.Budget
	listCalls int
}

func (r *fakeBudgetRepository) Set(_ context.Context, budget domain.Budget) error {
	r.budgets[budget.Category] = budget
	return nil
}

func (r *fakeBudgetRepository) GetByCategory(_ context.Context, category string) (domain.Budget, error) {
	budget, ok := r.budgets[category]
	if !ok {
		return domain.Budget{}, domain.ErrBudgetNotFound
	}
	return budget, nil
}

func (r *fakeBudgetRepository) List(_ context.Context) ([]domain.Budget, error) {
	r.listCalls++
	budgets := make([]domain.Budget, 0, len(r.budgets))
	for _, budget := range r.budgets {
		budgets = append(budgets, budget)
	}
	return budgets, nil
}

type fakeTransactionRepository struct {
	summaryCalls int
	sumCalls     int
}

func (r *fakeTransactionRepository) Add(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	return transaction, nil
}

func (r *fakeTransactionRepository) List(_ context.Context) ([]domain.Transaction, error) {
	return nil, nil
}

func (r *fakeTransactionRepository) SumByCategory(_ context.Context, _ string) (float64, error) {
	r.sumCalls++
	return 100, nil
}

func (r *fakeTransactionRepository) SummaryByCategory(_ context.Context, from, to string) ([]domain.CategoryTotal, error) {
	r.summaryCalls++
	return []domain.CategoryTotal{{Category: "Food", Amount: 100}}, nil
}

func TestBudgetListIsCached(t *testing.T) {
	ctx := context.Background()
	inner := &fakeBudgetRepository{budgets: map[string]domain.Budget{
		"Food": {Category: "Food", Limit: 5000},
	}}
	repository := NewBudgetRepository(inner, newMemoryStore(), time.Minute)

	for i := 0; i < 2; i++ {
		budgets, err := repository.List(ctx)
		if err != nil {
			t.Fatalf("List failed: %v", err)
		}
		if len(budgets) != 1 {
			t.Fatalf("expected 1 budget, got %d", len(budgets))
		}
	}
	if inner.listCalls != 1 {
		t.Errorf("expected 1 storage call for two List calls, got %d", inner.listCalls)
	}
}

func TestBudgetSetInvalidatesListCache(t *testing.T) {
	ctx := context.Background()
	inner := &fakeBudgetRepository{budgets: make(map[string]domain.Budget)}
	repository := NewBudgetRepository(inner, newMemoryStore(), time.Minute)

	if _, err := repository.List(ctx); err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if err := repository.Set(ctx, domain.Budget{Category: "Food", Limit: 5000}); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	budgets, err := repository.List(ctx)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(budgets) != 1 {
		t.Errorf("expected fresh budget after invalidation, got %d", len(budgets))
	}
	if inner.listCalls != 2 {
		t.Errorf("expected 2 storage List calls after invalidation, got %d", inner.listCalls)
	}
}

func TestReportSummaryIsCached(t *testing.T) {
	ctx := context.Background()
	inner := &fakeTransactionRepository{}
	repository := NewTransactionRepository(inner, newMemoryStore(), time.Minute)

	for i := 0; i < 2; i++ {
		totals, err := repository.SummaryByCategory(ctx, "2025-01-01", "2025-01-31")
		if err != nil {
			t.Fatalf("SummaryByCategory failed: %v", err)
		}
		if len(totals) != 1 || totals[0].Category != "Food" {
			t.Fatalf("unexpected totals: %v", totals)
		}
	}
	if inner.summaryCalls != 1 {
		t.Errorf("expected 1 storage call for two report requests, got %d", inner.summaryCalls)
	}

	// Другой период - отдельный ключ кэша.
	if _, err := repository.SummaryByCategory(ctx, "2025-02-01", "2025-02-28"); err != nil {
		t.Fatalf("SummaryByCategory failed: %v", err)
	}
	if inner.summaryCalls != 2 {
		t.Errorf("expected new period not to reuse cache, got %d calls", inner.summaryCalls)
	}
}

func TestSumByCategoryIsNotCached(t *testing.T) {
	ctx := context.Background()
	inner := &fakeTransactionRepository{}
	repository := NewTransactionRepository(inner, newMemoryStore(), time.Minute)

	for i := 0; i < 2; i++ {
		if _, err := repository.SumByCategory(ctx, "Food"); err != nil {
			t.Fatalf("SumByCategory failed: %v", err)
		}
	}
	if inner.sumCalls != 2 {
		t.Errorf("budget rule must read fresh sum, got %d storage calls", inner.sumCalls)
	}
}

func TestBudgetListFallsBackOnBadCache(t *testing.T) {
	ctx := context.Background()
	inner := &fakeBudgetRepository{budgets: map[string]domain.Budget{
		"Food": {Category: "Food", Limit: 5000},
	}}
	store := newMemoryStore()
	store.values["budgets:all"] = []byte("not a json")

	repository := NewBudgetRepository(inner, store, time.Minute)
	budgets, err := repository.List(ctx)
	if err != nil {
		t.Fatalf("List must fall back to storage on broken cache: %v", err)
	}
	if len(budgets) != 1 {
		t.Errorf("expected 1 budget, got %d", len(budgets))
	}
	if inner.listCalls != 1 {
		t.Errorf("expected storage call on cache miss, got %d", inner.listCalls)
	}
}
