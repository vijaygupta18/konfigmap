package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestMetricsRegistered(t *testing.T) {
	// Verify key metrics are not nil
	collectors := []prometheus.Collector{
		VersionsTotal, CurrentVersion, RollbacksTotal,
		CanaryInProgress, GCRunsTotal, ReconcileDuration,
	}
	for _, c := range collectors {
		if c == nil {
			t.Fatal("metric collector is nil")
		}
	}
}
