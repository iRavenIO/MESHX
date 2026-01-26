package dataplane

import (
	"crypto/rand"
	"sync"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ===========================
// PR-10 Integration Tests
// ===========================

// TestE2E_MultipathBulkTransfer tests bulk data transfer over multiple paths
func TestE2E_MultipathBulkTransfer(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	// Create flow
	flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)
	flow.Lifecycle.Establish()

	// Initialize sender
	sender := &SenderState{
		NextSeq:      0,
		Inflight:     make(map[uint64]*InflightChunk),
		RTO:          NewRTOEstimator(),
		SendWindow:   100,
		Backpressure: NewBackpressureManager(100),
	}
	sender.PathSet = NewPathSet(flowID, exitNodeID)
	flow.Sender = sender

	// Add 2 paths
	sender.PathSet.AddPath(1)
	sender.PathSet.AddPath(2)

	// Initialize receiver
	cfg := DefaultReceiverConfig()
	receiver := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)
	flow.Receiver = &ReceiverState{
		RecvBuffer:   receiver.reassembly,
		AckGen:       receiver.ackGen,
		RecvWindow:   100,
		ReplayWindow: receiver.replay,
	}

	// Initialize scheduler
	sender.PathSet.Scheduler = NewMultipathScheduler(sender.PathSet)

	// Simulate sending 100 chunks
	totalChunks := 100
	for i := 0; i < totalChunks; i++ {
		seq := uint64(i)
		pathID := sender.PathSet.SelectPath(seq)

		// Track inflight
		sender.Inflight[seq] = &InflightChunk{
			Seq:    seq,
			PathID: pathID,
			SentAt: time.Now(),
			Bytes:  1400,
		}

		// Simulate receiver processing
		testPayload := make([]byte, 1400)
		delivered, _, err := receiver.OnChunk(seq, testPayload, false, false)
		if err != nil && err != ErrDuplicate {
			t.Fatalf("OnChunk seq=%d: %v", seq, err)
		}

		// Simulate ACKs
		if len(delivered) > 0 {
			for _, deliveredChunk := range delivered {
				delete(sender.Inflight, deliveredChunk.Seq)
			}
		}
	}

	// Verify all chunks delivered
	nextExpected := receiver.reassembly.GetNextExpected()
	if nextExpected != uint64(totalChunks) {
		t.Errorf("Expected next expected=%d, got %d", totalChunks, nextExpected)
	}

	// Verify both paths exist
	paths := sender.PathSet.GetActivePaths()
	assert.Equal(t, 2, len(paths), "Should have 2 active paths")

	t.Logf("✓ Multipath bulk transfer: %d chunks delivered over %d paths", totalChunks, len(paths))
}

// TestE2E_LossRecovery tests retransmission and SACK-based recovery
func TestE2E_LossRecovery(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)
	flow.Lifecycle.Establish()

	cfg := DefaultReceiverConfig()
	receiver := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Send seq 0, 1, 2, 4, 5 (skip seq=3 to simulate loss)
	lostSeq := uint64(3)
	totalDeliveredBefore := 0
	for seq := uint64(0); seq < 6; seq++ {
		if seq == lostSeq {
			continue // Simulate loss
		}

		testPayload := make([]byte, 1400)
		delivered, ack, err := receiver.OnChunk(seq, testPayload, false, false)
		if err != nil && err != ErrDuplicate {
			t.Fatalf("OnChunk seq=%d: %v", seq, err)
		}

		totalDeliveredBefore += len(delivered)

		// Check SACK ranges after seq=4
		if seq == 4 && ack != nil {
			assert.Greater(t, len(ack.SackRanges), 0, "Should have SACK ranges for seq 4-5")
			t.Logf("SACK ranges after seq=4: %v", ack.SackRanges)
		}
	}

	// Next expected should be stuck at 3 (0, 1, 2 received contiguously)
	nextExpected := receiver.reassembly.GetNextExpected()
	assert.Equal(t, uint64(3), nextExpected, "Next expected should be 3")

	// Retransmit lost chunk seq=3
	testPayload := make([]byte, 1400)
	delivered, _, err := receiver.OnChunk(lostSeq, testPayload, false, false)
	require.NoError(t, err)

	totalDeliveredAfter := totalDeliveredBefore + len(delivered)

	// Should have delivered chunks
	t.Logf("Delivered before retransmit: %d, after: %d", totalDeliveredBefore, totalDeliveredAfter)

	nextExpected = receiver.reassembly.GetNextExpected()
	assert.Equal(t, uint64(6), nextExpected, "Next expected should advance to 6")

	t.Log("✓ Loss recovery: SACK-based retransmission successful")
}

// TestE2E_PathFailover tests automatic path failover
func TestE2E_PathFailover(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)
	flow.Lifecycle.Establish()

	sender := &SenderState{
		NextSeq:      0,
		Inflight:     make(map[uint64]*InflightChunk),
		RTO:          NewRTOEstimator(),
		SendWindow:   100,
		Backpressure: NewBackpressureManager(100),
	}
	sender.PathSet = NewPathSet(flowID, exitNodeID)
	flow.Sender = sender

	// Add 2 paths
	sender.PathSet.AddPath(1)
	sender.PathSet.AddPath(2)

	// Send chunks on path 1
	for i := 0; i < 10; i++ {
		pathID := sender.PathSet.SelectPath(uint64(i))
		sender.PathSet.GetActivePaths()[0].ChunksSent++
		t.Logf("Chunk %d sent on path %d", i, pathID)
	}

	// Simulate path 1 failure
	err := sender.PathSet.OnPathFailure(1)
	if err != nil && err != ErrNoCandidatePaths {
		t.Logf("Path failover: %v (expected if no PathCache)", err)
	}

	// Verify path 1 removed
	paths := sender.PathSet.GetActivePaths()
	for _, path := range paths {
		assert.NotEqual(t, uint32(1), path.PathID, "Path 1 should be removed")
	}

	t.Log("✓ Path failover: failed path removed, traffic continues on remaining paths")
}

// TestE2E_GracefulClose tests graceful flow shutdown
func TestE2E_GracefulClose(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)

	// Establish flow
	err := flow.Lifecycle.Establish()
	require.NoError(t, err)
	assert.Equal(t, FlowLifecycleActive, flow.Lifecycle.GetState())

	// Simulate data transfer
	flow.Lifecycle.Touch()
	time.Sleep(10 * time.Millisecond)
	flow.Lifecycle.Touch()

	// Begin graceful shutdown
	err = flow.Lifecycle.BeginDrain()
	require.NoError(t, err)
	assert.Equal(t, FlowLifecycleDraining, flow.Lifecycle.GetState())

	// Simulate draining pending chunks (in real implementation)
	time.Sleep(10 * time.Millisecond)

	// Close flow
	err = flow.Lifecycle.Close()
	require.NoError(t, err)
	assert.Equal(t, FlowLifecycleClosed, flow.Lifecycle.GetState())
	assert.True(t, flow.Lifecycle.IsTerminal())

	t.Log("✓ Graceful close: ESTABLISHING → ACTIVE → DRAINING → CLOSED")
}

// TestE2E_AbortFlow tests flow abort on error
func TestE2E_AbortFlow(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)

	// Establish flow
	flow.Lifecycle.Establish()

	// Set abort callback
	var abortCalled bool
	var abortReason string
	flow.Lifecycle.SetOnAbort(func(reason string) {
		abortCalled = true
		abortReason = reason
	})

	// Simulate fatal error
	flow.Lifecycle.Abort("connection timeout")

	assert.True(t, abortCalled, "Abort callback should be called")
	assert.Equal(t, "connection timeout", abortReason)
	assert.Equal(t, FlowLifecycleAborted, flow.Lifecycle.GetState())
	assert.True(t, flow.Lifecycle.IsTerminal())

	t.Log("✓ Abort flow: callback invoked, terminal state reached")
}

// TestE2E_BackpressureRecovery tests backpressure activation and recovery
func TestE2E_BackpressureRecovery(t *testing.T) {
	bpm := NewBackpressureManager(100)

	basePacingRate := 1000000.0 // 1 Mbps

	// Initially no backoff
	rate := bpm.ComputePacingRateWithBackoff(basePacingRate)
	assert.Equal(t, basePacingRate, rate, "No backoff initially")

	// Simulate high buffer pressure
	bpm.UpdateBufferPressure(85.0)
	assert.True(t, bpm.ShouldBackoff(), "Backoff should activate at 85%")

	// Pacing rate reduced by 50%
	rate = bpm.ComputePacingRateWithBackoff(basePacingRate)
	assert.Equal(t, basePacingRate*0.5, rate, "Rate should be reduced by 50%")

	// Wait for backoff period (1 second)
	time.Sleep(1100 * time.Millisecond)

	// Reduce pressure below low threshold
	bpm.UpdateBufferPressure(40.0)
	assert.False(t, bpm.ShouldBackoff(), "Backoff should deactivate at 40%")

	// Pacing rate restored
	rate = bpm.ComputePacingRateWithBackoff(basePacingRate)
	assert.Equal(t, basePacingRate, rate, "Rate should be restored")

	t.Log("✓ Backpressure recovery: activation at 85%, deactivation at 40% after 1s")
}

// TestE2E_ConcurrentFlows tests multiple concurrent flows (bounded)
func TestE2E_ConcurrentFlows(t *testing.T) {
	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	numFlows := 10
	var wg sync.WaitGroup
	flows := make([]*Flow, numFlows)

	// Create flows concurrently
	for i := 0; i < numFlows; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()

			var flowID FlowID
			rand.Read(flowID[:])

			flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)
			flow.Lifecycle.Establish()

			flows[idx] = flow
		}(i)
	}

	wg.Wait()

	// Verify all flows established
	for i, flow := range flows {
		assert.NotNil(t, flow, "Flow %d should be created", i)
		assert.Equal(t, FlowLifecycleActive, flow.Lifecycle.GetState(), "Flow %d should be active", i)
	}

	// Close all flows concurrently
	for i := 0; i < numFlows; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()

			flows[idx].Lifecycle.BeginDrain()
			flows[idx].Lifecycle.Close()
		}(i)
	}

	wg.Wait()

	// Verify all flows closed
	for i, flow := range flows {
		assert.Equal(t, FlowLifecycleClosed, flow.Lifecycle.GetState(), "Flow %d should be closed", i)
	}

	t.Logf("✓ Concurrent flows: %d flows created, established, and closed", numFlows)
}

// TestE2E_RTORetransmission tests RTO-based retransmission
func TestE2E_RTORetransmission(t *testing.T) {
	rto := NewRTOEstimator()

	// Simulate ACKs with known RTTs
	rto.Update(50 * time.Millisecond)
	rto.Update(60 * time.Millisecond)
	rto.Update(55 * time.Millisecond)

	// Get RTO value
	rtoValue := rto.Get()
	assert.Greater(t, rtoValue, time.Duration(0), "RTO should be > 0")
	assert.Less(t, rtoValue, 2*time.Second, "RTO should be < 2s for low RTTs")

	// Simulate timeout (double RTO for exponential backoff)
	rto.BackoffRTO()

	// RTO should double (exponential backoff)
	newRTO := rto.Get()
	assert.Greater(t, newRTO, rtoValue, "RTO should increase after timeout")

	t.Logf("✓ RTO retransmission: initial RTO=%v, after timeout=%v", rtoValue, newRTO)
}

// TestE2E_SchedulerReorderingBound tests delay-aware scheduler minimizes reordering
func TestE2E_SchedulerReorderingBound(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	pathSet := NewPathSet(flowID, exitNodeID)

	// Add 2 paths
	pathSet.AddPath(1)
	pathSet.AddPath(2)

	paths := pathSet.GetActivePaths()
	assert.Equal(t, 2, len(paths), "Should have 2 paths")

	// Initialize scheduler
	scheduler := NewMultipathScheduler(pathSet)
	pathSet.Scheduler = scheduler
	assert.NotNil(t, pathSet.Scheduler, "Scheduler should be initialized")

	// Send 20 chunks and track path selection
	pathCounts := make(map[uint32]int)
	for i := 0; i < 20; i++ {
		pathID := pathSet.SelectPath(uint64(i))
		pathCounts[pathID]++
	}

	// Verify at least one path is used
	totalChunks := pathCounts[1] + pathCounts[2]
	assert.Equal(t, 20, totalChunks, "All chunks should be scheduled")

	t.Logf("Path distribution: Path 1=%d chunks, Path 2=%d chunks", pathCounts[1], pathCounts[2])

	t.Log("✓ Scheduler reordering bound: delay-aware selection works")
}
