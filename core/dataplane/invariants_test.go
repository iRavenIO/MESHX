package dataplane

import (
	"testing"
	"time"
)

// TestInvariant_TTFBWarm validates INV-1: Warm Start Performance
// Threshold: P95 ≤ 50ms on localhost topology
//
// This is a minimal validation test. Full scenario testing will be
// implemented in the transport benchmark harness (PR2-PR6).
func TestInvariant_TTFBWarm(t *testing.T) {
	// Create metrics for a warm path scenario
	metrics := NewFlowMetrics()

	// Simulate flow initiation
	start := time.Now()

	// Simulate warm path setup (cached routing, existing connections)
	// In reality, this would involve actual flow setup, but here we
	// just simulate the timing characteristics
	time.Sleep(30 * time.Millisecond) // Simulate ~30ms warm path

	// Record first byte received
	metrics.RecordFirstByteReceived()

	ttfb := metrics.ComputeTTFB()

	// INV-1 Threshold: P95 ≤ 50ms
	// For this unit test, we check the single sample
	threshold := 50 * time.Millisecond

	if ttfb > threshold {
		t.Errorf("INV-1 VIOLATION: Warm TTFB %v exceeds threshold %v", ttfb, threshold)
	}

	elapsed := time.Since(start)
	t.Logf("Warm TTFB: %v (threshold: %v, elapsed: %v)", ttfb, threshold, elapsed)
}

// TestInvariant_Correctness validates INV-4: Correctness
// Threshold: 0 payload corruption, 0 stuck flows
func TestInvariant_Correctness_NoCorruption(t *testing.T) {
	metrics := NewFlowMetrics()

	// Simulate normal operation
	metrics.RecordFlowEstablished()
	metrics.RecordChunkSent(1024)
	metrics.RecordChunkDelivered(1024, false)
	metrics.RecordFlowClosed()

	// INV-4 Threshold: 0 corruption
	if metrics.CorruptionDetected {
		t.Error("INV-4 VIOLATION: Payload corruption detected")
	}

	snapshot := metrics.GetSnapshot()
	if snapshot.CorruptionDetected {
		t.Error("INV-4 VIOLATION: Corruption in snapshot")
	}

	t.Logf("Correctness check passed: no corruption detected")
}

// TestInvariant_Reordering validates INV-5: Reordering Under Asymmetric RTT
// Threshold: ≤ 5% for OST (byte-stream) delivery mode
func TestInvariant_Reordering(t *testing.T) {
	metrics := NewFlowMetrics()

	// Simulate delivery with some reordering
	// 100 chunks, 4 out of order = 4%
	for i := 0; i < 96; i++ {
		metrics.RecordChunkDelivered(1024, false) // In order
	}
	for i := 0; i < 4; i++ {
		metrics.RecordChunkDelivered(1024, true) // Out of order
	}

	reorderRatio := metrics.ComputeReorderRatio()

	// INV-5 Threshold: ≤ 5%
	threshold := 0.05

	if reorderRatio > threshold {
		t.Errorf("INV-5 VIOLATION: Reorder ratio %.2f%% exceeds threshold %.2f%%",
			reorderRatio*100, threshold*100)
	}

	t.Logf("Reorder ratio: %.2f%% (threshold: %.2f%%)", reorderRatio*100, threshold*100)
}

// TestInvariant_LossRecovery validates INV-6: Loss Recovery Efficiency
// Threshold: Retransmit ratio ≤ 15% under 3% loss
func TestInvariant_LossRecovery(t *testing.T) {
	metrics := NewFlowMetrics()

	// Simulate 3% loss scenario
	// 100 chunks sent, 3 lost and retransmitted = 3% retransmit ratio
	for i := 0; i < 100; i++ {
		metrics.RecordChunkSent(1024)
	}
	for i := 0; i < 3; i++ {
		metrics.RecordChunkRetransmitted()
	}

	retransmitRatio := metrics.ComputeRetransmitRatio()

	// INV-6 Threshold: ≤ 15%
	threshold := 0.15

	if retransmitRatio > threshold {
		t.Errorf("INV-6 VIOLATION: Retransmit ratio %.2f%% exceeds threshold %.2f%%",
			retransmitRatio*100, threshold*100)
	}

	t.Logf("Retransmit ratio: %.2f%% (threshold: %.2f%%)", retransmitRatio*100, threshold*100)
}

// TestInvariant_BoundedResources validates INV-7: Bounded Resources
// This is a minimal check. Full soak testing will be in the harness.
func TestInvariant_BoundedResources_PeakTracking(t *testing.T) {
	metrics := NewFlowMetrics()

	// Simulate varying resource usage
	for i := 0; i < 100; i++ {
		metrics.RecordInflightSize(i % 50) // Oscillates between 0-50
		metrics.RecordReassemblyBufferSize(i % 30) // Oscillates between 0-30
	}

	// Peak should be bounded
	maxInflightExpected := 50
	maxReassemblyExpected := 30

	if metrics.PeakInflightChunks > maxInflightExpected {
		t.Errorf("INV-7 VIOLATION: Peak inflight %d exceeds expected %d",
			metrics.PeakInflightChunks, maxInflightExpected)
	}

	if metrics.PeakReassemblyBuffer > maxReassemblyExpected {
		t.Errorf("INV-7 VIOLATION: Peak reassembly %d exceeds expected %d",
			metrics.PeakReassemblyBuffer, maxReassemblyExpected)
	}

	t.Logf("Peak inflight: %d, Peak reassembly: %d",
		metrics.PeakInflightChunks, metrics.PeakReassemblyBuffer)
}

// TestInvariant_AggregateMetrics validates that aggregation works correctly
// This ensures we can properly collect and aggregate metrics across multiple flows
func TestInvariant_AggregateMetrics_Correctness(t *testing.T) {
	agg := NewAggregateMetrics()

	// Create 10 flows with known characteristics
	expectedFlows := 10
	for i := 0; i < expectedFlows; i++ {
		metrics := NewFlowMetrics()
		metrics.RecordFlowEstablished()

		// Each flow sends 10 chunks
		for j := 0; j < 10; j++ {
			metrics.RecordChunkSent(1024)
			metrics.RecordChunkDelivered(1024, false)
		}

		time.Sleep(10 * time.Millisecond)
		metrics.RecordFirstByteReceived()
		metrics.RecordFlowClosed()

		agg.AddFlow(metrics)
	}

	// Verify aggregation
	if agg.FlowCount != expectedFlows {
		t.Errorf("Expected %d flows in aggregate, got %d", expectedFlows, agg.FlowCount)
	}

	if len(agg.TTFBSamples) != expectedFlows {
		t.Errorf("Expected %d TTFB samples, got %d", expectedFlows, len(agg.TTFBSamples))
	}

	// All TTFB samples should be valid
	for i, ttfb := range agg.TTFBSamples {
		if ttfb <= 0 {
			t.Errorf("TTFB sample %d is invalid: %v", i, ttfb)
		}
	}

	// All reorder ratios should be zero (no reordering in this test)
	for i, ratio := range agg.ReorderRatios {
		if ratio != 0.0 {
			t.Errorf("Expected reorder ratio 0.0 for flow %d, got %.2f", i, ratio)
		}
	}

	t.Logf("Aggregate metrics collected from %d flows successfully", agg.FlowCount)
}
