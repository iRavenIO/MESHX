package dataplane

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReassemblyBuffer_InOrderDelivery(t *testing.T) {
	cfg := DefaultReceiverConfig()
	rb := NewReassemblyBuffer(cfg, 0)

	// Insert chunks in order: 0, 1, 2, 3, 4
	for i := uint64(0); i < 5; i++ {
		meta := &ChunkMeta{
			Seq:     i,
			Size:    100,
			Payload: []byte{byte(i)},
		}

		accepted, err := rb.Insert(meta)
		require.NoError(t, err)
		assert.True(t, accepted)

		// Should deliver immediately when in-order
		delivered := rb.PopContiguous()
		assert.Len(t, delivered, 1)
		assert.Equal(t, i, delivered[0].Seq)
	}

	assert.Equal(t, uint64(5), rb.GetNextExpected())
	assert.Equal(t, 0, rb.GetBufferedCount())
}

func TestReassemblyBuffer_SingleGapOutOfOrder(t *testing.T) {
	cfg := DefaultReceiverConfig()
	rb := NewReassemblyBuffer(cfg, 0)

	// Insert: 0, 2, 3 (gap at 1)
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	delivered := rb.PopContiguous()
	assert.Len(t, delivered, 1)

	rb.Insert(&ChunkMeta{Seq: 2, Size: 100, Payload: []byte{2}})
	delivered = rb.PopContiguous()
	assert.Len(t, delivered, 0) // Can't deliver 2 yet

	rb.Insert(&ChunkMeta{Seq: 3, Size: 100, Payload: []byte{3}})
	delivered = rb.PopContiguous()
	assert.Len(t, delivered, 0) // Still waiting for 1

	// Fill gap with 1
	rb.Insert(&ChunkMeta{Seq: 1, Size: 100, Payload: []byte{1}})
	delivered = rb.PopContiguous()
	assert.Len(t, delivered, 3) // Should deliver 1, 2, 3

	assert.Equal(t, uint64(1), delivered[0].Seq)
	assert.Equal(t, uint64(2), delivered[1].Seq)
	assert.Equal(t, uint64(3), delivered[2].Seq)

	assert.Equal(t, uint64(4), rb.GetNextExpected())
}

func TestReassemblyBuffer_MultipleGaps(t *testing.T) {
	cfg := DefaultReceiverConfig()
	rb := NewReassemblyBuffer(cfg, 0)

	// Insert: 0, 2, 4, 6 (gaps at 1, 3, 5)
	for i := uint64(0); i <= 6; i += 2 {
		rb.Insert(&ChunkMeta{Seq: i, Size: 100, Payload: []byte{byte(i)}})
		rb.PopContiguous()
	}

	assert.Equal(t, uint64(1), rb.GetNextExpected())
	assert.Equal(t, 3, rb.GetBufferedCount()) // 2, 4, 6

	// Fill gap 1
	rb.Insert(&ChunkMeta{Seq: 1, Size: 100, Payload: []byte{1}})
	delivered := rb.PopContiguous()
	assert.Len(t, delivered, 2) // Delivers 1, 2

	// Fill gap 3
	rb.Insert(&ChunkMeta{Seq: 3, Size: 100, Payload: []byte{3}})
	delivered = rb.PopContiguous()
	assert.Len(t, delivered, 2) // Delivers 3, 4

	// Fill gap 5
	rb.Insert(&ChunkMeta{Seq: 5, Size: 100, Payload: []byte{5}})
	delivered = rb.PopContiguous()
	assert.Len(t, delivered, 2) // Delivers 5, 6

	assert.Equal(t, uint64(7), rb.GetNextExpected())
	assert.Equal(t, 0, rb.GetBufferedCount())
}

func TestReassemblyBuffer_MaxReorderWindowEnforcement(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.MaxReorderWindow = 100
	rb := NewReassemblyBuffer(cfg, 0)

	// Deliver seq 0
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	rb.PopContiguous()

	// Try to insert seq 101 (exactly at boundary)
	accepted, err := rb.Insert(&ChunkMeta{Seq: 101, Size: 100, Payload: []byte{101}})
	require.NoError(t, err)
	assert.True(t, accepted)

	// Try to insert seq 102 (beyond window)
	accepted, err = rb.Insert(&ChunkMeta{Seq: 102, Size: 100, Payload: []byte{102}})
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrSeqOutOfWindow)
	assert.False(t, accepted)
}

func TestReassemblyBuffer_MaxBufferedChunksEviction(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.MaxBufferedChunks = 10
	rb := NewReassemblyBuffer(cfg, 0)

	// Deliver seq 0
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	rb.PopContiguous()

	// Insert 10 out-of-order chunks (fills buffer)
	for i := uint64(2); i < 12; i++ {
		rb.Insert(&ChunkMeta{Seq: i, Size: 100, Payload: []byte{byte(i)}})
	}

	assert.Equal(t, 10, rb.GetBufferedCount())

	// Insert one more (should evict farthest future)
	rb.Insert(&ChunkMeta{Seq: 12, Size: 100, Payload: []byte{12}})

	// Buffer should still be at max
	assert.Equal(t, 10, rb.GetBufferedCount())

	// Seq 11 should have been evicted (highest seq)
	_, exists := rb.chunks[11]
	assert.False(t, exists)
}

func TestReassemblyBuffer_MaxBufferedBytesEviction(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.MaxBufferedBytes = 1000
	rb := NewReassemblyBuffer(cfg, 0)

	// Deliver seq 0
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	rb.PopContiguous()

	// Insert chunks totaling 1000 bytes
	for i := uint64(2); i < 12; i++ {
		rb.Insert(&ChunkMeta{Seq: i, Size: 100, Payload: make([]byte, 100)})
	}

	assert.Equal(t, uint64(1000), rb.totalBytes)

	// Insert one more (should trigger eviction)
	rb.Insert(&ChunkMeta{Seq: 12, Size: 100, Payload: make([]byte, 100)})

	// Should have evicted and stayed within limit
	assert.LessOrEqual(t, rb.totalBytes, cfg.MaxBufferedBytes)
}

func TestReassemblyBuffer_DuplicateDetection(t *testing.T) {
	cfg := DefaultReceiverConfig()
	rb := NewReassemblyBuffer(cfg, 0)

	// Insert seq 5
	accepted, err := rb.Insert(&ChunkMeta{Seq: 5, Size: 100, Payload: []byte{5}})
	require.NoError(t, err)
	assert.True(t, accepted)

	// Try to insert seq 5 again
	accepted, err = rb.Insert(&ChunkMeta{Seq: 5, Size: 100, Payload: []byte{5}})
	assert.ErrorIs(t, err, ErrDuplicate)
	assert.False(t, accepted)
}

func TestReassemblyBuffer_OldSeqSilentDrop(t *testing.T) {
	cfg := DefaultReceiverConfig()
	rb := NewReassemblyBuffer(cfg, 0)

	// Deliver 0, 1, 2
	for i := uint64(0); i < 3; i++ {
		rb.Insert(&ChunkMeta{Seq: i, Size: 100, Payload: []byte{byte(i)}})
		rb.PopContiguous()
	}

	assert.Equal(t, uint64(3), rb.GetNextExpected())

	// Try to insert seq 1 (already delivered)
	accepted, err := rb.Insert(&ChunkMeta{Seq: 1, Size: 100, Payload: []byte{1}})
	require.NoError(t, err)
	assert.False(t, accepted) // Silently dropped
}

func TestReassemblyBuffer_GetSackRanges(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.SackMaxRanges = 4
	rb := NewReassemblyBuffer(cfg, 0)

	// Deliver seq 0
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	rb.PopContiguous()

	// Insert: 2-3, 5-7, 10-12, 15
	for _, seq := range []uint64{2, 3, 5, 6, 7, 10, 11, 12, 15} {
		rb.Insert(&ChunkMeta{Seq: seq, Size: 100, Payload: []byte{byte(seq)}})
	}

	// Get SACK ranges
	sackRanges := rb.GetSackRanges(4)

	// Should have 4 ranges: [2-3], [5-7], [10-12], [15-15]
	assert.Len(t, sackRanges, 4)

	assert.Equal(t, uint64(2), sackRanges[0].Start)
	assert.Equal(t, uint64(3), sackRanges[0].End)

	assert.Equal(t, uint64(5), sackRanges[1].Start)
	assert.Equal(t, uint64(7), sackRanges[1].End)

	assert.Equal(t, uint64(10), sackRanges[2].Start)
	assert.Equal(t, uint64(12), sackRanges[2].End)

	assert.Equal(t, uint64(15), sackRanges[3].Start)
	assert.Equal(t, uint64(15), sackRanges[3].End)
}

func TestReassemblyBuffer_GetSackRangesMaxLimit(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.SackMaxRanges = 2
	rb := NewReassemblyBuffer(cfg, 0)

	// Deliver seq 0
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	rb.PopContiguous()

	// Insert 5 disjoint ranges
	for _, seq := range []uint64{2, 5, 8, 11, 14} {
		rb.Insert(&ChunkMeta{Seq: seq, Size: 100, Payload: []byte{byte(seq)}})
	}

	// Get SACK ranges (limited to 2)
	sackRanges := rb.GetSackRanges(2)

	assert.Len(t, sackRanges, 2)
}

func TestReassemblyBuffer_HasGap(t *testing.T) {
	cfg := DefaultReceiverConfig()
	rb := NewReassemblyBuffer(cfg, 0)

	// No gap initially
	assert.False(t, rb.HasGap())

	// Deliver seq 0
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	rb.PopContiguous()

	// Still no gap
	assert.False(t, rb.HasGap())

	// Insert seq 2 (creates gap at 1)
	rb.Insert(&ChunkMeta{Seq: 2, Size: 100, Payload: []byte{2}})

	// Now has gap
	assert.True(t, rb.HasGap())

	// Fill gap
	rb.Insert(&ChunkMeta{Seq: 1, Size: 100, Payload: []byte{1}})
	rb.PopContiguous()

	// No gap again
	assert.False(t, rb.HasGap())
}

func TestReassemblyBuffer_BufferPressure(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.MaxBufferedChunks = 100
	cfg.MaxBufferedBytes = 10000
	rb := NewReassemblyBuffer(cfg, 0)

	// Deliver seq 0
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	rb.PopContiguous()

	// Fill 50% of chunk buffer
	for i := uint64(2); i < 52; i++ {
		rb.Insert(&ChunkMeta{Seq: i, Size: 100, Payload: make([]byte, 100)})
	}

	pressure := rb.GetBufferPressure()
	assert.InDelta(t, 0.5, pressure, 0.01)

	// Fill to 90%
	for i := uint64(52); i < 92; i++ {
		rb.Insert(&ChunkMeta{Seq: i, Size: 100, Payload: make([]byte, 100)})
	}

	pressure = rb.GetBufferPressure()
	assert.Greater(t, pressure, 0.8)
}

func TestReassemblyBuffer_IntervalMerging(t *testing.T) {
	cfg := DefaultReceiverConfig()
	rb := NewReassemblyBuffer(cfg, 0)

	// Deliver seq 0
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	rb.PopContiguous()

	// Insert: 2, 3, 5, 6 (two intervals)
	rb.Insert(&ChunkMeta{Seq: 2, Size: 100, Payload: []byte{2}})
	rb.Insert(&ChunkMeta{Seq: 3, Size: 100, Payload: []byte{3}})
	rb.Insert(&ChunkMeta{Seq: 5, Size: 100, Payload: []byte{5}})
	rb.Insert(&ChunkMeta{Seq: 6, Size: 100, Payload: []byte{6}})

	// Should have 2 intervals
	assert.Len(t, rb.intervals, 2)

	// Insert 4 (should merge intervals)
	rb.Insert(&ChunkMeta{Seq: 4, Size: 100, Payload: []byte{4}})

	// Should have 1 interval now [2-6]
	assert.Len(t, rb.intervals, 1)
	assert.Equal(t, uint64(2), rb.intervals[0].Start)
	assert.Equal(t, uint64(6), rb.intervals[0].End)
}

func TestReassemblyBuffer_ComplexityRegression(t *testing.T) {
	cfg := DefaultReceiverConfig()
	cfg.MaxBufferedChunks = 20000
	rb := NewReassemblyBuffer(cfg, 0)

	// Insert 10k chunks in reverse order (worst case)
	start := time.Now()

	for i := uint64(10000); i > 0; i-- {
		rb.Insert(&ChunkMeta{Seq: i, Size: 100, Payload: []byte{byte(i)}})
	}

	elapsed := time.Since(start)

	// Should complete in reasonable time (not O(n^2))
	// Generous limit for CI environments
	assert.Less(t, elapsed, 5*time.Second, "Insertion took too long, possible O(n^2) behavior")

	// Deliver seq 0 and pop all
	rb.Insert(&ChunkMeta{Seq: 0, Size: 100, Payload: []byte{0}})
	delivered := rb.PopContiguous()

	assert.Len(t, delivered, 10001) // All chunks
}
