package dataplane

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSenderState(t *testing.T) {
	sender := NewSenderState(1000)

	require.NotNil(t, sender)
	assert.Equal(t, uint64(0), sender.NextSeq)
	assert.Equal(t, uint32(1000), sender.SendWindow)
	assert.NotNil(t, sender.Inflight)
	assert.NotNil(t, sender.RTO)
	assert.Len(t, sender.Inflight, 0)
}

func TestSenderState_SendChunk(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	payload := []byte("test payload")

	// Send chunk
	seq, pathID, err := sender.SendChunk(payload, pathSet)

	require.NoError(t, err)
	assert.Equal(t, uint64(0), seq)
	assert.Equal(t, uint32(1), pathID)
	assert.Equal(t, uint64(1), sender.NextSeq)
	assert.Len(t, sender.Inflight, 1)

	// Verify inflight entry
	chunk, exists := sender.GetInflightChunk(0)
	require.True(t, exists)
	assert.Equal(t, uint64(0), chunk.Seq)
	assert.Equal(t, len(payload), chunk.Bytes)
}

func TestSenderState_SendChunk_WindowFull(t *testing.T) {
	sender := NewSenderState(2) // Small window
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	// Fill window
	_, _, err := sender.SendChunk([]byte("chunk1"), pathSet)
	require.NoError(t, err)

	_, _, err = sender.SendChunk([]byte("chunk2"), pathSet)
	require.NoError(t, err)

	// Window full
	_, _, err = sender.SendChunk([]byte("chunk3"), pathSet)
	assert.ErrorIs(t, err, ErrSendWindowFull)
}

func TestSenderState_SendChunk_NoPathsAvailable(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{}) // No paths added

	_, _, err := sender.SendChunk([]byte("test"), pathSet)
	assert.ErrorIs(t, err, ErrNoPathsAvailable)
}

func TestSenderState_ProcessAck_CumulativeAck(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	// Send 5 chunks
	for i := 0; i < 5; i++ {
		_, _, err := sender.SendChunk([]byte("test"), pathSet)
		require.NoError(t, err)
	}

	assert.Len(t, sender.Inflight, 5)

	// ACK chunks 0-2
	ack := &proto.Ack{
		CumulativeAck:    2,
		RecvWindowChunks: 1000,
	}

	ackedSeqs, err := sender.ProcessAck(ack)
	require.NoError(t, err)

	assert.Len(t, ackedSeqs, 3)
	assert.Len(t, sender.Inflight, 2)

	// Verify remaining inflight
	_, exists := sender.GetInflightChunk(0)
	assert.False(t, exists)
	_, exists = sender.GetInflightChunk(3)
	assert.True(t, exists)
}

func TestSenderState_ProcessAck_SackRanges(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	// Send 10 chunks
	for i := 0; i < 10; i++ {
		_, _, err := sender.SendChunk([]byte("test"), pathSet)
		require.NoError(t, err)
	}

	// ACK: cumulative=2, SACK=[5-7, 9-9]
	ack := &proto.Ack{
		CumulativeAck: 2,
		SackRanges: []*proto.SackRange{
			{Start: 5, End: 7},
			{Start: 9, End: 9},
		},
		RecvWindowChunks: 1000,
	}

	ackedSeqs, err := sender.ProcessAck(ack)
	require.NoError(t, err)

	// Should ACK: 0,1,2 (cumulative) + 5,6,7,9 (SACK) = 7 chunks
	assert.Len(t, ackedSeqs, 7)

	// Verify remaining inflight: 3,4,8
	assert.Len(t, sender.Inflight, 3)
	_, exists := sender.GetInflightChunk(3)
	assert.True(t, exists)
	_, exists = sender.GetInflightChunk(4)
	assert.True(t, exists)
	_, exists = sender.GetInflightChunk(8)
	assert.True(t, exists)
}

func TestSenderState_ProcessAck_UpdateWindow(t *testing.T) {
	sender := NewSenderState(1000)

	ack := &proto.Ack{
		CumulativeAck:    0,
		RecvWindowChunks: 500,
	}

	_, err := sender.ProcessAck(ack)
	require.NoError(t, err)

	assert.Equal(t, uint32(500), sender.GetSendWindow())
}

func TestSenderState_CheckRetransmit(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	// Send chunks
	_, _, err := sender.SendChunk([]byte("chunk1"), pathSet)
	require.NoError(t, err)

	time.Sleep(10 * time.Millisecond)

	_, _, err = sender.SendChunk([]byte("chunk2"), pathSet)
	require.NoError(t, err)

	// Manually set RTO to 5ms
	sender.RTO.mu.Lock()
	sender.RTO.RTO = 5 * time.Millisecond
	sender.RTO.mu.Unlock()

	// Wait for RTO
	time.Sleep(10 * time.Millisecond)

	// Check retransmit
	retransmit := sender.CheckRetransmit(time.Now())

	// Both chunks should timeout
	assert.Len(t, retransmit, 2)
}

func TestSenderState_MarkRetransmitted(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	seq, _, err := sender.SendChunk([]byte("test"), pathSet)
	require.NoError(t, err)

	// Mark as retransmitted
	err = sender.MarkRetransmitted(seq, 2, time.Now())
	require.NoError(t, err)

	chunk, exists := sender.GetInflightChunk(seq)
	require.True(t, exists)
	assert.True(t, chunk.Retransmitted)
	assert.Equal(t, 1, chunk.RetransmitCount)
	assert.Equal(t, uint32(2), chunk.PathID)
}

func TestSenderState_MarkRetransmitted_NotInflight(t *testing.T) {
	sender := NewSenderState(1000)

	err := sender.MarkRetransmitted(999, 1, time.Now())
	assert.Error(t, err)
}

func TestSenderState_GetInflightCount(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	assert.Equal(t, 0, sender.GetInflightCount())

	sender.SendChunk([]byte("test1"), pathSet)
	assert.Equal(t, 1, sender.GetInflightCount())

	sender.SendChunk([]byte("test2"), pathSet)
	assert.Equal(t, 2, sender.GetInflightCount())
}

func TestSenderState_GetInflightBytes(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	sender.SendChunk([]byte("1234"), pathSet)
	sender.SendChunk([]byte("567890"), pathSet)

	assert.Equal(t, 10, sender.GetInflightBytes())
}

func TestSenderState_GetOldestInflightSeq(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	// No inflight
	_, exists := sender.GetOldestInflightSeq()
	assert.False(t, exists)

	// Send chunks (seq 0, 1, 2)
	sender.SendChunk([]byte("test"), pathSet)
	sender.SendChunk([]byte("test"), pathSet)
	sender.SendChunk([]byte("test"), pathSet)

	oldest, exists := sender.GetOldestInflightSeq()
	require.True(t, exists)
	assert.Equal(t, uint64(0), oldest)

	// ACK seq 0
	sender.RemoveInflightChunk(0)

	oldest, exists = sender.GetOldestInflightSeq()
	require.True(t, exists)
	assert.Equal(t, uint64(1), oldest)
}

func TestSenderState_GetInflightSeqs(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	sender.SendChunk([]byte("test"), pathSet)
	sender.SendChunk([]byte("test"), pathSet)
	sender.SendChunk([]byte("test"), pathSet)

	seqs := sender.GetInflightSeqs()
	assert.Len(t, seqs, 3)
	assert.Contains(t, seqs, uint64(0))
	assert.Contains(t, seqs, uint64(1))
	assert.Contains(t, seqs, uint64(2))
}

func TestSenderState_ClearInflight(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	sender.SendChunk([]byte("test"), pathSet)
	sender.SendChunk([]byte("test"), pathSet)

	assert.Len(t, sender.Inflight, 2)

	sender.ClearInflight()
	assert.Len(t, sender.Inflight, 0)
}

func TestSenderState_GetStats(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	// Send chunks
	sender.SendChunk([]byte("1234"), pathSet)
	sender.SendChunk([]byte("567890"), pathSet)

	// Mark one as retransmitted
	sender.MarkRetransmitted(1, 1, time.Now())

	stats := sender.GetStats()

	assert.Equal(t, uint64(2), stats.NextSeq)
	assert.Equal(t, 2, stats.InflightCount)
	assert.Equal(t, 10, stats.InflightBytes)
	assert.Equal(t, uint32(1000), stats.SendWindow)
	assert.Equal(t, 1, stats.RetransmitCount)
}

func TestSenderState_ConcurrentAccess(t *testing.T) {
	sender := NewSenderState(1000)
	pathSet := NewPathSet(FlowID{}, NodeID{})
	pathSet.AddPath(1)

	// Concurrent sends
	done := make(chan bool, 10)

	for i := 0; i < 10; i++ {
		go func() {
			_, _, err := sender.SendChunk([]byte("test"), pathSet)
			if err != nil && err != ErrSendWindowFull {
				t.Errorf("unexpected error: %v", err)
			}
			done <- true
		}()
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	// All should succeed
	assert.Equal(t, 10, sender.GetInflightCount())
	assert.Equal(t, uint64(10), sender.GetNextSeq())
}
