package dataplane

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplayWindow_InOrder(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	// Accept sequences 0, 1, 2, 3 in order
	for seq := uint64(0); seq < 4; seq++ {
		accept, reason := rw.Check(seq)
		assert.True(t, accept)
		assert.Equal(t, "accepted", reason)
	}

	// Verify all marked as received
	for seq := uint64(0); seq < 4; seq++ {
		assert.True(t, rw.IsReceived(seq))
	}
}

func TestReplayWindow_DuplicateDetection(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	// Accept seq 5
	accept, reason := rw.Check(5)
	require.True(t, accept)
	assert.Equal(t, "accepted", reason)

	// Try seq 5 again (duplicate)
	accept, reason = rw.Check(5)
	assert.False(t, accept)
	assert.Equal(t, "duplicate", reason)

	// Accept seq 10
	accept, _ = rw.Check(10)
	require.True(t, accept)

	// Try seq 10 again (duplicate)
	accept, reason = rw.Check(10)
	assert.False(t, accept)
	assert.Equal(t, "duplicate", reason)
}

func TestReplayWindow_TooOld(t *testing.T) {
	rw := NewReplayWindow(1024, 100)

	// Try seq 99 (below windowBase of 100)
	accept, reason := rw.Check(99)
	assert.False(t, accept)
	assert.Equal(t, "too_old", reason)

	// Try seq 50 (way below)
	accept, reason = rw.Check(50)
	assert.False(t, accept)
	assert.Equal(t, "too_old", reason)

	// Accept seq 100 (at base)
	accept, reason = rw.Check(100)
	assert.True(t, accept)
	assert.Equal(t, "accepted", reason)
}

func TestReplayWindow_WindowShift(t *testing.T) {
	rw := NewReplayWindow(64, 0)

	// Accept seq 0, 1, 2
	for seq := uint64(0); seq < 3; seq++ {
		rw.Check(seq)
	}

	// Check seq 65 (beyond window of 64) - should trigger shift
	accept, reason := rw.Check(65)
	assert.True(t, accept)
	assert.Equal(t, "accepted", reason)

	// Window should have shifted forward
	// Seq 0, 1, 2 should now be outside window (too old)
	accept, reason = rw.Check(0)
	assert.False(t, accept)
	assert.Equal(t, "too_old", reason)

	accept, reason = rw.Check(1)
	assert.False(t, accept)
	assert.Equal(t, "too_old", reason)
}

func TestReplayWindow_AdvanceWindow(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	// Mark some sequences as received
	rw.Check(5)
	rw.Check(10)
	rw.Check(15)

	// Advance window base to 100
	rw.AdvanceBase(100)

	assert.Equal(t, uint64(100), rw.GetWindowBase())

	// Old sequences should be too old
	accept, reason := rw.Check(5)
	assert.False(t, accept)
	assert.Equal(t, "too_old", reason)

	// New sequences should work
	accept, reason = rw.Check(100)
	assert.True(t, accept)
	assert.Equal(t, "accepted", reason)

	accept, reason = rw.Check(500)
	assert.True(t, accept)
	assert.Equal(t, "accepted", reason)
}

func TestReplayWindow_LargeShift(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	// Mark some sequences
	rw.Check(10)
	rw.Check(20)
	rw.Check(30)

	// Shift by more than window size (clears everything)
	rw.Check(2000)

	assert.GreaterOrEqual(t, rw.GetWindowBase(), uint64(2000))

	// Old sequences marked should not be received anymore
	assert.False(t, rw.IsReceived(10))
	assert.False(t, rw.IsReceived(20))
	assert.False(t, rw.IsReceived(30))

	// But 2000 should be received
	assert.True(t, rw.IsReceived(2000))
}

func TestReplayWindow_IsReceived(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	// Nothing received initially
	assert.False(t, rw.IsReceived(0))
	assert.False(t, rw.IsReceived(100))

	// Accept some sequences
	rw.Check(0)
	rw.Check(5)
	rw.Check(10)

	// Should be marked
	assert.True(t, rw.IsReceived(0))
	assert.True(t, rw.IsReceived(5))
	assert.True(t, rw.IsReceived(10))

	// Others not marked
	assert.False(t, rw.IsReceived(1))
	assert.False(t, rw.IsReceived(6))
	assert.False(t, rw.IsReceived(11))
}

func TestReplayWindow_IsReceivedOutOfWindow(t *testing.T) {
	rw := NewReplayWindow(64, 100)

	// Query outside window (below base)
	assert.False(t, rw.IsReceived(50))
	assert.False(t, rw.IsReceived(99))

	// Query outside window (above base + size)
	assert.False(t, rw.IsReceived(200))
	assert.False(t, rw.IsReceived(1000))

	// Query within window
	rw.Check(120)
	assert.True(t, rw.IsReceived(120))
}

func TestReplayWindow_MarkReceived(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	// Explicitly mark sequences
	rw.MarkReceived(5)
	rw.MarkReceived(10)
	rw.MarkReceived(15)

	// Should be marked
	assert.True(t, rw.IsReceived(5))
	assert.True(t, rw.IsReceived(10))
	assert.True(t, rw.IsReceived(15))

	// Try to Check marked sequences (should be duplicates)
	accept, reason := rw.Check(5)
	assert.False(t, accept)
	assert.Equal(t, "duplicate", reason)
}

func TestReplayWindow_Reset(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	// Mark some sequences
	rw.Check(5)
	rw.Check(10)
	rw.Check(15)

	assert.True(t, rw.IsReceived(5))

	// Reset to new base
	rw.Reset(1000)

	// Old sequences should not be received
	assert.False(t, rw.IsReceived(5))
	assert.False(t, rw.IsReceived(10))

	// New base should be set
	assert.Equal(t, uint64(1000), rw.GetWindowBase())

	// Can accept new sequences
	accept, reason := rw.Check(1005)
	assert.True(t, accept)
	assert.Equal(t, "accepted", reason)
}

func TestReplayWindow_BitShiftCorrectness(t *testing.T) {
	// Small window to test bit shifting
	rw := NewReplayWindow(128, 0)

	// Mark every 8th sequence in first 64
	for seq := uint64(0); seq < 64; seq += 8 {
		rw.Check(seq)
	}

	// All marked sequences should be received
	for seq := uint64(0); seq < 64; seq += 8 {
		assert.True(t, rw.IsReceived(seq), "seq %d should be received", seq)
	}

	// Shift window by 32
	rw.AdvanceBase(32)

	// Sequences below 32 should be too old
	accept, reason := rw.Check(0)
	assert.False(t, accept)
	assert.Equal(t, "too_old", reason)

	// Sequences 32-63 that were marked should still be received
	for seq := uint64(32); seq < 64; seq += 8 {
		assert.True(t, rw.IsReceived(seq), "seq %d should still be received", seq)
	}

	// Unmarked sequences in range should not be received
	assert.False(t, rw.IsReceived(33))
	assert.False(t, rw.IsReceived(50))
}

func TestReplayWindow_EdgeCases(t *testing.T) {
	t.Run("window size 64", func(t *testing.T) {
		rw := NewReplayWindow(64, 0)

		// Fill entire window
		for seq := uint64(0); seq < 64; seq++ {
			accept, _ := rw.Check(seq)
			assert.True(t, accept)
		}

		// All should be marked
		for seq := uint64(0); seq < 64; seq++ {
			assert.True(t, rw.IsReceived(seq))
		}

		// Seq 64 should trigger shift
		accept, _ := rw.Check(64)
		assert.True(t, accept)
	})

	t.Run("window size 1", func(t *testing.T) {
		rw := NewReplayWindow(1, 0)

		accept, _ := rw.Check(0)
		assert.True(t, accept)

		// Duplicate
		accept, reason := rw.Check(0)
		assert.False(t, accept)
		assert.Equal(t, "duplicate", reason)

		// Seq 1 shifts window
		accept, _ = rw.Check(1)
		assert.True(t, accept)

		// Seq 0 now too old
		accept, reason = rw.Check(0)
		assert.False(t, accept)
		assert.Equal(t, "too_old", reason)
	})

	t.Run("exactly at boundary", func(t *testing.T) {
		rw := NewReplayWindow(1024, 100)

		// At base
		accept, _ := rw.Check(100)
		assert.True(t, accept)

		// At base + size - 1
		accept, _ = rw.Check(1123)
		assert.True(t, accept)

		// At base + size (triggers shift)
		accept, _ = rw.Check(1124)
		assert.True(t, accept)
	})
}

func TestReplayWindow_OutOfOrderWithinWindow(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	// Accept out of order within window
	sequences := []uint64{50, 10, 100, 25, 75, 5, 200}

	for _, seq := range sequences {
		accept, reason := rw.Check(seq)
		assert.True(t, accept, "seq %d should be accepted", seq)
		assert.Equal(t, "accepted", reason)
	}

	// All should be marked
	for _, seq := range sequences {
		assert.True(t, rw.IsReceived(seq), "seq %d should be received", seq)
	}

	// Duplicates should be rejected
	for _, seq := range sequences {
		accept, reason := rw.Check(seq)
		assert.False(t, accept, "seq %d should be duplicate", seq)
		assert.Equal(t, "duplicate", reason)
	}
}

func TestReplayWindow_ConcurrentAccess(t *testing.T) {
	rw := NewReplayWindow(4096, 0)

	var wg sync.WaitGroup
	numGoroutines := 10
	seqPerGoroutine := 100

	// Concurrent Check calls
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			for j := 0; j < seqPerGoroutine; j++ {
				seq := uint64(offset*seqPerGoroutine + j)
				rw.Check(seq)
			}
		}(i)
	}

	wg.Wait()

	// Verify all sequences marked (no race conditions)
	for i := 0; i < numGoroutines*seqPerGoroutine; i++ {
		assert.True(t, rw.IsReceived(uint64(i)), "seq %d should be received", i)
	}
}

func TestReplayWindow_GetWindowSize(t *testing.T) {
	sizes := []uint32{64, 128, 1024, 2048, 4096}

	for _, size := range sizes {
		rw := NewReplayWindow(size, 0)
		assert.Equal(t, size, rw.GetWindowSize())
	}
}

func TestReplayWindow_AdvanceBaseConcurrent(t *testing.T) {
	rw := NewReplayWindow(1024, 0)

	var wg sync.WaitGroup

	// Concurrent AdvanceBase calls
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			rw.AdvanceBase(uint64(i * 10))
		}
	}()

	// Concurrent Check calls
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			rw.Check(uint64(i))
		}
	}()

	wg.Wait()

	// Should not panic or deadlock
}
