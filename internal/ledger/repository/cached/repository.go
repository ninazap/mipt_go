// Package cached содержит декораторы доменных репозиториев, которые добавляют
// кэширование, не меняя бизнес-логику сервиса.
package cached

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/ninazap/mipt_go/internal/ledger/cache"
	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

const (
	// Версия данных пользователя входит и в отчёт, и в список бюджетов.
	// Любая мутация увеличивает cache:version:<user>, новые значения пишутся
	// под новым ключом. Старые ключи доистекают по TTL; SCAN/KEYS не нужны.
	versionKeyFormat = "cache:version:%d"
	budgetsKeyFormat = "budgets:all:%d:%d"
	reportSummaryKey = "report:summary:%d:%d:%s:%s"
)

// Store - минимальный контракт кэша; его реализует Redis-клиент.
type Store interface {
	Get(ctx context.Context, key string, value any) error
	Set(ctx context.Context, key string, value any, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	GetInt(ctx context.Context, key string) (int64, error)
	Incr(ctx context.Context, key string) (int64, error)
}

// versioner читает и увеличивает версию данных пользователя в кэше.
type versioner struct {
	store   Store
	metrics *cache.Metrics
}

func newVersioner(store Store, metrics *cache.Metrics) versioner {
	return versioner{store: store, metrics: metrics}
}

// current возвращает текущую версию. Отсутствие ключа - это версия 0.
// При ошибке Redis отчёт считается без кэша, чтобы не отдавать устаревшие данные.
func (v versioner) current(ctx context.Context, userID int64) (int64, bool) {
	key := fmt.Sprintf(versionKeyFormat, userID)
	version, err := v.store.GetInt(ctx, key)
	if err == nil {
		return version, true
	}
	if errors.Is(err, cache.ErrCacheMiss) {
		return 0, true
	}
	v.metrics.RecordReadError()
	log.Printf("Cache read error: %s: %v", key, err)
	return 0, false
}

// bump увеличивает версию после успешной мутации. Ошибка не отменяет уже
// сохранённые данные: она увеличивает счётчик и логируется, а старый отчёт
// доживёт максимум до TTL.
func (v versioner) bump(ctx context.Context, userID int64) {
	key := fmt.Sprintf(versionKeyFormat, userID)
	if _, err := v.store.Incr(ctx, key); err != nil {
		v.metrics.RecordInvalidationError()
		log.Printf("Cache invalidation error: %s: %v", key, err)
	}
}

// logReadError учитывает ошибку чтения, отличную от промаха.
func (v versioner) logReadError(key string, err error) {
	v.metrics.RecordReadError()
	log.Printf("Cache read error: %s: %v", key, err)
}

// logWriteError учитывает ошибку записи в кэш.
func (v versioner) logWriteError(key string, err error) {
	v.metrics.RecordWriteError()
	log.Printf("Cache write error: %s: %v", key, err)
}

// BudgetRepository кэширует список бюджетов пользователя. Изменение бюджета
// увеличивает версию данных, поэтому список и отчёт сразу читаются заново.
type BudgetRepository struct {
	inner    domain.BudgetRepository
	store    Store
	ttl      time.Duration
	metrics  *cache.Metrics
	versions versioner
}

var _ domain.BudgetRepository = (*BudgetRepository)(nil)

// NewBudgetRepository оборачивает репозиторий бюджетов кэшем.
func NewBudgetRepository(inner domain.BudgetRepository, store Store, ttl time.Duration, metrics *cache.Metrics) *BudgetRepository {
	return &BudgetRepository{
		inner:    inner,
		store:    store,
		ttl:      ttl,
		metrics:  metrics,
		versions: newVersioner(store, metrics),
	}
}

// Set обновляет бюджет и увеличивает версию данных пользователя.
// Новый список бюджетов и отчёт будут записаны под ключами новой версии,
// поэтому удалять ключи и использовать SCAN не требуется.
func (r *BudgetRepository) Set(ctx context.Context, budget domain.Budget) error {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return err
	}
	if err := r.inner.Set(ctx, budget); err != nil {
		return err
	}
	r.versions.bump(ctx, userID)
	return nil
}

// GetByCategory не кэшируется: по этому методу сервис проверяет лимит бюджета,
// и данные должны быть актуальными.
func (r *BudgetRepository) GetByCategory(ctx context.Context, category string) (domain.Budget, error) {
	if _, err := domain.RequireUserID(ctx); err != nil {
		return domain.Budget{}, err
	}
	return r.inner.GetByCategory(ctx, category)
}

// List отдаёт список бюджетов пользователя из кэша или из хранилища.
func (r *BudgetRepository) List(ctx context.Context) ([]domain.Budget, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	version, cacheable := r.versions.current(ctx, userID)
	key := ""
	if cacheable {
		key = fmt.Sprintf(budgetsKeyFormat, userID, version)
		var budgets []domain.Budget
		if err := r.store.Get(ctx, key, &budgets); err == nil {
			r.metrics.RecordHit()
			log.Printf("Cache hit: %s", key)
			return budgets, nil
		} else if errors.Is(err, cache.ErrCacheMiss) {
			r.metrics.RecordMiss()
			log.Printf("Cache miss: %s", key)
		} else {
			r.versions.logReadError(key, err)
		}
	}

	budgets, err := r.inner.List(ctx)
	if err != nil {
		return nil, err
	}
	if cacheable {
		if err := r.store.Set(ctx, key, budgets, r.ttl); err != nil {
			r.versions.logWriteError(key, err)
		} else {
			log.Printf("Cache set: %s (TTL: %v)", key, r.ttl)
		}
	}
	return budgets, nil
}

// TransactionRepository кэширует агрегированный отчёт пользователя за период.
// Сумма по категории и список транзакций не кэшируются, чтобы правило бюджета
// и ответы API работали на актуальных данных.
type TransactionRepository struct {
	inner    domain.TransactionRepository
	store    Store
	ttl      time.Duration
	metrics  *cache.Metrics
	versions versioner
}

var _ domain.TransactionRepository = (*TransactionRepository)(nil)
var _ domain.TransactionVersionInvalidator = (*TransactionRepository)(nil)

// NewTransactionRepository оборачивает репозиторий транзакций кэшем отчётов.
func NewTransactionRepository(inner domain.TransactionRepository, store Store, ttl time.Duration, metrics *cache.Metrics) *TransactionRepository {
	return &TransactionRepository{
		inner:    inner,
		store:    store,
		ttl:      ttl,
		metrics:  metrics,
		versions: newVersioner(store, metrics),
	}
}

// Add сохраняет транзакцию и увеличивает версию отчёта пользователя.
// В пакетном импорте (domain.WithDeferredVersionBump) версия не меняется:
// импорт вызывает InvalidateTransactions один раз после всех строк.
func (r *TransactionRepository) Add(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return domain.Transaction{}, err
	}
	saved, err := r.inner.Add(ctx, transaction)
	if err != nil {
		return domain.Transaction{}, err
	}
	if !domain.DeferredVersionBump(ctx) {
		r.versions.bump(ctx, userID)
	}
	return saved, nil
}

// InvalidateTransactions один раз увеличивает версию данных после импорта.
func (r *TransactionRepository) InvalidateTransactions(ctx context.Context) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return
	}
	r.versions.bump(ctx, userID)
}

// List возвращает список транзакций пользователя.
func (r *TransactionRepository) List(ctx context.Context) ([]domain.Transaction, error) {
	if _, err := domain.RequireUserID(ctx); err != nil {
		return nil, err
	}
	return r.inner.List(ctx)
}

// SumByCategory не кэшируется: сумма по категории должна быть актуальной
// при проверке лимита бюджета.
func (r *TransactionRepository) SumByCategory(ctx context.Context, category string) (float64, error) {
	if _, err := domain.RequireUserID(ctx); err != nil {
		return 0, err
	}
	return r.inner.SumByCategory(ctx, category)
}

// SummaryByCategory отдаёт итоги отчёта из кэша или считает их в хранилище.
func (r *TransactionRepository) SummaryByCategory(ctx context.Context, from, to string) ([]domain.CategoryTotal, error) {
	userID, err := domain.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}

	version, cacheable := r.versions.current(ctx, userID)
	key := ""
	if cacheable {
		key = fmt.Sprintf(reportSummaryKey, userID, version, from, to)
		var totals []domain.CategoryTotal
		if err := r.store.Get(ctx, key, &totals); err == nil {
			r.metrics.RecordHit()
			log.Printf("Cache hit: %s", key)
			return totals, nil
		} else if errors.Is(err, cache.ErrCacheMiss) {
			r.metrics.RecordMiss()
			log.Printf("Cache miss: %s", key)
		} else {
			r.versions.logReadError(key, err)
		}
	}

	totals, err := r.inner.SummaryByCategory(ctx, from, to)
	if err != nil {
		return nil, err
	}
	if cacheable {
		if err := r.store.Set(ctx, key, totals, r.ttl); err != nil {
			r.versions.logWriteError(key, err)
		} else {
			log.Printf("Cache set: %s (TTL: %v)", key, r.ttl)
		}
	}
	return totals, nil
}
