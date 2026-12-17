package cache

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsSnapshotAndHandler(t *testing.T) {
	metrics := NewMetrics()
	metrics.RecordHit()
	metrics.RecordHit()
	metrics.RecordMiss()
	metrics.RecordReadError()
	metrics.RecordWriteError()
	metrics.RecordInvalidationError()

	snapshot := metrics.Snapshot()
	if snapshot.Hits != 2 || snapshot.Misses != 1 || snapshot.ReadErrors != 1 ||
		snapshot.WriteErrors != 1 || snapshot.InvalidationErrors != 1 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}

	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
	body := recorder.Body.String()
	for _, want := range []string{
		"ledger_cache_hits_total 2",
		"ledger_cache_misses_total 1",
		"ledger_cache_read_errors_total 1",
		"ledger_cache_write_errors_total 1",
		"ledger_cache_invalidation_errors_total 1",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics response must contain %q:\n%s", want, body)
		}
	}
}
