package bench

import (
	"os"
	"testing"
)

// TestJSONSchema_ValidResult tests that a valid result passes validation.
func TestJSONSchema_ValidResult(t *testing.T) {
	result := &BenchmarkResult{
		Version:   1,
		Scenario:  "S0",
		Seed:      123,
		DurationS: 30.5,
		TTFB: PercentileMetrics{
			P50: 45.0,
			P95: 48.0,
			P99: 50.0,
		},
		Goodput: 150.0,
		Failover: PercentileMetrics{
			P50: 0,
			P95: 0,
			P99: 0,
		},
		Reorder:      0.02,
		Retransmit:   0.01,
		PathSwitches: 0,
		PerPathBytes: map[string]uint64{
			"relay1": 16777216,
		},
		Resources: ResourceMetrics{
			GoroutinesPeak:  10,
			HeapBytesPeak:   1024000,
			AllocBytesTotal: 2048000,
			AllocsTotal:     5000,
		},
	}

	if err := result.Validate(); err != nil {
		t.Errorf("Valid result failed validation: %v", err)
	}
}

// TestJSONSchema_InvalidVersion tests that invalid version fails validation.
func TestJSONSchema_InvalidVersion(t *testing.T) {
	result := &BenchmarkResult{
		Version:  999,
		Scenario: "S0",
		Seed:     123,
	}

	if err := result.Validate(); err == nil {
		t.Error("Expected validation error for invalid version")
	}
}

// TestJSONSchema_NegativeValues tests that negative values fail validation.
func TestJSONSchema_NegativeValues(t *testing.T) {
	tests := []struct {
		name   string
		result *BenchmarkResult
	}{
		{
			name: "negative duration",
			result: &BenchmarkResult{
				Version:   1,
				Scenario:  "S0",
				DurationS: -1.0,
			},
		},
		{
			name: "negative goodput",
			result: &BenchmarkResult{
				Version:   1,
				Scenario:  "S0",
				DurationS: 30.0,
				Goodput:   -100.0,
			},
		},
		{
			name: "reorder ratio out of range",
			result: &BenchmarkResult{
				Version:   1,
				Scenario:  "S0",
				DurationS: 30.0,
				Goodput:   100.0,
				Reorder:   1.5,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.result.Validate(); err == nil {
				t.Errorf("Expected validation error for %s", tt.name)
			}
		})
	}
}

// TestJSONSchema_PercentileMonotonicity tests that percentiles must be monotonic.
func TestJSONSchema_PercentileMonotonicity(t *testing.T) {
	result := &BenchmarkResult{
		Version:   1,
		Scenario:  "S0",
		Seed:      123,
		DurationS: 30.0,
		TTFB: PercentileMetrics{
			P50: 100.0,
			P95: 50.0, // Invalid: P95 < P50
			P99: 120.0,
		},
		Goodput:  100.0,
		Failover: PercentileMetrics{},
	}

	if err := result.Validate(); err == nil {
		t.Error("Expected validation error for non-monotonic percentiles")
	}
}

// TestJSONSchema_WriteAndLoad tests writing and loading JSON files.
func TestJSONSchema_WriteAndLoad(t *testing.T) {
	result := &BenchmarkResult{
		Version:   1,
		Scenario:  "S0",
		Seed:      123,
		DurationS: 30.5,
		TTFB: PercentileMetrics{
			P50: 45.0,
			P95: 48.0,
			P99: 50.0,
		},
		Goodput: 150.0,
		Failover: PercentileMetrics{
			P50: 0,
			P95: 0,
			P99: 0,
		},
		Reorder:      0.02,
		Retransmit:   0.01,
		PathSwitches: 0,
		PerPathBytes: map[string]uint64{
			"relay1": 16777216,
		},
		Resources: ResourceMetrics{
			GoroutinesPeak:  10,
			HeapBytesPeak:   1024000,
			AllocBytesTotal: 2048000,
			AllocsTotal:     5000,
		},
	}

	// Write to temp file
	tmpFile := "/tmp/test_result.json"
	defer os.Remove(tmpFile)

	err := result.WriteJSON(tmpFile)
	if err != nil {
		t.Fatalf("WriteJSON failed: %v", err)
	}

	// Load back
	loaded, err := LoadJSON(tmpFile)
	if err != nil {
		t.Fatalf("LoadJSON failed: %v", err)
	}

	// Verify key fields
	if loaded.Version != result.Version {
		t.Errorf("Version mismatch: got %d, want %d", loaded.Version, result.Version)
	}
	if loaded.Scenario != result.Scenario {
		t.Errorf("Scenario mismatch: got %s, want %s", loaded.Scenario, result.Scenario)
	}
	if loaded.Seed != result.Seed {
		t.Errorf("Seed mismatch: got %d, want %d", loaded.Seed, result.Seed)
	}
	if loaded.TTFB.P95 != result.TTFB.P95 {
		t.Errorf("TTFB P95 mismatch: got %.2f, want %.2f", loaded.TTFB.P95, result.TTFB.P95)
	}
}

// TestComputePercentiles tests percentile computation.
func TestComputePercentiles(t *testing.T) {
	values := []float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}

	metrics := ComputePercentiles(values)

	// P50 should be around 55 (median)
	if metrics.P50 < 50 || metrics.P50 > 60 {
		t.Errorf("P50 out of expected range: got %.2f", metrics.P50)
	}

	// P95 should be around 95
	if metrics.P95 < 90 || metrics.P95 > 100 {
		t.Errorf("P95 out of expected range: got %.2f", metrics.P95)
	}

	// P99 should be close to 100
	if metrics.P99 < 95 || metrics.P99 > 100 {
		t.Errorf("P99 out of expected range: got %.2f", metrics.P99)
	}

	// Check monotonicity
	if err := metrics.Validate(); err != nil {
		t.Errorf("Computed percentiles failed validation: %v", err)
	}
}

// TestCompareWithBaseline tests baseline comparison logic.
func TestCompareWithBaseline(t *testing.T) {
	baseline := &BenchmarkResult{
		Version:   1,
		Scenario:  "S0",
		Seed:      123,
		DurationS: 30.0,
		TTFB: PercentileMetrics{
			P50: 45.0,
			P95: 48.0,
			P99: 50.0,
		},
		Goodput:    150.0,
		Reorder:    0.02,
		Retransmit: 0.01,
	}

	tests := []struct {
		name      string
		result    *BenchmarkResult
		tolerance float64
		wantError bool
	}{
		{
			name: "within tolerance",
			result: &BenchmarkResult{
				Version:  1,
				Scenario: "S0",
				Seed:     456,
				TTFB: PercentileMetrics{
					P95: 50.0, // +4.2% from baseline (48.0)
				},
				Goodput:    148.0, // -1.3% from baseline (150.0)
				Reorder:    0.021,
				Retransmit: 0.011,
			},
			tolerance: 20.0, // 20% tolerance
			wantError: false,
		},
		{
			name: "TTFB regression",
			result: &BenchmarkResult{
				Version:  1,
				Scenario: "S0",
				Seed:     456,
				TTFB: PercentileMetrics{
					P95: 100.0, // +108% from baseline
				},
				Goodput:    150.0,
				Reorder:    0.02,
				Retransmit: 0.01,
			},
			tolerance: 20.0,
			wantError: true,
		},
		{
			name: "goodput regression",
			result: &BenchmarkResult{
				Version:  1,
				Scenario: "S0",
				Seed:     456,
				TTFB: PercentileMetrics{
					P95: 48.0,
				},
				Goodput:    50.0, // -67% from baseline
				Reorder:    0.02,
				Retransmit: 0.01,
			},
			tolerance: 20.0,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CompareWithBaseline(tt.result, baseline, tt.tolerance)
			if (err != nil) != tt.wantError {
				t.Errorf("CompareWithBaseline() error = %v, wantError %v", err, tt.wantError)
			}
		})
	}
}

// TestScenarios_S0 tests that S0 scenario can be retrieved and has correct properties.
func TestScenarios_S0(t *testing.T) {
	config, err := GetScenario("S0", 123, 16, 30)
	if err != nil {
		t.Fatalf("GetScenario(S0) failed: %v", err)
	}

	if config.Name != "S0" {
		t.Errorf("Expected scenario name S0, got %s", config.Name)
	}

	if config.Seed != 123 {
		t.Errorf("Expected seed 123, got %d", config.Seed)
	}

	// Create topology to verify it's valid
	topo, err := config.TopologyFunc(config.Seed)
	if err != nil {
		t.Fatalf("TopologyFunc failed: %v", err)
	}
	defer topo.NetSim().Stop()
}

// TestScenarios_S1 tests that S1 scenario can be retrieved.
func TestScenarios_S1(t *testing.T) {
	config, err := GetScenario("S1", 456, 16, 30)
	if err != nil {
		t.Fatalf("GetScenario(S1) failed: %v", err)
	}

	if config.Name != "S1" {
		t.Errorf("Expected scenario name S1, got %s", config.Name)
	}

	// Create topology to verify it's valid
	topo, err := config.TopologyFunc(config.Seed)
	if err != nil {
		t.Fatalf("TopologyFunc failed: %v", err)
	}
	defer topo.NetSim().Stop()
}

// TestScenarios_Invalid tests that invalid scenario name returns error.
func TestScenarios_Invalid(t *testing.T) {
	_, err := GetScenario("INVALID", 123, 16, 30)
	if err == nil {
		t.Error("Expected error for invalid scenario")
	}
}

// TestRunner_S0_Smoke is a smoke test for S0 scenario with small payload.
func TestRunner_S0_Smoke(t *testing.T) {
	config, err := GetScenario("S0", 123, 1, 5) // 1 MB, 5 seconds
	if err != nil {
		t.Fatalf("GetScenario failed: %v", err)
	}

	runner := NewRunner(config, false)
	result, err := runner.Run()
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	// Validate result
	if err := result.Validate(); err != nil {
		t.Errorf("Result validation failed: %v", err)
	}

	// Check expected properties for S0
	if result.Scenario != "S0" {
		t.Errorf("Expected scenario S0, got %s", result.Scenario)
	}

	if result.TTFB.P95 <= 0 {
		t.Error("Expected positive TTFB P95")
	}

	if result.Goodput <= 0 {
		t.Error("Expected positive goodput")
	}

	// S0 should have low reorder and retransmit ratios
	if result.Reorder > 0.05 {
		t.Errorf("Reorder ratio too high for S0: %.4f", result.Reorder)
	}

	if result.Retransmit > 0.05 {
		t.Errorf("Retransmit ratio too high for S0: %.4f", result.Retransmit)
	}

	t.Logf("S0 smoke test results: TTFB P95=%.2fms, Goodput=%.2f Mbps",
		result.TTFB.P95, result.Goodput)
}

// TestScenarios_S2 tests that S2 scenario can be retrieved.
func TestScenarios_S2(t *testing.T) {
	config, err := GetScenario("S2", 456, 16, 30)
	if err != nil {
		t.Fatalf("GetScenario(S2) failed: %v", err)
	}

	if config.Name != "S2" {
		t.Errorf("Expected scenario name S2, got %s", config.Name)
	}

	// Create topology to verify it's valid
	topo, err := config.TopologyFunc(config.Seed)
	if err != nil {
		t.Fatalf("TopologyFunc failed: %v", err)
	}
	defer topo.NetSim().Stop()
}

// TestScenarios_S3 tests that S3 scenario can be retrieved.
func TestScenarios_S3(t *testing.T) {
	config, err := GetScenario("S3", 789, 32, 30)
	if err != nil {
		t.Fatalf("GetScenario(S3) failed: %v", err)
	}

	if config.Name != "S3" {
		t.Errorf("Expected scenario name S3, got %s", config.Name)
	}

	// Create topology to verify it's valid
	topo, err := config.TopologyFunc(config.Seed)
	if err != nil {
		t.Fatalf("TopologyFunc failed: %v", err)
	}
	defer topo.NetSim().Stop()
}

// TestRunner_S2_Smoke is a smoke test for S2 scenario (random loss).
func TestRunner_S2_Smoke(t *testing.T) {
	config, err := GetScenario("S2", 123, 1, 5) // 1 MB, 5 seconds
	if err != nil {
		t.Fatalf("GetScenario failed: %v", err)
	}

	runner := NewRunner(config, false)
	result, err := runner.Run()
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	// Validate result
	if err := result.Validate(); err != nil {
		t.Errorf("Result validation failed: %v", err)
	}

	// Check expected properties for S2
	if result.Scenario != "S2" {
		t.Errorf("Expected scenario S2, got %s", result.Scenario)
	}

	if result.TTFB.P95 <= 0 {
		t.Error("Expected positive TTFB P95")
	}

	if result.Goodput <= 0 {
		t.Error("Expected positive goodput")
	}

	// S2 should not have retransmit storm
	if result.StormDetected {
		t.Error("S2 should not trigger storm detection")
	}

	t.Logf("S2 smoke test results: TTFB P95=%.2fms, Goodput=%.2f Mbps, Storm=%v",
		result.TTFB.P95, result.Goodput, result.StormDetected)
}

// TestRunner_S3_Smoke is a smoke test for S3 scenario (burst loss).
func TestRunner_S3_Smoke(t *testing.T) {
	config, err := GetScenario("S3", 123, 2, 5) // 2 MB, 5 seconds
	if err != nil {
		t.Fatalf("GetScenario failed: %v", err)
	}

	runner := NewRunner(config, false)
	result, err := runner.Run()
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	// Validate result
	if err := result.Validate(); err != nil {
		t.Errorf("Result validation failed: %v", err)
	}

	// Check expected properties for S3
	if result.Scenario != "S3" {
		t.Errorf("Expected scenario S3, got %s", result.Scenario)
	}

	if result.TTFB.P95 <= 0 {
		t.Error("Expected positive TTFB P95")
	}

	if result.Goodput <= 0 {
		t.Error("Expected positive goodput")
	}

	// S3 should not have retransmit storm
	if result.StormDetected {
		t.Error("S3 should not trigger storm detection")
	}

	t.Logf("S3 smoke test results: TTFB P95=%.2fms, Goodput=%.2f Mbps, Storm=%v",
		result.TTFB.P95, result.Goodput, result.StormDetected)
}

// TestJSONSchema_NewFields tests that new fields are properly serialized.
func TestJSONSchema_NewFields(t *testing.T) {
	result := &BenchmarkResult{
		Version:   1,
		Scenario:  "S2",
		Seed:      123,
		DurationS: 30.0,
		TTFB: PercentileMetrics{
			P50: 45.0,
			P95: 48.0,
			P99: 50.0,
		},
		Goodput: 150.0,
		Failover: PercentileMetrics{
			P50: 0,
			P95: 0,
			P99: 0,
		},
		Reorder:       0.02,
		Retransmit:    0.05,
		RTOFires:      10,
		DupAcks:       5,
		StormDetected: false,
		PathSwitches:  0,
		PerPathBytes: map[string]uint64{
			"relay1": 16777216,
		},
		Resources: ResourceMetrics{
			GoroutinesPeak:  10,
			HeapBytesPeak:   1024000,
			AllocBytesTotal: 2048000,
			AllocsTotal:     5000,
		},
	}

	// Write to temp file
	tmpFile := "/tmp/test_result_pr3.json"
	defer os.Remove(tmpFile)

	err := result.WriteJSON(tmpFile)
	if err != nil {
		t.Fatalf("WriteJSON failed: %v", err)
	}

	// Load back
	loaded, err := LoadJSON(tmpFile)
	if err != nil {
		t.Fatalf("LoadJSON failed: %v", err)
	}

	// Verify new fields
	if loaded.RTOFires != result.RTOFires {
		t.Errorf("RTOFires mismatch: got %d, want %d", loaded.RTOFires, result.RTOFires)
	}

	if loaded.DupAcks != result.DupAcks {
		t.Errorf("DupAcks mismatch: got %d, want %d", loaded.DupAcks, result.DupAcks)
	}

	if loaded.StormDetected != result.StormDetected {
		t.Errorf("StormDetected mismatch: got %v, want %v", loaded.StormDetected, result.StormDetected)
	}
}

// TestScenarios_S6Short tests that S6-short scenario can be retrieved.
func TestScenarios_S6Short(t *testing.T) {
	config, err := GetScenario("S6-short", 123, 16, 90)
	if err != nil {
		t.Fatalf("GetScenario(S6-short) failed: %v", err)
	}

	if config.Name != "S6-short" {
		t.Errorf("Expected scenario name S6-short, got %s", config.Name)
	}

	// Create topology to verify it's valid
	topo, err := config.TopologyFunc(config.Seed)
	if err != nil {
		t.Fatalf("TopologyFunc failed: %v", err)
	}
	defer topo.NetSim().Stop()
}

// TestRunner_S6Short_Smoke is a smoke test for S6-short scenario (soak test).
func TestRunner_S6Short_Smoke(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping S6-short smoke test in short mode")
	}

	config, err := GetScenario("S6-short", 123, 1, 5) // 1 MB, 5 seconds (short duration for test)
	if err != nil {
		t.Fatalf("GetScenario failed: %v", err)
	}

	runner := NewRunner(config, false)
	result, err := runner.Run()
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	// Validate result
	if err := result.Validate(); err != nil {
		t.Errorf("Result validation failed: %v", err)
	}

	// Check expected properties for S6-short
	if result.Scenario != "S6-short" {
		t.Errorf("Expected scenario S6-short, got %s", result.Scenario)
	}

	if result.TTFB.P95 <= 0 {
		t.Error("Expected positive TTFB P95")
	}

	if result.Goodput <= 0 {
		t.Error("Expected positive goodput")
	}

	// S6-short should have resource stability metrics
	if result.Resources.GoroutinesBaseline <= 0 {
		t.Error("Expected positive baseline goroutines")
	}

	if result.Resources.HeapBytesBaseline <= 0 {
		t.Error("Expected positive baseline heap")
	}

	t.Logf("S6-short smoke test results: TTFB P95=%.2fms, Goodput=%.2f Mbps, "+
		"HeapOk=%v, GoroutineOk=%v",
		result.TTFB.P95, result.Goodput,
		result.Resources.HeapPlateauOk, result.Resources.GoroutinePlateauOk)
}

// TestDetectPlateaus_Stable tests plateau detection with stable resources.
func TestDetectPlateaus_Stable(t *testing.T) {
	// Create synthetic samples with stable resources
	samples := make([]ResourceSample, 100)
	baselineGoroutines := 10
	baselineHeap := uint64(1024 * 1024) // 1 MB

	for i := 0; i < 100; i++ {
		samples[i] = ResourceSample{
			Goroutines: baselineGoroutines,
			HeapBytes:  baselineHeap + uint64(i*100), // Minor growth
		}
	}

	heapOk, goroutineOk := detectPlateaus(samples, baselineGoroutines)

	if !heapOk {
		t.Error("Expected heap plateau to be OK for stable resources")
	}

	if !goroutineOk {
		t.Error("Expected goroutine plateau to be OK for stable resources")
	}
}

// TestDetectPlateaus_HeapLeak tests plateau detection with heap leak.
func TestDetectPlateaus_HeapLeak(t *testing.T) {
	// Create synthetic samples with heap leak
	samples := make([]ResourceSample, 100)
	baselineGoroutines := 10
	baselineHeap := uint64(1024 * 1024) // 1 MB

	for i := 0; i < 100; i++ {
		// Monotonic heap growth (leak pattern)
		samples[i] = ResourceSample{
			Goroutines: baselineGoroutines,
			HeapBytes:  baselineHeap + uint64(i*50000), // 50 KB per sample
		}
	}

	heapOk, goroutineOk := detectPlateaus(samples, baselineGoroutines)

	if heapOk {
		t.Error("Expected heap plateau to fail for leak pattern")
	}

	if !goroutineOk {
		t.Error("Expected goroutine plateau to be OK for stable goroutines")
	}
}

// TestDetectPlateaus_GoroutineLeak tests plateau detection with goroutine leak.
func TestDetectPlateaus_GoroutineLeak(t *testing.T) {
	// Create synthetic samples with goroutine leak
	samples := make([]ResourceSample, 100)
	baselineGoroutines := 10
	baselineHeap := uint64(1024 * 1024) // 1 MB

	for i := 0; i < 100; i++ {
		samples[i] = ResourceSample{
			Goroutines: baselineGoroutines + i, // Goroutine count grows
			HeapBytes:  baselineHeap,
		}
	}

	heapOk, goroutineOk := detectPlateaus(samples, baselineGoroutines)

	if !heapOk {
		t.Error("Expected heap plateau to be OK for stable heap")
	}

	if goroutineOk {
		t.Error("Expected goroutine plateau to fail for leak pattern (final count >> baseline)")
	}
}

// TestDetectPlateaus_InsufficientSamples tests plateau detection with too few samples.
func TestDetectPlateaus_InsufficientSamples(t *testing.T) {
	// Only 5 samples (< 10 minimum)
	samples := make([]ResourceSample, 5)
	baselineGoroutines := 10

	for i := 0; i < 5; i++ {
		samples[i] = ResourceSample{
			Goroutines: baselineGoroutines,
			HeapBytes:  1024 * 1024,
		}
	}

	heapOk, goroutineOk := detectPlateaus(samples, baselineGoroutines)

	if heapOk || goroutineOk {
		t.Error("Expected both plateaus to fail with insufficient samples")
	}
}

// TestCompareResults_Pass tests comparison that passes all thresholds.
func TestCompareResults_Pass(t *testing.T) {
	baseline := &BenchmarkResult{
		Scenario: "S0",
		TTFB:     PercentileMetrics{P95: 50.0},
		Goodput:  150.0,
		Reorder:  0.02,
	}

	result := &BenchmarkResult{
		Scenario: "S0",
		TTFB:     PercentileMetrics{P95: 52.0}, // +4% (within ±15%)
		Goodput:  148.0,                         // -1.3% (within -20%)
		Reorder:  0.021,                         // +5% (within ±20%)
	}

	thresholds := DefaultThresholds()
	cr := CompareResults(result, baseline, thresholds)

	if !cr.Pass {
		t.Errorf("Expected comparison to pass, got failures: %v", cr.Failures)
	}
}

// TestCompareResults_TTFBRegression tests TTFB regression detection.
func TestCompareResults_TTFBRegression(t *testing.T) {
	baseline := &BenchmarkResult{
		Scenario: "S0",
		TTFB:     PercentileMetrics{P95: 50.0},
		Goodput:  150.0,
	}

	result := &BenchmarkResult{
		Scenario: "S0",
		TTFB:     PercentileMetrics{P95: 70.0}, // +40% (exceeds ±15%)
		Goodput:  150.0,
	}

	thresholds := DefaultThresholds()
	cr := CompareResults(result, baseline, thresholds)

	if cr.Pass {
		t.Error("Expected comparison to fail for TTFB regression")
	}

	if len(cr.Failures) == 0 {
		t.Error("Expected failure message for TTFB regression")
	}
}

// TestCompareResults_GoodputRegression tests goodput regression detection.
func TestCompareResults_GoodputRegression(t *testing.T) {
	baseline := &BenchmarkResult{
		Scenario: "S0",
		TTFB:     PercentileMetrics{P95: 50.0},
		Goodput:  150.0,
	}

	result := &BenchmarkResult{
		Scenario: "S0",
		TTFB:     PercentileMetrics{P95: 50.0},
		Goodput:  100.0, // -33% (exceeds -20%)
	}

	thresholds := DefaultThresholds()
	cr := CompareResults(result, baseline, thresholds)

	if cr.Pass {
		t.Error("Expected comparison to fail for goodput regression")
	}
}

// TestCompareResults_PlateauFailure tests plateau detection failure.
func TestCompareResults_PlateauFailure(t *testing.T) {
	baseline := &BenchmarkResult{
		Scenario: "S6-short",
		TTFB:     PercentileMetrics{P95: 150.0},
		Goodput:  950.0,
		Resources: ResourceMetrics{
			HeapPlateauOk:      true,
			GoroutinePlateauOk: true,
		},
	}

	result := &BenchmarkResult{
		Scenario: "S6-short",
		TTFB:     PercentileMetrics{P95: 150.0},
		Goodput:  950.0,
		Resources: ResourceMetrics{
			HeapPlateauOk:      false, // Heap leak detected
			GoroutinePlateauOk: true,
		},
	}

	thresholds := DefaultThresholds()
	cr := CompareResults(result, baseline, thresholds)

	if cr.Pass {
		t.Error("Expected comparison to fail for heap plateau failure")
	}

	// Check that failure message mentions heap
	hasHeapFailure := false
	for _, failure := range cr.Failures {
		if len(failure) > 0 && failure[0:4] == "Heap" {
			hasHeapFailure = true
			break
		}
	}
	if !hasHeapFailure {
		t.Error("Expected failure message for heap plateau")
	}
}

// TestFormatComparisonResult tests formatting of comparison results.
func TestFormatComparisonResult(t *testing.T) {
	cr := ComparisonResult{
		Scenario:        "S0",
		Pass:            false,
		TTFBDeltaPct:    25.0,
		GoodputDeltaPct: -30.0,
		Failures: []string{
			"TTFB P95 regression",
			"Goodput regression",
		},
	}

	formatted := FormatComparisonResult(cr)
	if len(formatted) == 0 {
		t.Error("Expected non-empty formatted result")
	}

	// Check that it includes scenario name
	if len(formatted) < 2 || formatted[0:2] != "[S" {
		t.Error("Expected formatted result to start with scenario")
	}
}
