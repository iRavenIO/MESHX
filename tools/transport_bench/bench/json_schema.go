package bench

import (
	"encoding/json"
	"fmt"
	"os"
)

// BenchmarkResult represents the JSON output of a benchmark run.
type BenchmarkResult struct {
	Version       int                    `json:"version"`
	Scenario      string                 `json:"scenario"`
	Seed          uint64                 `json:"seed"`
	DurationS     float64                `json:"duration_s"`
	TTFB          PercentileMetrics      `json:"ttfb_ms"`
	Goodput       float64                `json:"goodput_mbps"`
	Failover      PercentileMetrics      `json:"failover_disruption_ms"`
	Reorder       float64                `json:"reorder_ratio"`
	Retransmit    float64                `json:"retransmit_ratio"`
	RTOFires      uint64                 `json:"rto_fires_total"`
	DupAcks       uint64                 `json:"dup_ack_total,omitempty"` // Optional
	StormDetected bool                   `json:"storm_detected"`
	PathSwitches  uint64                 `json:"path_switches"`
	PerPathBytes  map[string]uint64      `json:"per_path_bytes_sent"`
	HoLEvents     uint64                 `json:"hol_events_total,omitempty"`   // Optional: HoL blocking events
	HoLStall      PercentileMetrics      `json:"hol_stall_ms,omitempty"`       // Optional: HoL stall duration
	Resources     ResourceMetrics        `json:"resources"`
}

// PercentileMetrics holds P50, P95, P99 values.
type PercentileMetrics struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
}

// ResourceMetrics tracks resource usage during the benchmark.
type ResourceMetrics struct {
	GoroutinesPeak      int    `json:"goroutines_peak"`
	HeapBytesPeak       uint64 `json:"heap_bytes_peak"`
	AllocBytesTotal     uint64 `json:"alloc_bytes_total"`
	AllocsTotal         uint64 `json:"allocs_total"`
	GoroutinesBaseline  int    `json:"goroutines_baseline,omitempty"`  // For S6 soak test
	HeapBytesBaseline   uint64 `json:"heap_bytes_baseline,omitempty"`  // For S6 soak test
	HeapPlateauOk       bool   `json:"heap_plateau_ok,omitempty"`      // For S6 soak test
	GoroutinePlateauOk  bool   `json:"goroutine_plateau_ok,omitempty"` // For S6 soak test
}

// WriteJSON writes the benchmark result to a JSON file.
func (br *BenchmarkResult) WriteJSON(path string) error {
	data, err := json.MarshalIndent(br, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal JSON: %w", err)
	}

	err = os.WriteFile(path, data, 0644)
	if err != nil {
		return fmt.Errorf("write file: %w", err)
	}

	return nil
}

// LoadJSON loads a benchmark result from a JSON file.
func LoadJSON(path string) (*BenchmarkResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	var result BenchmarkResult
	err = json.Unmarshal(data, &result)
	if err != nil {
		return nil, fmt.Errorf("unmarshal JSON: %w", err)
	}

	return &result, nil
}

// Validate checks if the benchmark result is valid.
func (br *BenchmarkResult) Validate() error {
	if br.Version != 1 {
		return fmt.Errorf("unsupported version: %d", br.Version)
	}

	if br.Scenario == "" {
		return fmt.Errorf("scenario is empty")
	}

	if br.DurationS < 0 {
		return fmt.Errorf("duration_s is negative")
	}

	if err := br.TTFB.Validate(); err != nil {
		return fmt.Errorf("ttfb_ms: %w", err)
	}

	if br.Goodput < 0 {
		return fmt.Errorf("goodput_mbps is negative")
	}

	if err := br.Failover.Validate(); err != nil {
		return fmt.Errorf("failover_disruption_ms: %w", err)
	}

	if br.Reorder < 0 || br.Reorder > 1 {
		return fmt.Errorf("reorder_ratio out of range [0,1]: %f", br.Reorder)
	}

	if br.Retransmit < 0 || br.Retransmit > 1 {
		return fmt.Errorf("retransmit_ratio out of range [0,1]: %f", br.Retransmit)
	}

	return nil
}

// Validate checks if percentile metrics are valid.
func (pm *PercentileMetrics) Validate() error {
	if pm.P50 < 0 {
		return fmt.Errorf("p50 is negative")
	}
	if pm.P95 < 0 {
		return fmt.Errorf("p95 is negative")
	}
	if pm.P99 < 0 {
		return fmt.Errorf("p99 is negative")
	}

	// P50 <= P95 <= P99 (weak check, allow small violations due to sampling)
	if pm.P50 > pm.P95+0.1 || pm.P95 > pm.P99+0.1 {
		return fmt.Errorf("percentiles not monotonic: P50=%f P95=%f P99=%f", pm.P50, pm.P95, pm.P99)
	}

	return nil
}

// ComputePercentiles computes P50, P95, P99 from a sorted slice of values.
func ComputePercentiles(values []float64) PercentileMetrics {
	if len(values) == 0 {
		return PercentileMetrics{}
	}

	p50 := percentile(values, 0.50)
	p95 := percentile(values, 0.95)
	p99 := percentile(values, 0.99)

	return PercentileMetrics{
		P50: p50,
		P95: p95,
		P99: p99,
	}
}

// percentile computes the pth percentile (p in [0,1]) from a sorted slice.
func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}

	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}

	index := p * float64(len(sorted)-1)
	lower := int(index)
	upper := lower + 1

	if upper >= len(sorted) {
		return sorted[lower]
	}

	// Linear interpolation
	frac := index - float64(lower)
	return sorted[lower]*(1-frac) + sorted[upper]*frac
}
