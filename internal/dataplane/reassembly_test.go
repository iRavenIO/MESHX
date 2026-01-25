package dataplane

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewReassembler(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	reassembler := NewReassembler(flowID, 256)
	assert.NotNil(t, reassembler)
	assert.Equal(t, uint64(0), reassembler.GetCumulativeAck())
}

func TestReassemblerInOrder(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	reassembler := NewReassembler(flowID, 256)

	// Process chunks in order
	for i := uint64(0); i < 10; i++ {
		payload := []byte{byte(i)}
		err := reassembler.ProcessChunk(i, payload)
		require.NoError(t, err)
	}

	// Cumulative ack should advance to 10
	assert.Equal(t, uint64(10), reassembler.GetCumulativeAck())

	// Buffer should be empty
	assert.Equal(t, 0, reassembler.GetBufferSize())
}

func TestReassemblerOutOfOrder(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	reassembler := NewReassembler(flowID, 256)

	// Receive chunks 2, 3, 4 (missing 0, 1)
	err = reassembler.ProcessChunk(2, []byte{2})
	require.NoError(t, err)

	err = reassembler.ProcessChunk(3, []byte{3})
	require.NoError(t, err)

	err = reassembler.ProcessChunk(4, []byte{4})
	require.NoError(t, err)

	// Cumulative ack should still be 0 (waiting for 0, 1)
	assert.Equal(t, uint64(0), reassembler.GetCumulativeAck())

	// Buffer should have 3 chunks
	assert.Equal(t, 3, reassembler.GetBufferSize())

	// Now receive chunk 0
	err = reassembler.ProcessChunk(0, []byte{0})
	require.NoError(t, err)

	// Still waiting for 1
	assert.Equal(t, uint64(1), reassembler.GetCumulativeAck())

	// Receive chunk 1
	err = reassembler.ProcessChunk(1, []byte{1})
	require.NoError(t, err)

	// Now all chunks should be delivered
	assert.Equal(t, uint64(5), reassembler.GetCumulativeAck())
	assert.Equal(t, 0, reassembler.GetBufferSize())
}

func TestReassemblerDuplicate(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	reassembler := NewReassembler(flowID, 256)

	// Process chunk 0
	err = reassembler.ProcessChunk(0, []byte{0})
	require.NoError(t, err)

	// Process chunk 0 again (duplicate)
	err = reassembler.ProcessChunk(0, []byte{0})
	assert.ErrorIs(t, err, ErrDuplicateChunk)

	// Cumulative ack should be 1
	assert.Equal(t, uint64(1), reassembler.GetCumulativeAck())
}

func TestReassemblerBufferFull(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	// Small buffer
	reassembler := NewReassembler(flowID, 5)

	// Fill buffer (skip chunk 0, add 1-5)
	for i := uint64(1); i <= 5; i++ {
		err := reassembler.ProcessChunk(i, []byte{byte(i)})
		require.NoError(t, err)
	}

	// Try to add one more (should fail)
	err = reassembler.ProcessChunk(6, []byte{6})
	assert.ErrorIs(t, err, ErrBufferFull)
}

func TestReassemblerGenerateAck(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	reassembler := NewReassembler(flowID, 256)

	// Process chunks 0, 1, 2
	for i := uint64(0); i < 3; i++ {
		err := reassembler.ProcessChunk(i, []byte{byte(i)})
		require.NoError(t, err)
	}

	ack := reassembler.GenerateAck()

	// Convert flowID to [16]byte for comparison
	var expectedFlowID [16]byte
	copy(expectedFlowID[:], flowID[:])
	assert.Equal(t, expectedFlowID, ack.FlowID)
	assert.Equal(t, uint64(3), ack.CumulativeAck)
	assert.Empty(t, ack.SACKRanges)
	assert.Equal(t, uint32(ProtoMagic), ack.Proto)
}

func TestReassemblerGenerateAckWithSACK(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	reassembler := NewReassembler(flowID, 256)

	// Process chunks 0, 1, 2
	for i := uint64(0); i < 3; i++ {
		err := reassembler.ProcessChunk(i, []byte{byte(i)})
		require.NoError(t, err)
	}

	// Skip 3, 4, add 5, 6
	err = reassembler.ProcessChunk(5, []byte{5})
	require.NoError(t, err)

	err = reassembler.ProcessChunk(6, []byte{6})
	require.NoError(t, err)

	// Skip 7, add 8, 9
	err = reassembler.ProcessChunk(8, []byte{8})
	require.NoError(t, err)

	err = reassembler.ProcessChunk(9, []byte{9})
	require.NoError(t, err)

	ack := reassembler.GenerateAck()
	assert.Equal(t, uint64(3), ack.CumulativeAck)

	// Should have SACK ranges for [5-6] and [8-9]
	assert.Len(t, ack.SACKRanges, 2)
	assert.Equal(t, uint64(5), ack.SACKRanges[0].Start)
	assert.Equal(t, uint64(6), ack.SACKRanges[0].End)
	assert.Equal(t, uint64(8), ack.SACKRanges[1].Start)
	assert.Equal(t, uint64(9), ack.SACKRanges[1].End)
}

func TestReassemblerStats(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	reassembler := NewReassembler(flowID, 256)

	// Process 5 chunks in order
	for i := uint64(0); i < 5; i++ {
		err := reassembler.ProcessChunk(i, []byte{byte(i)})
		require.NoError(t, err)
	}

	// Try to add a duplicate
	err = reassembler.ProcessChunk(2, []byte{2})
	assert.Error(t, err)

	received, delivered, duplicates := reassembler.GetStats()
	assert.Equal(t, uint64(5), received)
	assert.Equal(t, uint64(5), delivered)
	assert.Equal(t, uint64(1), duplicates)
}

func TestReassemblerReset(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	reassembler := NewReassembler(flowID, 256)

	// Process some chunks
	for i := uint64(0); i < 5; i++ {
		err := reassembler.ProcessChunk(i, []byte{byte(i)})
		require.NoError(t, err)
	}

	assert.Equal(t, uint64(5), reassembler.GetCumulativeAck())

	// Reset
	reassembler.Reset()

	assert.Equal(t, uint64(0), reassembler.GetCumulativeAck())
	assert.Equal(t, 0, reassembler.GetBufferSize())
}
