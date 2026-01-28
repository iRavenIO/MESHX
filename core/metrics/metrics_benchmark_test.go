package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
)

var benchRegistry *MetricsRegistry

func init() {
	// Create a shared registry for benchmarks to avoid duplicate registration
	logger := zap.NewNop()
	benchRegistry = NewMetricsRegistry(logger)

	// Pre-register all metrics
	benchRegistry.RegisterCounter("benchmark_counter", "Benchmark counter", []string{"label"})
	benchRegistry.RegisterGauge("benchmark_gauge", "Benchmark gauge", []string{"label"})
	benchRegistry.RegisterCounter("benchmark_cardinality", "Benchmark cardinality", []string{"label"})
	benchRegistry.RegisterCounter("benchmark_cardinality_cached", "Benchmark cardinality cached", []string{"label"})
	benchRegistry.RegisterCounter("benchmark_concurrent", "Benchmark concurrent", []string{"label"})
}

// Benchmark_MetricsOverhead_Counter measures overhead of counter increment.
func Benchmark_MetricsOverhead_Counter(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchRegistry.IncrementCounter("benchmark_counter", prometheus.Labels{
			"label": "test",
		})
	}
}

// Benchmark_MetricsOverhead_Gauge measures overhead of gauge set.
func Benchmark_MetricsOverhead_Gauge(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchRegistry.SetGauge("benchmark_gauge", prometheus.Labels{
			"label": "test",
		}, float64(i))
	}
}

// Benchmark_GlobalHelpers_WithRegistry measures overhead of global helpers.
func Benchmark_GlobalHelpers_WithRegistry(b *testing.B) {
	InitGlobalRegistry(zap.NewNop())

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		SessionAdmitted()
	}
}

// Benchmark_CardinalityCheck_FirstTime measures cardinality check on new label.
func Benchmark_CardinalityCheck_FirstTime(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Each iteration uses unique label (first-time cardinality check)
		benchRegistry.IncrementCounter("benchmark_cardinality", prometheus.Labels{
			"label": string(rune('A' + (i % 26))),
		})
	}
}

// Benchmark_CardinalityCheck_Cached measures cardinality check on existing label.
func Benchmark_CardinalityCheck_Cached(b *testing.B) {
	// Pre-populate cardinality tracker
	benchRegistry.IncrementCounter("benchmark_cardinality_cached", prometheus.Labels{
		"label": "cached",
	})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// All iterations use same label (cached cardinality check)
		benchRegistry.IncrementCounter("benchmark_cardinality_cached", prometheus.Labels{
			"label": "cached",
		})
	}
}

// Benchmark_ConcurrentMetrics measures overhead under concurrent load.
func Benchmark_ConcurrentMetrics(b *testing.B) {
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			benchRegistry.IncrementCounter("benchmark_concurrent", prometheus.Labels{
				"label": "concurrent",
			})
		}
	})
}

// Benchmark_NoOp_Baseline measures baseline overhead (no metrics).
func Benchmark_NoOp_Baseline(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// No operation (baseline)
		_ = i
	}
}
