package dataplane

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlowReceiver_InOrderDelivery(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckRatio = 2

	flowID := FlowID{0x01, 0x02}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunks 0, 1, 2, 3 in order
	for seq := uint64(0); seq < 4; seq++ {
		payload := []byte{byte(seq)}
		delivered, ack, err := fr.OnChunk(seq, payload, false, false)

		require.NoError(t, err)
		assert.Len(t, delivered, 1)
		assert.Equal(t, seq, delivered[0].Seq)
		assert.Equal(t, payload, delivered[0].Payload)

		// Every 2nd chunk should generate ACK
		if (seq+1)%2 == 0 {
			require.NotNil(t, ack)
			assert.Equal(t, seq, ack.CumulativeAck)
		}
	}

	assert.Equal(t, uint64(4), fr.GetNextExpected())
	assert.Equal(t, 0, fr.GetBufferedCount())
}

func TestFlowReceiver_OutOfOrderWithGaps(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.AckImmediateOnGap = true
	cfg.DelayedAckRatio = 1 // ACK every chunk

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0
	delivered, ack, err := fr.OnChunk(0, []byte{0}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 1)
	require.NotNil(t, ack)

	// Deliver chunk 2 (gap at 1)
	delivered, ack, err = fr.OnChunk(2, []byte{2}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 0) // Can't deliver yet
	require.NotNil(t, ack)       // Immediate ACK due to gap
	assert.Equal(t, uint64(0), ack.CumulativeAck)
	assert.Len(t, ack.SackRanges, 1)
	assert.Equal(t, uint64(2), ack.SackRanges[0].Start)
	assert.Equal(t, uint64(2), ack.SackRanges[0].End)

	// Deliver chunk 3
	delivered, ack, err = fr.OnChunk(3, []byte{3}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 0) // Still can't deliver
	require.NotNil(t, ack)
	assert.Len(t, ack.SackRanges, 1)
	assert.Equal(t, uint64(2), ack.SackRanges[0].Start)
	assert.Equal(t, uint64(3), ack.SackRanges[0].End)

	// Fill gap with chunk 1
	delivered, ack, err = fr.OnChunk(1, []byte{1}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 3) // Delivers 1, 2, 3
	assert.Equal(t, uint64(1), delivered[0].Seq)
	assert.Equal(t, uint64(2), delivered[1].Seq)
	assert.Equal(t, uint64(3), delivered[2].Seq)

	assert.Equal(t, uint64(4), fr.GetNextExpected())
	assert.Equal(t, 0, fr.GetBufferedCount())
}

func TestFlowReceiver_DuplicateDetection(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 5
	delivered, _, err := fr.OnChunk(5, []byte{5}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 0)

	// Try chunk 5 again (duplicate via replay window)
	delivered, ack, err := fr.OnChunk(5, []byte{5}, false, false)
	assert.ErrorIs(t, err, ErrDuplicate)
	assert.Nil(t, delivered)
	assert.Nil(t, ack)
}

func TestFlowReceiver_OldChunkSilentDrop(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunks 0, 1, 2
	for seq := uint64(0); seq < 3; seq++ {
		fr.OnChunk(seq, []byte{byte(seq)}, false, false)
	}

	assert.Equal(t, uint64(3), fr.GetNextExpected())

	// Try to deliver seq 1 (old, already delivered)
	delivered, ack, err := fr.OnChunk(1, []byte{1}, false, false)
	require.NoError(t, err) // No error (silently dropped by replay window)
	assert.Nil(t, delivered)
	assert.Nil(t, ack)
}

func TestFlowReceiver_ECNMarking(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0 without ECN
	fr.OnChunk(0, []byte{0}, false, false)
	assert.Equal(t, uint32(0), fr.GetECNMarks())

	// Deliver chunk 1 with ECN
	fr.OnChunk(1, []byte{1}, false, true)
	assert.Equal(t, uint32(1), fr.GetECNMarks())

	// Deliver chunk 2 with ECN
	fr.OnChunk(2, []byte{2}, false, true)
	assert.Equal(t, uint32(2), fr.GetECNMarks())

	// Deliver chunk 3 without ECN
	fr.OnChunk(3, []byte{3}, false, false)
	assert.Equal(t, uint32(2), fr.GetECNMarks())
}

func TestFlowReceiver_RetransmitImmediateACK(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.AckImmediateOnRetransmit = true
	cfg.DelayedAckRatio = 1 // ACK every chunk

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0 (not retransmit)
	delivered, ack, err := fr.OnChunk(0, []byte{0}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 1)
	assert.NotNil(t, ack) // Delayed ACK ratio triggers

	// Deliver chunk 1 (not retransmit)
	delivered, ack, err = fr.OnChunk(1, []byte{1}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 1)
	// May or may not ACK depending on other triggers

	// Deliver chunk 2 (retransmit)
	delivered, ack, err = fr.OnChunk(2, []byte{2}, true, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 1)
	require.NotNil(t, ack) // Immediate ACK due to retransmit
	assert.Equal(t, uint64(2), ack.CumulativeAck)
}

func TestFlowReceiver_BufferPressureACK(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.AckImmediateOnBufferPressure = true
	cfg.BufferPressureThreshold = 0.8
	cfg.MaxBufferedChunks = 10
	cfg.AckImmediateOnGap = false // Disable gap trigger

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0
	fr.OnChunk(0, []byte{0}, false, false)

	// Fill buffer to 90% (9 out of 10 chunks buffered)
	for seq := uint64(2); seq < 11; seq++ {
		delivered, ack, err := fr.OnChunk(seq, []byte{byte(seq)}, false, false)
		require.NoError(t, err)
		assert.Len(t, delivered, 0) // All buffered (waiting for seq 1)

		// Once buffer pressure >= 0.8, should get immediate ACK
		pressure := fr.GetBufferPressure()
		if pressure >= 0.8 {
			require.NotNil(t, ack, "expected ACK at pressure %.2f", pressure)
		}
	}
}

func TestFlowReceiver_MaybeAck_Timeout(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckTimeout = 10 * time.Millisecond
	cfg.DelayedAckRatio = 100 // Won't trigger by ratio

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0
	fr.OnChunk(0, []byte{0}, false, false)

	// Immediately - no timeout ACK
	ack := fr.MaybeAck()
	assert.Nil(t, ack)

	// Wait for timeout
	time.Sleep(15 * time.Millisecond)

	// Should generate ACK on timeout
	ack = fr.MaybeAck()
	require.NotNil(t, ack)
	assert.Equal(t, uint64(0), ack.CumulativeAck)
}

func TestFlowReceiver_MaybeAck_NoChunks(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckTimeout = 10 * time.Millisecond

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// No chunks delivered
	time.Sleep(15 * time.Millisecond)

	// Should not ACK (no chunks received)
	ack := fr.MaybeAck()
	assert.Nil(t, ack)
}

func TestFlowReceiver_GetStats(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Initial stats
	stats := fr.GetStats()
	assert.Equal(t, uint64(0), stats.NextExpected)
	assert.Equal(t, uint64(0), stats.HighestSeen)
	assert.Equal(t, 0, stats.BufferedCount)
	assert.Equal(t, 0.0, stats.BufferPressure)
	assert.Equal(t, uint32(0), stats.ECNMarks)

	// Deliver chunk 0
	fr.OnChunk(0, []byte{0}, false, false)

	stats = fr.GetStats()
	assert.Equal(t, uint64(1), stats.NextExpected)
	assert.Equal(t, uint64(0), stats.HighestSeen)

	// Deliver chunk 5 (out of order)
	fr.OnChunk(5, []byte{5}, false, true)

	stats = fr.GetStats()
	assert.Equal(t, uint64(1), stats.NextExpected)
	assert.Equal(t, uint64(5), stats.HighestSeen)
	assert.Equal(t, 1, stats.BufferedCount)
	assert.Equal(t, uint32(1), stats.ECNMarks)
}

func TestFlowReceiver_MaxReorderWindow(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.MaxReorderWindow = 100

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0
	fr.OnChunk(0, []byte{0}, false, false)

	// Try chunk 101 (exactly at boundary)
	delivered, ack, err := fr.OnChunk(101, []byte{101}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 0)
	require.NotNil(t, ack)

	// Try chunk 102 (beyond window)
	delivered, ack, err = fr.OnChunk(102, []byte{102}, false, false)
	assert.ErrorIs(t, err, ErrSeqOutOfWindow)
	assert.Nil(t, delivered)
	assert.Nil(t, ack)
}

func TestFlowReceiver_MaxBufferedChunks(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.MaxBufferedChunks = 10
	cfg.AckImmediateOnGap = false // Disable to avoid ACKs interfering

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0
	fr.OnChunk(0, []byte{0}, false, false)

	// Fill buffer with 10 out-of-order chunks
	for seq := uint64(2); seq < 12; seq++ {
		fr.OnChunk(seq, []byte{byte(seq)}, false, false)
	}

	assert.Equal(t, 10, fr.GetBufferedCount())

	// Insert one more (should evict farthest future)
	fr.OnChunk(12, []byte{12}, false, false)

	// Buffer should still be at max
	assert.Equal(t, 10, fr.GetBufferedCount())
}

func TestFlowReceiver_SACKRanges(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.SackMaxRanges = 4
	cfg.AckImmediateOnGap = true

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0
	fr.OnChunk(0, []byte{0}, false, false)

	// Create multiple gaps: 2-3, 5-7, 10-12, 15
	sequences := []uint64{2, 3, 5, 6, 7, 10, 11, 12, 15}
	for _, seq := range sequences {
		fr.OnChunk(seq, []byte{byte(seq)}, false, false)
	}

	// Trigger ACK
	_, ack, _ := fr.OnChunk(20, []byte{20}, false, false)
	require.NotNil(t, ack)

	// Should have 4 SACK ranges (max)
	assert.LessOrEqual(t, len(ack.SackRanges), 4)

	// Verify SACK ranges are above nextExpected (1)
	for _, sr := range ack.SackRanges {
		assert.Greater(t, sr.Start, uint64(0))
	}
}

func TestFlowReceiver_ConcurrentAccess(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	var wg sync.WaitGroup
	numGoroutines := 10
	chunksPerGoroutine := 100

	// Concurrent OnChunk calls
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			for j := 0; j < chunksPerGoroutine; j++ {
				seq := uint64(offset*chunksPerGoroutine + j)
				payload := []byte{byte(seq)}
				fr.OnChunk(seq, payload, false, false)
			}
		}(i)
	}

	// Concurrent GetStats calls
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			fr.GetStats()
			time.Sleep(time.Millisecond)
		}
	}()

	// Concurrent MaybeAck calls
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			fr.MaybeAck()
			time.Sleep(time.Millisecond)
		}
	}()

	wg.Wait()

	// Should not panic or deadlock
	stats := fr.GetStats()
	assert.Greater(t, stats.NextExpected, uint64(0))
}

func TestFlowReceiver_DirectionUplink(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Just verify construction doesn't panic
	assert.Equal(t, uint64(0), fr.GetNextExpected())
}

func TestFlowReceiver_DirectionDownlink(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionDownlink, 100, cfg)

	// Initial seq is 100
	assert.Equal(t, uint64(100), fr.GetNextExpected())

	// Deliver chunk 100
	delivered, _, err := fr.OnChunk(100, []byte{100}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 1)

	assert.Equal(t, uint64(101), fr.GetNextExpected())
}

func TestFlowReceiver_RecvWindowInACK(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.MaxBufferedChunks = 100

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0
	fr.OnChunk(0, []byte{0}, false, false)

	// Buffer 20 chunks
	for seq := uint64(2); seq < 22; seq++ {
		fr.OnChunk(seq, []byte{byte(seq)}, false, false)
	}

	assert.Equal(t, 20, fr.GetBufferedCount())

	// Trigger ACK
	_, ack, _ := fr.OnChunk(30, []byte{30}, false, false)
	require.NotNil(t, ack)

	// RecvWindow should be MaxBufferedChunks - bufferedCount
	// bufferedCount is now 21 (20 + seq 30)
	expectedWindow := uint32(100 - 21)
	assert.Equal(t, expectedWindow, ack.RecvWindowChunks)
}

func TestFlowReceiver_LargeBurstDelivery(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckRatio = 1 // ACK every chunk

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Deliver chunk 0
	delivered, ack, err := fr.OnChunk(0, []byte{0}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 1)
	require.NotNil(t, ack) // Delayed ACK ratio triggers

	// Create a gap: deliver chunk 40
	delivered, ack, err = fr.OnChunk(40, []byte{40}, false, false)
	require.NoError(t, err)
	assert.Len(t, delivered, 0)

	// Fill gap with chunks 1-39 (39 chunks will be buffered)
	for seq := uint64(2); seq < 40; seq++ {
		fr.OnChunk(seq, []byte{byte(seq)}, false, false)
	}

	// Now deliver chunk 1, which will trigger delivery of all 39 buffered chunks
	// This is a large burst delivery (>= 32 chunks in one OnChunk call)
	delivered, ack, err = fr.OnChunk(1, []byte{1}, false, false)
	require.NoError(t, err)
	assert.Greater(t, len(delivered), 32) // Large burst
	require.NotNil(t, ack)                // Should get ACK for large burst
}

func TestFlowReceiver_ComplexScenario(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.AckImmediateOnGap = true
	cfg.DelayedAckRatio = 2

	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Scenario: interleaved delivery with gaps, duplicates, ECN
	testChunks := CreateOutOfOrderPattern(0, 20, "interleaved", 100)

	var totalDelivered int
	var ackCount int

	for _, tc := range testChunks {
		delivered, ack, err := fr.OnChunk(tc.Seq, tc.Payload, tc.IsRetransmit, tc.HasECN)

		if err != nil && err != ErrDuplicate {
			t.Fatalf("unexpected error at seq %d: %v", tc.Seq, err)
		}

		totalDelivered += len(delivered)

		if ack != nil {
			ackCount++
		}
	}

	// All chunks should eventually be delivered
	stats := fr.GetStats()
	assert.Equal(t, uint64(20), stats.NextExpected)
	assert.GreaterOrEqual(t, totalDelivered, 20)
	assert.Greater(t, ackCount, 0)
}

func TestFlowReceiver_HighestSeen(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	fr := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	// Initially highest seen is 0 (before any chunks)
	assert.Equal(t, uint64(0), fr.GetHighestSeen())

	// Deliver chunk 5
	fr.OnChunk(5, []byte{5}, false, false)
	assert.Equal(t, uint64(5), fr.GetHighestSeen())

	// Deliver chunk 10
	fr.OnChunk(10, []byte{10}, false, false)
	assert.Equal(t, uint64(10), fr.GetHighestSeen())

	// Deliver chunk 3 (doesn't update highest)
	fr.OnChunk(3, []byte{3}, false, false)
	assert.Equal(t, uint64(10), fr.GetHighestSeen())

	// Deliver chunk 20
	fr.OnChunk(20, []byte{20}, false, false)
	assert.Equal(t, uint64(20), fr.GetHighestSeen())
}
