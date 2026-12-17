package cached

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/ninazap/mipt_go/internal/ledger/cache"
	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

// startTestRedis поднимает настоящий Redis через Testcontainers.
// Если Docker не запущен, тест пропускается: остальные тесты кэша
// не требуют контейнеров и продолжают работать.
func startTestRedis(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping Testcontainers test in short mode")
	}
	testcontainers.SkipIfProviderIsNotHealthy(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "redis:7-alpine",
			ExposedPorts: []string{"6379/tcp"},
			WaitingFor:   wait.ForListeningPort("6379/tcp"),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("failed to start Redis container: %v", err)
	}
	testcontainers.CleanupContainer(t, container)

	host, err := container.Host(ctx)
	if err != nil {
		t.Fatalf("failed to resolve Redis host: %v", err)
	}
	mappedPort, err := container.MappedPort(ctx, "6379/tcp")
	if err != nil {
		t.Fatalf("failed to resolve Redis port: %v", err)
	}
	return net.JoinHostPort(host, mappedPort.Port())
}

func TestRedisCacheWithTestcontainers(t *testing.T) {
	endpoint := startTestRedis(t)

	ctx := cacheCtx(1)
	redisClient, err := cache.New(ctx, endpoint, 0, "", 500*time.Millisecond)
	if err != nil {
		t.Fatalf("cache.New failed: %v", err)
	}
	defer func() { _ = redisClient.Close() }()

	innerTransactions := &fakeTransactionRepository{transactions: []domain.Transaction{
		{Amount: 100, Category: "Food", Date: "2025-01-10"},
	}}
	transactions := NewTransactionRepository(innerTransactions, redisClient, 300*time.Millisecond, cache.NewMetrics())

	first, err := transactions.SummaryByCategory(ctx, "2025-01-01", "2025-01-31")
	if err != nil {
		t.Fatalf("first SummaryByCategory failed: %v", err)
	}
	if first[0].Amount != 100 {
		t.Fatalf("expected 100, got %v", first[0].Amount)
	}
	second, err := transactions.SummaryByCategory(ctx, "2025-01-01", "2025-01-31")
	if err != nil {
		t.Fatalf("second SummaryByCategory failed: %v", err)
	}
	if second[0].Amount != 100 || innerTransactions.summaryCalls != 1 {
		t.Fatalf("expected cache hit from real Redis, calls=%d", innerTransactions.summaryCalls)
	}

	// Новая трата увеличивает report:version, отчёт пересчитывается сразу,
	// не дожидаясь TTL.
	if _, err := transactions.Add(ctx, domain.Transaction{Amount: 50, Category: "Food", Date: "2025-01-11"}); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	afterAdd, err := transactions.SummaryByCategory(ctx, "2025-01-01", "2025-01-31")
	if err != nil {
		t.Fatalf("SummaryByCategory after Add failed: %v", err)
	}
	if afterAdd[0].Amount != 150 || innerTransactions.summaryCalls != 2 {
		t.Fatalf("expected fresh report after Add, calls=%d", innerTransactions.summaryCalls)
	}
	version, err := redisClient.GetInt(ctx, "report:version:1")
	if err != nil || version != 1 {
		t.Fatalf("expected report:version:1 = 1, got %d, err=%v", version, err)
	}

	// Реальный TTL: после истечения ключа следующий запрос снова идёт в базу.
	time.Sleep(450 * time.Millisecond)
	if _, err := transactions.SummaryByCategory(ctx, "2025-01-01", "2025-01-31"); err != nil {
		t.Fatalf("SummaryByCategory after TTL failed: %v", err)
	}
	if innerTransactions.summaryCalls != 3 {
		t.Errorf("expected expired report to be recomputed, got %d calls", innerTransactions.summaryCalls)
	}

	innerBudgets := &fakeBudgetRepository{budgets: map[string]domain.Budget{
		"Food": {Category: "Food", Limit: 5000},
	}}
	budgets := NewBudgetRepository(innerBudgets, redisClient, time.Second, cache.NewMetrics())
	for i := 0; i < 2; i++ {
		if _, err := budgets.List(ctx); err != nil {
			t.Fatalf("List failed: %v", err)
		}
	}
	if innerBudgets.listCalls != 1 {
		t.Fatalf("expected budget list hit from real Redis, calls=%d", innerBudgets.listCalls)
	}
	if err := budgets.Set(ctx, domain.Budget{Category: "Food", Limit: 6000}); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	reloaded, err := budgets.List(ctx)
	if err != nil || len(reloaded) != 1 || reloaded[0].Limit != 6000 {
		t.Fatalf("expected fresh budget after Set, got %+v, err=%v", reloaded, err)
	}
	if innerBudgets.listCalls != 2 {
		t.Errorf("expected budget list invalidation, got %d calls", innerBudgets.listCalls)
	}
}

func TestRedisCacheMissIsNotError(t *testing.T) {
	endpoint := startTestRedis(t)

	ctx := cacheCtx(1)
	redisClient, err := cache.New(ctx, endpoint, 0, "", 500*time.Millisecond)
	if err != nil {
		t.Fatalf("cache.New failed: %v", err)
	}
	defer func() { _ = redisClient.Close() }()

	var value string
	if err := redisClient.Get(ctx, "missing-key", &value); !errors.Is(err, cache.ErrCacheMiss) {
		t.Fatalf("expected ErrCacheMiss, got %v", err)
	}
	if err := redisClient.Set(ctx, "key", "value", time.Second); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if err := redisClient.Get(ctx, "key", &value); err != nil || value != "value" {
		t.Fatalf("Get failed: value=%q err=%v", value, err)
	}
}
