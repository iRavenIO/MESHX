package dataplane

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAckGenerator_ShouldSendImmediateAck_Gap(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.AckImmediateOnGap = true

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// No gap - should delay
	shouldAck, reason := ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)

	// Gap detected - should send immediately
	shouldAck, reason = ag.ShouldSendImmediateAck(true, false, 0.0, 0)
	assert.True(t, shouldAck)
	assert.Equal(t, "gap_detected", reason)
}

func TestAckGenerator_ShouldSendImmediateAck_Retransmit(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.AckImmediateOnRetransmit = true

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Not retransmit - should delay
	shouldAck, reason := ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)

	// Retransmit - should send immediately
	shouldAck, reason = ag.ShouldSendImmediateAck(false, true, 0.0, 0)
	assert.True(t, shouldAck)
	assert.Equal(t, "retransmit_received", reason)
}

func TestAckGenerator_ShouldSendImmediateAck_BufferPressure(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.AckImmediateOnBufferPressure = true
	cfg.BufferPressureThreshold = 0.8

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Low pressure - should delay
	shouldAck, reason := ag.ShouldSendImmediateAck(false, false, 0.5, 0)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)

	// High pressure (>= threshold) - should send immediately
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.8, 0)
	assert.True(t, shouldAck)
	assert.Equal(t, "buffer_pressure", reason)

	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.95, 0)
	assert.True(t, shouldAck)
	assert.Equal(t, "buffer_pressure", reason)
}

func TestAckGenerator_ShouldSendImmediateAck_LargeBurst(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Small delivery - should delay
	shouldAck, reason := ag.ShouldSendImmediateAck(false, false, 0.0, 10)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)

	// Large burst (>= 32 chunks) - should send immediately
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.0, 32)
	assert.True(t, shouldAck)
	assert.Equal(t, "large_burst", reason)

	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.0, 100)
	assert.True(t, shouldAck)
	assert.Equal(t, "large_burst", reason)
}

func TestAckGenerator_ShouldSendImmediateAck_DelayedAckRatio(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckRatio = 2

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// First chunk - should delay
	shouldAck, reason := ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)
	assert.Equal(t, uint32(1), ag.GetChunksSinceAck())

	// Second chunk - should send (ratio reached)
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.True(t, shouldAck)
	assert.Equal(t, "delayed_ack_ratio", reason)
	assert.Equal(t, uint32(2), ag.GetChunksSinceAck())
}

func TestAckGenerator_ShouldSendImmediateAck_Timeout(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckTimeout = 10 * time.Millisecond
	cfg.DelayedAckRatio = 100 // Prevent ratio trigger

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Immediately - should delay
	shouldAck, reason := ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)

	// Wait for timeout
	time.Sleep(15 * time.Millisecond)

	// Should send due to timeout
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.True(t, shouldAck)
	assert.Equal(t, "delayed_ack_timeout", reason)
}

func TestAckGenerator_GenerateAck_CumulativeAck(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{0x01, 0x02, 0x03, 0x04}
	ag := NewAckGenerator(flowID, cfg)

	sackRanges := []*ReceivedInterval{
		{Start: 10, End: 15},
		{Start: 20, End: 25},
	}

	ack := ag.GenerateAck(100, sackRanges, 2048, 5)

	assert.Equal(t, uint64(100), ack.CumulativeAck)
	assert.Equal(t, uint32(2048), ack.RecvWindowChunks)
	assert.Equal(t, uint32(5), ack.EcnMarks)
	assert.Equal(t, flowID[:], ack.FlowId)

	// SACK ranges
	require.Len(t, ack.SackRanges, 2)
	assert.Equal(t, uint64(10), ack.SackRanges[0].Start)
	assert.Equal(t, uint64(15), ack.SackRanges[0].End)
	assert.Equal(t, uint64(20), ack.SackRanges[1].Start)
	assert.Equal(t, uint64(25), ack.SackRanges[1].End)
}

func TestAckGenerator_GenerateAck_MaxSackRanges(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.SackMaxRanges = 4

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Provide 6 SACK ranges
	sackRanges := []*ReceivedInterval{
		{Start: 10, End: 12},
		{Start: 20, End: 22},
		{Start: 30, End: 32},
		{Start: 40, End: 42},
		{Start: 50, End: 52},
		{Start: 60, End: 62},
	}

	ack := ag.GenerateAck(5, sackRanges, 1000, 0)

	// Should be limited to 4
	assert.Len(t, ack.SackRanges, 4)

	// Should be first 4 ranges
	assert.Equal(t, uint64(10), ack.SackRanges[0].Start)
	assert.Equal(t, uint64(20), ack.SackRanges[1].Start)
	assert.Equal(t, uint64(30), ack.SackRanges[2].Start)
	assert.Equal(t, uint64(40), ack.SackRanges[3].Start)
}

func TestAckGenerator_GenerateAck_NoSackRanges(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	ack := ag.GenerateAck(100, nil, 2048, 0)

	assert.Equal(t, uint64(100), ack.CumulativeAck)
	assert.Empty(t, ack.SackRanges)
}

func TestAckGenerator_GenerateAck_UpdatesState(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Increment counter
	ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.Equal(t, uint32(1), ag.GetChunksSinceAck())

	// Generate ACK
	ack := ag.GenerateAck(50, nil, 2048, 0)

	// Counter should be reset
	assert.Equal(t, uint32(0), ag.GetChunksSinceAck())
	assert.Equal(t, uint64(50), ag.GetLastAckSeq())

	// LastAckTime should be recent
	assert.WithinDuration(t, time.Now(), ag.GetLastAckTime(), 100*time.Millisecond)

	// ACK should have data
	assert.Equal(t, uint64(50), ack.CumulativeAck)
}

func TestAckGenerator_DuplicateAckCounting(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Generate ACK for seq 100
	ag.GenerateAck(100, nil, 2048, 0)
	assert.Equal(t, 0, ag.GetDupAckCount(100))

	// Generate ACK for seq 100 again (duplicate)
	ag.GenerateAck(100, nil, 2048, 0)
	assert.Equal(t, 1, ag.GetDupAckCount(100))

	// Generate ACK for seq 100 again
	ag.GenerateAck(100, nil, 2048, 0)
	assert.Equal(t, 2, ag.GetDupAckCount(100))

	// Generate ACK for seq 101 (advances)
	ag.GenerateAck(101, nil, 2048, 0)

	// Dup count should be cleared
	assert.Equal(t, 0, ag.GetDupAckCount(100))
	assert.Equal(t, 0, ag.GetDupAckCount(101))
}

func TestAckGenerator_ResetDelayedAckCounter(t *testing.T) {
	cfg := DefaultReceiverConfig()
	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Increment counter
	ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.Equal(t, uint32(2), ag.GetChunksSinceAck())

	// Reset
	ag.ResetDelayedAckCounter()
	assert.Equal(t, uint32(0), ag.GetChunksSinceAck())
}

func TestAckGenerator_ShouldAckOnTimeout_NoChunks(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckTimeout = 10 * time.Millisecond

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// No chunks received - should not ACK
	assert.False(t, ag.ShouldAckOnTimeout())

	// Wait for timeout
	time.Sleep(15 * time.Millisecond)

	// Still no chunks - should not ACK
	assert.False(t, ag.ShouldAckOnTimeout())
}

func TestAckGenerator_ShouldAckOnTimeout_WithChunks(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckTimeout = 10 * time.Millisecond

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Receive a chunk
	ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.Equal(t, uint32(1), ag.GetChunksSinceAck())

	// Immediately - should not timeout yet
	assert.False(t, ag.ShouldAckOnTimeout())

	// Wait for timeout
	time.Sleep(15 * time.Millisecond)

	// Should ACK on timeout
	assert.True(t, ag.ShouldAckOnTimeout())
}

func TestAckGenerator_ShouldAckOnTimeout_AfterGenerateAck(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckTimeout = 10 * time.Millisecond

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Receive chunks
	ag.ShouldSendImmediateAck(false, false, 0.0, 0)

	// Generate ACK
	ag.GenerateAck(100, nil, 2048, 0)

	// Counter reset, no chunks since ACK
	assert.Equal(t, uint32(0), ag.GetChunksSinceAck())

	// Should not ACK on timeout (no chunks received)
	time.Sleep(15 * time.Millisecond)
	assert.False(t, ag.ShouldAckOnTimeout())
}

func TestAckGenerator_PriorityOfTriggers(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckRatio = 10 // High ratio so it doesn't trigger

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Gap takes priority
	shouldAck, reason := ag.ShouldSendImmediateAck(true, true, 0.9, 50)
	assert.True(t, shouldAck)
	assert.Equal(t, "gap_detected", reason)

	// Retransmit (no gap)
	shouldAck, reason = ag.ShouldSendImmediateAck(false, true, 0.9, 50)
	assert.True(t, shouldAck)
	assert.Equal(t, "retransmit_received", reason)

	// Buffer pressure (no gap, no retransmit)
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.9, 50)
	assert.True(t, shouldAck)
	assert.Equal(t, "buffer_pressure", reason)

	// Large burst (no gap, no retransmit, low pressure)
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.5, 50)
	assert.True(t, shouldAck)
	assert.Equal(t, "large_burst", reason)
}

func TestAckGenerator_DelayedAckCadence(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.DelayedAckRatio = 2
	cfg.DelayedAckTimeout = 100 * time.Millisecond

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Chunk 1 - delay
	shouldAck, _ := ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.False(t, shouldAck)

	// Chunk 2 - send (ratio reached)
	shouldAck, reason := ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.True(t, shouldAck)
	assert.Equal(t, "delayed_ack_ratio", reason)

	// Generate ACK (resets counter)
	ag.GenerateAck(2, nil, 2048, 0)

	// Chunk 3 - delay
	shouldAck, _ = ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.False(t, shouldAck)

	// Chunk 4 - send (ratio reached again)
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.0, 0)
	assert.True(t, shouldAck)
	assert.Equal(t, "delayed_ack_ratio", reason)
}

func TestAckGenerator_DisableImmediateTriggers(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.AckImmediateOnGap = false
	cfg.AckImmediateOnRetransmit = false
	cfg.AckImmediateOnBufferPressure = false
	cfg.DelayedAckRatio = 10 // Won't reach in this test

	flowID := FlowID{}
	ag := NewAckGenerator(flowID, cfg)

	// Gap - should not trigger (disabled)
	shouldAck, reason := ag.ShouldSendImmediateAck(true, false, 0.0, 0)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)

	// Retransmit - should not trigger (disabled)
	shouldAck, reason = ag.ShouldSendImmediateAck(false, true, 0.0, 0)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)

	// Buffer pressure - should not trigger (disabled)
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.9, 0)
	assert.False(t, shouldAck)
	assert.Equal(t, "delayed", reason)

	// Large burst - should still trigger (not configurable)
	shouldAck, reason = ag.ShouldSendImmediateAck(false, false, 0.0, 50)
	assert.True(t, shouldAck)
	assert.Equal(t, "large_burst", reason)
}
