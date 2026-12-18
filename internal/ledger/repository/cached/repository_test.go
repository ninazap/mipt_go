package cached

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ninazap/mipt_go/internal/ledger/cache"
	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

// memoryStore - in-memory реализация Store для тестов кэш-декораторов.
type memoryStore struct {
	values    map[string][]byte
	ints      map[string]int64
	getErr    error
	setErr    error
	deleteErr error
	getIntErr error
	incrErr   error
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		values: make(map[string][]byte),
		ints:   make(map[string]int64),
	}
}

func (s *memoryStore) Get(_ context.Context, key string, value any) error {
	if s.getErr != nil {
		return s.getErr
	}
	data, ok := s.values[key]
	if !ok {
		return cache.ErrCacheMiss
	}
	return json.Unmarshal(data, value)
}

func (s *memoryStore) Set(_ context.Context, key string, value any, _ time.Duration) error {
	if s.setErr != nil {
		return s.setErr
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.values[key] = data
	return nil
}

func (s *memoryStore) Delete(_ context.Context, key string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	delete(s.values, key)
	return nil
}

func (s *memoryStore) GetInt(_ context.Context, key string) (int64, error) {
	if s.getIntErr != nil {
		return 0, s.getIntErr
	}
	value, ok := s.ints[key]
	if !ok {
		return 0, cache.ErrCacheMiss
	}
	return value, nil
}

func (s *memoryStore) Incr(_ context.Context, key string) (int64, error) {
	if s.incrErr != nil {
		return 0, s.incrErr
	}
	s.ints[key]++
	return s.ints[key], nil
}

func cacheCtx(userID int64) context.Context {
	return domain.WithUserID(context.Background(), userID)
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
	transactions []domain.Transaction
	summaryCalls int
	sumCalls     int
}

func (r *fakeTransactionRepository) Add(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	r.transactions = append(r.transactions, transaction)
	return transaction, nil
}

func (r *fakeTransactionRepository) List(_ context.Context) ([]domain.Transaction, error) {
	return append([]domain.Transaction(nil), r.transactions...), nil
}

func (r *fakeTransactionRepository) SumByCategory(_ context.Context, category string) (float64, error) {
	r.sumCalls++
	var total float64
	for _, transaction := range r.transactions {
		if transaction.Category == category {
			total += transaction.Amount
		}
	}
	return total, nil
}

func (r *fakeTransactionRepository) SummaryByCategory(_ context.Context, from, to string) ([]domain.CategoryTotal, error) {
	r.summaryCalls++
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

func newCachedBudgets(inner domain.BudgetRepository, store Store) (*BudgetRepository, *cache.Metrics) {
	metrics := cache.NewMetrics()
	return NewBudgetRepository(inner, store, time.Minute, metrics), metrics
}

func newCachedTransactions(inner *fakeTransactionRepository, store Store) (*TransactionRepository, *cache.Metrics) {
	metrics := cache.NewMetrics()
	return NewTransactionRepository(inner, store, time.Minute, metrics), metrics
}

func TestBudgetListIsCached(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeBudgetRepository{budgets: map[string]domain.Budget{
		"Food": {Category: "Food", Limit: 5000},
	}}
	repository, metrics := newCachedBudgets(inner, newMemoryStore())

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
	snapshot := metrics.Snapshot()
	if snapshot.Misses != 1 || snapshot.Hits != 1 {
		t.Errorf("expected 1 miss and 1 hit, got %+v", snapshot)
	}
}

func TestBudgetSetInvalidatesListCache(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeBudgetRepository{budgets: make(map[string]domain.Budget)}
	store := newMemoryStore()
	repository, _ := newCachedBudgets(inner, store)

	if _, err := repository.List(ctx); err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if err := repository.Set(ctx, domain.Budget{Category: "Food", Limit: 5000}); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if got := store.ints["cache:version:1"]; got != 1 {
		t.Errorf("expected cache version 1 after SetBudget, got %d", got)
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
	if _, ok := store.values["budgets:all:1:1"]; !ok {
		t.Error("expected budget list under new version key")
	}
}

// blockingBudgetRepository отдаёт старый снимок бюджета после паузы, чтобы
// воспроизвести гонку cache-aside: List прочитал БД до SetBudget, а записал
// результат в кэш уже после него.
type blockingBudgetRepository struct {
	*fakeBudgetRepository
	started chan struct{}
	release chan struct{}
	blocked bool
}

func (r *blockingBudgetRepository) List(_ context.Context) ([]domain.Budget, error) {
	if !r.blocked {
		r.blocked = true
		close(r.started)
		<-r.release
		r.fakeBudgetRepository.listCalls++
		return []domain.Budget{{Category: "Food", Limit: 5000}}, nil
	}
	return r.fakeBudgetRepository.List(context.Background())
}

func TestBudgetListDoesNotCacheStaleSnapshotAfterSet(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &blockingBudgetRepository{
		fakeBudgetRepository: &fakeBudgetRepository{budgets: map[string]domain.Budget{
			"Food": {Category: "Food", Limit: 5000},
		}},
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	store := newMemoryStore()
	repository, _ := newCachedBudgets(inner, store)

	resultCh := make(chan []domain.Budget, 1)
	errCh := make(chan error, 1)
	go func() {
		budgets, err := repository.List(ctx)
		if err != nil {
			errCh <- err
			return
		}
		resultCh <- budgets
	}()
	<-inner.started

	if err := repository.Set(ctx, domain.Budget{Category: "Food", Limit: 6000}); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	close(inner.release)

	select {
	case err := <-errCh:
		t.Fatalf("first List failed: %v", err)
	case first := <-resultCh:
		if first[0].Limit != 5000 {
			t.Fatalf("expected delayed old snapshot 5000, got %v", first[0].Limit)
		}
	}

	fresh, err := repository.List(ctx)
	if err != nil {
		t.Fatalf("second List failed: %v", err)
	}
	if fresh[0].Limit != 6000 {
		t.Errorf("stale budget snapshot was served after Set: got %v", fresh[0].Limit)
	}
	if inner.listCalls != 2 {
		t.Errorf("expected fresh DB read after Set, got %d list calls", inner.listCalls)
	}
}

func TestReportSummaryIsCached(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeTransactionRepository{transactions: []domain.Transaction{
		{Amount: 100, Category: "Food", Date: "2025-01-10"},
	}}
	store := newMemoryStore()
	repository, metrics := newCachedTransactions(inner, store)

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
	snapshot := metrics.Snapshot()
	if snapshot.Misses != 1 || snapshot.Hits != 1 {
		t.Errorf("expected 1 miss and 1 hit, got %+v", snapshot)
	}
	key := "report:summary:1:0:2025-01-01:2025-01-31"
	if _, ok := store.values[key]; !ok {
		t.Errorf("expected cache key %q", key)
	}

	// Другой период - отдельный ключ кэша.
	if _, err := repository.SummaryByCategory(ctx, "2025-02-01", "2025-02-28"); err != nil {
		t.Fatalf("SummaryByCategory failed: %v", err)
	}
	if inner.summaryCalls != 2 {
		t.Errorf("expected new period not to reuse cache, got %d calls", inner.summaryCalls)
	}
}

func TestReportInvalidatedByNewTransaction(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeTransactionRepository{transactions: []domain.Transaction{
		{Amount: 100, Category: "Food", Date: "2025-01-10"},
	}}
	store := newMemoryStore()
	repository, _ := newCachedTransactions(inner, store)

	first, err := repository.SummaryByCategory(ctx, "2025-01-01", "2025-01-31")
	if err != nil {
		t.Fatalf("SummaryByCategory failed: %v", err)
	}
	if first[0].Amount != 100 {
		t.Fatalf("expected 100, got %v", first[0].Amount)
	}
	if _, err := repository.Add(ctx, domain.Transaction{Amount: 50, Category: "Food", Date: "2025-01-11"}); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	second, err := repository.SummaryByCategory(ctx, "2025-01-01", "2025-01-31")
	if err != nil {
		t.Fatalf("SummaryByCategory failed: %v", err)
	}
	if second[0].Amount != 150 {
		t.Errorf("expected fresh total 150 after Add, got %v", second[0].Amount)
	}
	if inner.summaryCalls != 2 {
		t.Errorf("expected report recompute after Add, got %d storage calls", inner.summaryCalls)
	}
	if _, ok := store.values["report:summary:1:1:2025-01-01:2025-01-31"]; !ok {
		t.Error("expected report under new version key after Add")
	}
}

func TestBatchAddsBumpVersionOnce(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeTransactionRepository{}
	store := newMemoryStore()
	repository, _ := newCachedTransactions(inner, store)
	batchCtx := domain.WithDeferredVersionBump(ctx)

	for i := 0; i < 5; i++ {
		if _, err := repository.Add(batchCtx, domain.Transaction{Amount: 10, Category: "Food", Date: "2025-01-10"}); err != nil {
			t.Fatalf("batch Add failed: %v", err)
		}
	}
	if got := store.ints["cache:version:1"]; got != 0 {
		t.Fatalf("batch Add must not bump version per row, got %d", got)
	}
	repository.InvalidateTransactions(ctx)
	if got := store.ints["cache:version:1"]; got != 1 {
		t.Fatalf("expected one version bump after batch, got %d", got)
	}
	// Обычный Add по-прежнему инвалидирует отчёт сразу.
	if _, err := repository.Add(ctx, domain.Transaction{Amount: 10, Category: "Food", Date: "2025-01-11"}); err != nil {
		t.Fatalf("single Add failed: %v", err)
	}
	if got := store.ints["cache:version:1"]; got != 2 {
		t.Errorf("expected single Add to bump version, got %d", got)
	}
}

func TestReportInvalidatedByBudgetChange(t *testing.T) {
	ctx := cacheCtx(1)
	innerTransactions := &fakeTransactionRepository{transactions: []domain.Transaction{
		{Amount: 100, Category: "Food", Date: "2025-01-10"},
	}}
	store := newMemoryStore()
	transactions, _ := newCachedTransactions(innerTransactions, store)
	innerBudgets := &fakeBudgetRepository{budgets: map[string]domain.Budget{
		"Food": {Category: "Food", Limit: 5000},
	}}
	budgets, _ := newCachedBudgets(innerBudgets, store)

	if _, err := transactions.SummaryByCategory(ctx, "2025-01-01", "2025-01-31"); err != nil {
		t.Fatalf("SummaryByCategory failed: %v", err)
	}
	if _, err := budgets.List(ctx); err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if err := budgets.Set(ctx, domain.Budget{Category: "Food", Limit: 6000}); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if _, err := transactions.SummaryByCategory(ctx, "2025-01-01", "2025-01-31"); err != nil {
		t.Fatalf("SummaryByCategory failed: %v", err)
	}
	if innerTransactions.summaryCalls != 2 {
		t.Errorf("expected report recompute after budget change, got %d calls", innerTransactions.summaryCalls)
	}
	if _, err := budgets.List(ctx); err != nil {
		t.Fatalf("List after budget change failed: %v", err)
	}
	if innerBudgets.listCalls != 2 {
		t.Errorf("expected budget list reload after budget change, got %d calls", innerBudgets.listCalls)
	}
}

func TestSumByCategoryIsNotCached(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeTransactionRepository{}
	repository, _ := newCachedTransactions(inner, newMemoryStore())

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
	ctx := cacheCtx(1)
	inner := &fakeBudgetRepository{budgets: map[string]domain.Budget{
		"Food": {Category: "Food", Limit: 5000},
	}}
	store := newMemoryStore()
	store.values["budgets:all:1:0"] = []byte("not a json")
	repository, metrics := newCachedBudgets(inner, store)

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
	if snapshot := metrics.Snapshot(); snapshot.ReadErrors != 1 || snapshot.Misses != 0 {
		t.Errorf("broken cache must count as read error, got %+v", snapshot)
	}
}

func TestCacheReadAndWriteErrorsAreCounted(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeBudgetRepository{budgets: map[string]domain.Budget{
		"Food": {Category: "Food", Limit: 5000},
	}}
	store := newMemoryStore()
	store.getErr = errors.New("redis read timeout")
	store.setErr = errors.New("redis write timeout")
	repository, metrics := newCachedBudgets(inner, store)

	for i := 0; i < 2; i++ {
		if _, err := repository.List(ctx); err != nil {
			t.Fatalf("List must fall back to storage: %v", err)
		}
	}
	snapshot := metrics.Snapshot()
	if snapshot.ReadErrors != 2 || snapshot.WriteErrors != 2 || snapshot.Misses != 0 {
		t.Errorf("unexpected metrics: %+v", snapshot)
	}
}

func TestCacheInvalidationErrorsAreCounted(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeBudgetRepository{budgets: make(map[string]domain.Budget)}
	store := newMemoryStore()
	store.incrErr = errors.New("redis incr timeout")
	repository, metrics := newCachedBudgets(inner, store)

	if err := repository.Set(ctx, domain.Budget{Category: "Food", Limit: 5000}); err != nil {
		t.Fatalf("Set must succeed even if cache invalidation failed: %v", err)
	}
	if snapshot := metrics.Snapshot(); snapshot.InvalidationErrors != 1 {
		t.Errorf("expected 1 invalidation error, got %+v", snapshot)
	}
}

func TestReportBypassesCacheWhenVersionReadFails(t *testing.T) {
	ctx := cacheCtx(1)
	inner := &fakeTransactionRepository{transactions: []domain.Transaction{
		{Amount: 100, Category: "Food", Date: "2025-01-10"},
	}}
	store := newMemoryStore()
	store.getIntErr = errors.New("redis version read timeout")
	repository, metrics := newCachedTransactions(inner, store)

	for i := 0; i < 2; i++ {
		if _, err := repository.SummaryByCategory(ctx, "2025-01-01", "2025-01-31"); err != nil {
			t.Fatalf("SummaryByCategory failed: %v", err)
		}
	}
	if inner.summaryCalls != 2 {
		t.Errorf("report must be computed from DB when cache is unavailable, got %d calls", inner.summaryCalls)
	}
	if snapshot := metrics.Snapshot(); snapshot.ReadErrors != 2 {
		t.Errorf("expected 2 read errors, got %+v", snapshot)
	}
}

func TestCacheKeysAreUserScoped(t *testing.T) {
	store := newMemoryStore()
	budgetsInner := &fakeBudgetRepository{budgets: map[string]domain.Budget{
		"Food": {Category: "Food", Limit: 5000},
	}}
	budgets, _ := newCachedBudgets(budgetsInner, store)
	transactionsInner := &fakeTransactionRepository{transactions: []domain.Transaction{
		{Amount: 100, Category: "Food", Date: "2025-01-10"},
	}}
	transactions, _ := newCachedTransactions(transactionsInner, store)

	for _, userID := range []int64{1, 2} {
		ctx := cacheCtx(userID)
		if _, err := budgets.List(ctx); err != nil {
			t.Fatalf("List failed: %v", err)
		}
		if _, err := transactions.SummaryByCategory(ctx, "2025-01-01", "2025-01-31"); err != nil {
			t.Fatalf("SummaryByCategory failed: %v", err)
		}
	}
	if budgetsInner.listCalls != 2 || transactionsInner.summaryCalls != 2 {
		t.Errorf("users must not share cache entries: list=%d summary=%d",
			budgetsInner.listCalls, transactionsInner.summaryCalls)
	}
	for _, key := range []string{
		"budgets:all:1:0", "budgets:all:2:0",
		"report:summary:1:0:2025-01-01:2025-01-31",
		"report:summary:2:0:2025-01-01:2025-01-31",
	} {
		if _, ok := store.values[key]; !ok {
			t.Errorf("expected key %q", key)
		}
	}
}

func TestCacheMethodsRequireUser(t *testing.T) {
	ctx := context.Background()
	inner := &fakeBudgetRepository{budgets: make(map[string]domain.Budget)}
	repository, _ := newCachedBudgets(inner, newMemoryStore())
	if _, err := repository.List(ctx); !errors.Is(err, domain.ErrUserIDRequired) {
		t.Errorf("expected ErrUserIDRequired, got %v", err)
	}
}
