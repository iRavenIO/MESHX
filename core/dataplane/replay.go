package dataplane

import "sync"

// ReplayWindow provides replay protection with a sliding bitmap
type ReplayWindow struct {
	windowBase uint64   // Base of the sliding window
	windowSize uint32   // Size of the window
	bitmap     []uint64 // Bitmap for received sequences (64-bit words)

	mu sync.Mutex
}

// NewReplayWindow creates a new replay window
func NewReplayWindow(windowSize uint32, initialSeq uint64) *ReplayWindow {
	// Calculate number of uint64 words needed
	numWords := (windowSize + 63) / 64

	return &ReplayWindow{
		windowBase: initialSeq,
		windowSize: windowSize,
		bitmap:     make([]uint64, numWords),
	}
}

// Check returns true if sequence should be accepted
// Returns (accept bool, reason string)
func (rw *ReplayWindow) Check(seq uint64) (bool, string) {
	rw.mu.Lock()
	defer rw.mu.Unlock()

	// Too old (below window)
	if seq < rw.windowBase {
		return false, "too_old"
	}

	// Too far in future (beyond window)
	if seq >= rw.windowBase+uint64(rw.windowSize) {
		// Advance window if needed
		rw.advanceWindow(seq)
	}

	// Check if already received
	offset := seq - rw.windowBase
	if offset >= uint64(rw.windowSize) {
		// Still too far after advance - should not happen with proper window size
		return false, "out_of_window"
	}

	wordIdx := offset / 64
	bitIdx := offset % 64

	if rw.bitmap[wordIdx]&(1<<bitIdx) != 0 {
		return false, "duplicate"
	}

	// Mark as received
	rw.bitmap[wordIdx] |= (1 << bitIdx)

	return true, "accepted"
}

// MarkReceived marks a sequence as received (used when Check passes)
// Note: Check already marks, so this is for explicit marking if needed
func (rw *ReplayWindow) MarkReceived(seq uint64) {
	rw.mu.Lock()
	defer rw.mu.Unlock()

	if seq < rw.windowBase || seq >= rw.windowBase+uint64(rw.windowSize) {
		return
	}

	offset := seq - rw.windowBase
	wordIdx := offset / 64
	bitIdx := offset % 64

	rw.bitmap[wordIdx] |= (1 << bitIdx)
}

// AdvanceBase advances the window base to newBase
// Used when nextExpected advances significantly
func (rw *ReplayWindow) AdvanceBase(newBase uint64) {
	rw.mu.Lock()
	defer rw.mu.Unlock()

	if newBase <= rw.windowBase {
		return
	}

	rw.advanceWindow(newBase)
}

// advanceWindow shifts the window forward
// Must be called with lock held
func (rw *ReplayWindow) advanceWindow(newSeq uint64) {
	if newSeq <= rw.windowBase {
		return
	}

	shift := newSeq - rw.windowBase

	// If shift is larger than window, clear everything
	if shift >= uint64(rw.windowSize) {
		for i := range rw.bitmap {
			rw.bitmap[i] = 0
		}
		rw.windowBase = newSeq
		return
	}

	// Shift bitmap
	shiftWords := shift / 64
	shiftBits := shift % 64

	if shiftWords > 0 {
		// Shift by whole words
		copy(rw.bitmap, rw.bitmap[shiftWords:])
		// Clear shifted-in words
		for i := len(rw.bitmap) - int(shiftWords); i < len(rw.bitmap); i++ {
			rw.bitmap[i] = 0
		}
	}

	if shiftBits > 0 {
		// Shift by remaining bits
		carry := uint64(0)
		for i := range rw.bitmap {
			newCarry := rw.bitmap[i] << (64 - shiftBits)
			rw.bitmap[i] = (rw.bitmap[i] >> shiftBits) | carry
			carry = newCarry
		}
	}

	rw.windowBase += shift
}

// GetWindowBase returns the current window base
func (rw *ReplayWindow) GetWindowBase() uint64 {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	return rw.windowBase
}

// GetWindowSize returns the window size
func (rw *ReplayWindow) GetWindowSize() uint32 {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	return rw.windowSize
}

// IsReceived returns true if a sequence has been marked as received
func (rw *ReplayWindow) IsReceived(seq uint64) bool {
	rw.mu.Lock()
	defer rw.mu.Unlock()

	if seq < rw.windowBase || seq >= rw.windowBase+uint64(rw.windowSize) {
		return false
	}

	offset := seq - rw.windowBase
	wordIdx := offset / 64
	bitIdx := offset % 64

	return rw.bitmap[wordIdx]&(1<<bitIdx) != 0
}

// Reset clears the replay window
func (rw *ReplayWindow) Reset(newBase uint64) {
	rw.mu.Lock()
	defer rw.mu.Unlock()

	for i := range rw.bitmap {
		rw.bitmap[i] = 0
	}
	rw.windowBase = newBase
}
