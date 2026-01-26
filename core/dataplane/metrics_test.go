package dataplane

import (
	"testing"
	"time"
)

func TestFlowMetrics_TTFBComputation(t *testing.T) {
	metrics := NewFlowMetrics()

	// Simulate flow initiation
	start := metrics.FlowInitiatedAt

	// Simulate 50ms delay before first byte
	time.Sleep(50 * time.Millisecond)
	metrics.RecordFirstByteReceived()

	ttfb := metrics.ComputeTTFB()

	if ttfb < 45*time.Millisecond || ttfb > 60*time.Millisecond {
		t.Errorf("expected TTFB ~50ms, got %v", ttfb)
	}

	// Verify timestamp recorded
	if metrics.FirstByteReceivedAt.IsZero() {
		t.Error("FirstByteReceivedAt should not be zero")
	}

	if !metrics.FirstByteReceivedAt.After(start) {
		t.Error("FirstByteReceivedAt should be after FlowInitiatedAt")
	}
}

func TestFlowMetrics_ReorderRatio(t *testing.T) {
	metrics := NewFlowMetrics()

	// Deliver 10 chunks, 2 out of order
	for i := 0; i < 8; i++ {
		metrics.RecordChunkDelivered(1024, false) // In order
	}
	for i := 0; i < 2; i++ {
		metrics.RecordChunkDelivered(1024, true) // Out of order
	}

	reorderRatio := metrics.ComputeReorderRatio()
	expected := 2.0 / 10.0 // 20%

	if reorderRatio != expected {
		t.Errorf("expected reorder ratio %.2f, got %.2f", expected, reorderRatio)
	}

	if metrics.ChunksDelivered != 10 {
		t.Errorf("expected 10 chunks delivered, got %d", metrics.ChunksDelivered)
	}

	if metrics.ChunksOutOfOrder != 2 {
		t.Errorf("expected 2 chunks out of order, got %d", metrics.ChunksOutOfOrder)
	}
}

func TestFlowMetrics_RetransmitRatio(t *testing.T) {
	metrics := NewFlowMetrics()

	// Send 100 chunks, retransmit 5
	for i := 0; i < 100; i++ {
		metrics.RecordChunkSent(1024)
	}
	for i := 0; i < 5; i++ {
		metrics.RecordChunkRetransmitted()
	}

	retransmitRatio := metrics.ComputeRetransmitRatio()
	expected := 5.0 / 100.0 // 5%

	if retransmitRatio != expected {
		t.Errorf("expected retransmit ratio %.2f, got %.2f", expected, retransmitRatio)
	}

	if metrics.ChunksSent != 100 {
		t.Errorf("expected 100 chunks sent, got %d", metrics.ChunksSent)
	}

	if metrics.ChunksRetransmitted != 5 {
		t.Errorf("expected 5 chunks retransmitted, got %d", metrics.ChunksRetransmitted)
	}
}

func TestFlowMetrics_FailoverDisruption(t *testing.T) {
	metrics := NewFlowMetrics()

	// Simulate normal delivery
	metrics.RecordChunkDelivered(1024, false)

	// Failover starts (failure detected)
	metrics.RecordFailoverStart()
	failoverStart := metrics.FailoverStartAt

	// Wait 500ms (simulating disruption period)
	time.Sleep(500 * time.Millisecond)

	// Delivery resumes (failover recovered)
	metrics.RecordFailoverRecovered()

	disruption := metrics.ComputeFailoverDisruption()

	// Disruption should be the time between failover start and recovery
	// Expected: ~500ms
	if disruption < 450*time.Millisecond || disruption > 550*time.Millisecond {
		t.Errorf("expected disruption ~500ms, got %v", disruption)
	}

	if metrics.FailoverStartAt.IsZero() {
		t.Error("FailoverStartAt should not be zero")
	}

	if metrics.FailoverRecoveredAt.IsZero() {
		t.Error("FailoverRecoveredAt should not be zero")
	}

	if !metrics.FailoverRecoveredAt.After(failoverStart) {
		t.Error("FailoverRecoveredAt should be after FailoverStartAt")
	}
}

func TestFlowMetrics_Goodput(t *testing.T) {
	metrics := NewFlowMetrics()

	// Establish flow
	metrics.RecordFlowEstablished()

	// Simulate 1 second of transfer
	start := time.Now()

	// Deliver 10 MB over 1 second (chunks of 1024 bytes)
	bytesDelivered := 0
	for bytesDelivered < 10*1024*1024 {
		metrics.RecordChunkDelivered(1024, false)
		bytesDelivered += 1024
	}

	// Wait for 1 second to elapse
	elapsed := time.Since(start)
	if elapsed < 1*time.Second {
		time.Sleep(1*time.Second - elapsed)
	}

	// Close flow
	metrics.RecordFlowClosed()

	goodput := metrics.ComputeGoodput()

	// Expected: ~10 MB/s
	expectedMin := 9.0 * 1024 * 1024   // 9 MB/s
	expectedMax := 11.0 * 1024 * 1024  // 11 MB/s

	if goodput < expectedMin || goodput > expectedMax {
		t.Errorf("expected goodput ~10 MB/s, got %.2f bytes/s (%.2f MB/s)",
			goodput, goodput/(1024*1024))
	}

	if metrics.PayloadBytesReceived != uint64(bytesDelivered) {
		t.Errorf("expected %d bytes received, got %d", bytesDelivered, metrics.PayloadBytesReceived)
	}
}

func TestFlowMetrics_PeakTracking(t *testing.T) {
	metrics := NewFlowMetrics()

	// Record varying inflight sizes
	metrics.RecordInflightSize(10)
	metrics.RecordInflightSize(50)
	metrics.RecordInflightSize(30)
	metrics.RecordInflightSize(100)
	metrics.RecordInflightSize(20)

	if metrics.PeakInflightChunks != 100 {
		t.Errorf("expected peak inflight 100, got %d", metrics.PeakInflightChunks)
	}

	// Record varying reassembly buffer sizes
	metrics.RecordReassemblyBufferSize(5)
	metrics.RecordReassemblyBufferSize(25)
	metrics.RecordReassemblyBufferSize(15)
	metrics.RecordReassemblyBufferSize(75)

	if metrics.PeakReassemblyBuffer != 75 {
		t.Errorf("expected peak reassembly 75, got %d", metrics.PeakReassemblyBuffer)
	}
}

func TestFlowMetrics_Corruption(t *testing.T) {
	metrics := NewFlowMetrics()

	// Initially no corruption
	if metrics.CorruptionDetected {
		t.Error("corruption should not be detected initially")
	}

	// Record corruption
	metrics.RecordCorruption()

	if !metrics.CorruptionDetected {
		t.Error("corruption should be detected after recording")
	}

	snapshot := metrics.GetSnapshot()
	if !snapshot.CorruptionDetected {
		t.Error("snapshot should show corruption")
	}
}

func TestFlowMetrics_Snapshot(t *testing.T) {
	metrics := NewFlowMetrics()

	// Populate metrics
	metrics.RecordFlowEstablished()
	time.Sleep(10 * time.Millisecond)
	metrics.RecordFirstByteReceived()

	metrics.RecordChunkSent(1024)
	metrics.RecordChunkSent(1024)
	metrics.RecordChunkRetransmitted()

	metrics.RecordChunkDelivered(1024, false)
	metrics.RecordChunkDelivered(1024, true)

	metrics.RecordRTOFire()
	metrics.RecordPathSwitch()

	metrics.RecordFlowClosed()

	// Get snapshot
	snapshot := metrics.GetSnapshot()

	// Verify snapshot has expected values
	if snapshot.ChunksSent != 2 {
		t.Errorf("snapshot: expected 2 chunks sent, got %d", snapshot.ChunksSent)
	}

	if snapshot.ChunksDelivered != 2 {
		t.Errorf("snapshot: expected 2 chunks delivered, got %d", snapshot.ChunksDelivered)
	}

	if snapshot.RTOFires != 1 {
		t.Errorf("snapshot: expected 1 RTO fire, got %d", snapshot.RTOFires)
	}

	if snapshot.PathSwitches != 1 {
		t.Errorf("snapshot: expected 1 path switch, got %d", snapshot.PathSwitches)
	}

	if snapshot.TTFB <= 0 {
		t.Error("snapshot: TTFB should be positive")
	}

	if snapshot.ReorderRatio != 0.5 {
		t.Errorf("snapshot: expected reorder ratio 0.5, got %.2f", snapshot.ReorderRatio)
	}

	if snapshot.RetransmitRatio != 0.5 {
		t.Errorf("snapshot: expected retransmit ratio 0.5, got %.2f", snapshot.RetransmitRatio)
	}
}

func TestFlowMetrics_Concurrency(t *testing.T) {
	metrics := NewFlowMetrics()

	// Simulate concurrent metric recording (common in real usage)
	done := make(chan struct{})

	// Goroutine 1: Send chunks
	go func() {
		for i := 0; i < 100; i++ {
			metrics.RecordChunkSent(1024)
		}
		done <- struct{}{}
	}()

	// Goroutine 2: Deliver chunks
	go func() {
		for i := 0; i < 100; i++ {
			metrics.RecordChunkDelivered(1024, i%10 == 0) // 10% reorder
		}
		done <- struct{}{}
	}()

	// Goroutine 3: Record events
	go func() {
		for i := 0; i < 50; i++ {
			metrics.RecordRTOFire()
			metrics.RecordPathSwitch()
		}
		done <- struct{}{}
	}()

	// Wait for all goroutines
	<-done
	<-done
	<-done

	// Verify no race conditions (test runs with -race flag)
	snapshot := metrics.GetSnapshot()

	if snapshot.ChunksSent != 100 {
		t.Errorf("concurrent: expected 100 chunks sent, got %d", snapshot.ChunksSent)
	}

	if snapshot.ChunksDelivered != 100 {
		t.Errorf("concurrent: expected 100 chunks delivered, got %d", snapshot.ChunksDelivered)
	}

	if snapshot.RTOFires != 50 {
		t.Errorf("concurrent: expected 50 RTO fires, got %d", snapshot.RTOFires)
	}
}

func TestAggregateMetrics_Multiple_Flows(t *testing.T) {
	agg := NewAggregateMetrics()

	// Create 3 flows with different characteristics
	for i := 0; i < 3; i++ {
		metrics := NewFlowMetrics()
		metrics.RecordFlowEstablished()

		// Vary the characteristics
		for j := 0; j < 10*(i+1); j++ {
			metrics.RecordChunkSent(1024)
			metrics.RecordChunkDelivered(1024, j%5 == 0) // 20% reorder
		}

		if i == 0 {
			// First flow has retransmits
			metrics.RecordChunkRetransmitted()
			metrics.RecordChunkRetransmitted()
		}

		if i == 1 {
			// Second flow has RTO fires
			metrics.RecordRTOFire()
		}

		time.Sleep(10 * time.Millisecond)
		metrics.RecordFirstByteReceived()
		metrics.RecordFlowClosed()

		agg.AddFlow(metrics)
	}

	// Verify aggregation
	if agg.FlowCount != 3 {
		t.Errorf("expected 3 flows, got %d", agg.FlowCount)
	}

	if len(agg.TTFBSamples) != 3 {
		t.Errorf("expected 3 TTFB samples, got %d", len(agg.TTFBSamples))
	}

	if len(agg.ReorderRatios) != 3 {
		t.Errorf("expected 3 reorder ratio samples, got %d", len(agg.ReorderRatios))
	}

	if agg.TotalRTOFires != 1 {
		t.Errorf("expected 1 total RTO fire, got %d", agg.TotalRTOFires)
	}

	// Check that all flows contributed to aggregation
	for i, ttfb := range agg.TTFBSamples {
		if ttfb <= 0 {
			t.Errorf("TTFB sample %d should be positive, got %v", i, ttfb)
		}
	}
}
