package bench

import (
	"fmt"
	"math"
)

// ComparisonResult holds the results of comparing a benchmark against a baseline.
type ComparisonResult struct {
	Scenario         string
	Pass             bool
	Failures         []string
	TTFBDeltaPct     float64
	GoodputDeltaPct  float64
	ReorderDeltaPct  float64
	FailoverDeltaPct float64
}

// ComparisonThresholds defines the allowed variance for each metric.
type ComparisonThresholds struct {
	TTFBPct            float64 // ±15%
	GoodputPct         float64 // Must not drop >20%
	FailoverPct        float64 // ±20%
	ReorderPct         float64 // ±20%
	RetransmitPct      float64 // ±20%
	RequirePlateauOk   bool    // For S6/S6-short only
}

// DefaultThresholds returns the default comparison thresholds for regression detection.
func DefaultThresholds() ComparisonThresholds {
	return ComparisonThresholds{
		TTFBPct:          15.0,
		GoodputPct:       20.0,
		FailoverPct:      20.0,
		ReorderPct:       20.0,
		RetransmitPct:    20.0,
		RequirePlateauOk: true,
	}
}

// CompareResults compares a benchmark result against a baseline using specified thresholds.
func CompareResults(result, baseline *BenchmarkResult, thresholds ComparisonThresholds) ComparisonResult {
	cr := ComparisonResult{
		Scenario: result.Scenario,
		Pass:     true,
		Failures: make([]string, 0),
	}

	if result.Scenario != baseline.Scenario {
		cr.Pass = false
		cr.Failures = append(cr.Failures, fmt.Sprintf(
			"Scenario mismatch: result=%s baseline=%s", result.Scenario, baseline.Scenario))
		return cr
	}

	// Check TTFB P95
	cr.TTFBDeltaPct = percentDelta(result.TTFB.P95, baseline.TTFB.P95)
	if math.Abs(cr.TTFBDeltaPct) > thresholds.TTFBPct {
		cr.Pass = false
		cr.Failures = append(cr.Failures, fmt.Sprintf(
			"TTFB P95 regression: %.2fms vs baseline %.2fms (%+.1f%%, threshold ±%.1f%%)",
			result.TTFB.P95, baseline.TTFB.P95, cr.TTFBDeltaPct, thresholds.TTFBPct))
	}

	// Check goodput (asymmetric: only fail on drops >threshold)
	cr.GoodputDeltaPct = percentDelta(result.Goodput, baseline.Goodput)
	if cr.GoodputDeltaPct < -thresholds.GoodputPct {
		cr.Pass = false
		cr.Failures = append(cr.Failures, fmt.Sprintf(
			"Goodput regression: %.2f Mbps vs baseline %.2f Mbps (%+.1f%%, threshold >-%.1f%%)",
			result.Goodput, baseline.Goodput, cr.GoodputDeltaPct, thresholds.GoodputPct))
	}

	// Check failover disruption (if applicable)
	if baseline.Failover.P95 > 0 {
		cr.FailoverDeltaPct = percentDelta(result.Failover.P95, baseline.Failover.P95)
		if math.Abs(cr.FailoverDeltaPct) > thresholds.FailoverPct {
			cr.Pass = false
			cr.Failures = append(cr.Failures, fmt.Sprintf(
				"Failover disruption regression: %.2fms vs baseline %.2fms (%+.1f%%, threshold ±%.1f%%)",
				result.Failover.P95, baseline.Failover.P95, cr.FailoverDeltaPct, thresholds.FailoverPct))
		}
	}

	// Check reorder ratio
	if baseline.Reorder > 0 {
		cr.ReorderDeltaPct = percentDelta(result.Reorder, baseline.Reorder)
		if math.Abs(cr.ReorderDeltaPct) > thresholds.ReorderPct {
			cr.Pass = false
			cr.Failures = append(cr.Failures, fmt.Sprintf(
				"Reorder ratio regression: %.4f vs baseline %.4f (%+.1f%%, threshold ±%.1f%%)",
				result.Reorder, baseline.Reorder, cr.ReorderDeltaPct, thresholds.ReorderPct))
		}
	}

	// Check retransmit ratio
	if baseline.Retransmit > 0 {
		retransmitDelta := percentDelta(result.Retransmit, baseline.Retransmit)
		if math.Abs(retransmitDelta) > thresholds.RetransmitPct {
			cr.Pass = false
			cr.Failures = append(cr.Failures, fmt.Sprintf(
				"Retransmit ratio regression: %.4f vs baseline %.4f (%+.1f%%, threshold ±%.1f%%)",
				result.Retransmit, baseline.Retransmit, retransmitDelta, thresholds.RetransmitPct))
		}
	}

	// Check plateau detection for S6/S6-short
	if thresholds.RequirePlateauOk && (result.Scenario == "S6" || result.Scenario == "S6-short") {
		if !result.Resources.HeapPlateauOk {
			cr.Pass = false
			cr.Failures = append(cr.Failures, "Heap plateau check failed (monotonic growth or >2x baseline)")
		}
		if !result.Resources.GoroutinePlateauOk {
			cr.Pass = false
			cr.Failures = append(cr.Failures, "Goroutine plateau check failed (not within ±5% of baseline)")
		}
	}

	return cr
}

// percentDelta computes the percentage change from baseline to value.
// Returns (value - baseline) / baseline * 100
func percentDelta(value, baseline float64) float64 {
	if baseline == 0 {
		if value == 0 {
			return 0
		}
		return 100.0 // Arbitrary large value for 0 -> non-zero
	}
	return ((value - baseline) / baseline) * 100.0
}

// FormatComparisonResult formats a comparison result as a human-readable string.
func FormatComparisonResult(cr ComparisonResult) string {
	if cr.Pass {
		return fmt.Sprintf("[%s] PASS (TTFB %+.1f%%, Goodput %+.1f%%)",
			cr.Scenario, cr.TTFBDeltaPct, cr.GoodputDeltaPct)
	}

	result := fmt.Sprintf("[%s] FAIL\n", cr.Scenario)
	for _, failure := range cr.Failures {
		result += fmt.Sprintf("  - %s\n", failure)
	}
	return result
}
