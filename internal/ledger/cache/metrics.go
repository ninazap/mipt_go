package cache

import (
	"fmt"
	"net/http"
	"sync/atomic"
)

// Metrics - счётчики работы кэша Ledger.
//
// Счётчики атомарные и не зависят от Redis: они доступны и при недоступном
// кэше. HTTP-обработчик отдаёт их в текстовом формате Prometheus.
type Metrics struct {
	hits               atomic.Uint64
	misses             atomic.Uint64
	readErrors         atomic.Uint64
	writeErrors        atomic.Uint64
	invalidationErrors atomic.Uint64
}

// NewMetrics создаёт набор счётчиков кэша.
func NewMetrics() *Metrics {
	return &Metrics{}
}

// Snapshot - согласованное на момент чтения значение счётчиков.
type Snapshot struct {
	Hits               uint64
	Misses             uint64
	ReadErrors         uint64
	WriteErrors        uint64
	InvalidationErrors uint64
}

// Snapshot возвращает текущие значения счётчиков.
func (m *Metrics) Snapshot() Snapshot {
	if m == nil {
		return Snapshot{}
	}
	return Snapshot{
		Hits:               m.hits.Load(),
		Misses:             m.misses.Load(),
		ReadErrors:         m.readErrors.Load(),
		WriteErrors:        m.writeErrors.Load(),
		InvalidationErrors: m.invalidationErrors.Load(),
	}
}

func (m *Metrics) RecordHit() {
	if m != nil {
		m.hits.Add(1)
	}
}

func (m *Metrics) RecordMiss() {
	if m != nil {
		m.misses.Add(1)
	}
}

func (m *Metrics) RecordReadError() {
	if m != nil {
		m.readErrors.Add(1)
	}
}

func (m *Metrics) RecordWriteError() {
	if m != nil {
		m.writeErrors.Add(1)
	}
}

func (m *Metrics) RecordInvalidationError() {
	if m != nil {
		m.invalidationErrors.Add(1)
	}
}

// Handler отдаёт счётчики в формате Prometheus text exposition.
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		snapshot := m.Snapshot()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w,
			"# TYPE ledger_cache_hits_total counter\n"+
				"ledger_cache_hits_total %d\n"+
				"# TYPE ledger_cache_misses_total counter\n"+
				"ledger_cache_misses_total %d\n"+
				"# TYPE ledger_cache_read_errors_total counter\n"+
				"ledger_cache_read_errors_total %d\n"+
				"# TYPE ledger_cache_write_errors_total counter\n"+
				"ledger_cache_write_errors_total %d\n"+
				"# TYPE ledger_cache_invalidation_errors_total counter\n"+
				"ledger_cache_invalidation_errors_total %d\n",
			snapshot.Hits, snapshot.Misses, snapshot.ReadErrors, snapshot.WriteErrors, snapshot.InvalidationErrors)
	})
}
