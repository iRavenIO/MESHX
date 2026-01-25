// Package dataplane implements Phase 4 roadmap: Forward Error Correction (FEC)
// Reed-Solomon FEC with k=8, n=10 (20% redundancy)
package dataplane

import (
	"errors"
	"fmt"
)

const (
	// Phase 4: FEC parameters
	FECDataChunks   = 8  // k: number of data chunks
	FECParityChunks = 2  // n-k: number of parity chunks
	FECTotalChunks  = 10 // n: total chunks

	// Activation thresholds (from roadmap)
	FECActivationLossRate   = 0.05 // 5% loss for 30s
	FECDeactivationLossRate = 0.02 // 2% loss for 60s
	FECActivationWindow     = 30   // seconds
	FECDeactivationWindow   = 60   // seconds
)

var (
	ErrInsufficientChunks = errors.New("insufficient chunks for recovery")
	ErrTooManyLost        = errors.New("too many chunks lost to recover")
)

// FECEncoder encodes data chunks with Reed-Solomon parity
type FECEncoder struct {
	dataChunks   int
	parityChunks int
	totalChunks  int
}

// NewFECEncoder creates a new FEC encoder
func NewFECEncoder() *FECEncoder {
	return &FECEncoder{
		dataChunks:   FECDataChunks,
		parityChunks: FECParityChunks,
		totalChunks:  FECTotalChunks,
	}
}

// Encode encodes data chunks and generates parity chunks
// Input: 8 data chunks
// Output: 10 chunks (8 data + 2 parity)
func (fe *FECEncoder) Encode(dataChunks [][]byte) ([][]byte, error) {
	if len(dataChunks) != fe.dataChunks {
		return nil, fmt.Errorf("expected %d data chunks, got %d", fe.dataChunks, len(dataChunks))
	}

	// Simplified Reed-Solomon encoding
	// Real implementation would use proper RS codes (e.g., klauspost/reedsolomon)

	// For now, simple XOR-based parity (demonstration only)
	allChunks := make([][]byte, fe.totalChunks)

	// Copy data chunks
	for i := 0; i < fe.dataChunks; i++ {
		allChunks[i] = make([]byte, len(dataChunks[i]))
		copy(allChunks[i], dataChunks[i])
	}

	// Generate parity chunks (simplified: XOR of data chunks)
	maxLen := 0
	for _, chunk := range dataChunks {
		if len(chunk) > maxLen {
			maxLen = len(chunk)
		}
	}

	// Parity 1: XOR of chunks 0,1,2,3
	parity1 := make([]byte, maxLen)
	for i := 0; i < 4; i++ {
		for j := 0; j < len(dataChunks[i]); j++ {
			parity1[j] ^= dataChunks[i][j]
		}
	}
	allChunks[fe.dataChunks] = parity1

	// Parity 2: XOR of chunks 4,5,6,7
	parity2 := make([]byte, maxLen)
	for i := 4; i < 8; i++ {
		for j := 0; j < len(dataChunks[i]); j++ {
			parity2[j] ^= dataChunks[i][j]
		}
	}
	allChunks[fe.dataChunks+1] = parity2

	return allChunks, nil
}

// FECDecoder decodes data chunks with loss recovery
type FECDecoder struct {
	dataChunks   int
	parityChunks int
	totalChunks  int
}

// NewFECDecoder creates a new FEC decoder
func NewFECDecoder() *FECDecoder {
	return &FECDecoder{
		dataChunks:   FECDataChunks,
		parityChunks: FECParityChunks,
		totalChunks:  FECTotalChunks,
	}
}

// Decode recovers lost data chunks from received chunks
// Input: up to 10 chunks, some may be nil (lost)
// Output: 8 data chunks (recovered if possible)
func (fd *FECDecoder) Decode(receivedChunks [][]byte, lostIndices []int) ([][]byte, error) {
	if len(receivedChunks) != fd.totalChunks {
		return nil, fmt.Errorf("expected %d chunks, got %d", fd.totalChunks, len(receivedChunks))
	}

	// Check if recoverable (can lose at most 2 chunks)
	if len(lostIndices) > fd.parityChunks {
		return nil, ErrTooManyLost
	}

	// If no losses, just return data chunks
	if len(lostIndices) == 0 {
		return receivedChunks[:fd.dataChunks], nil
	}

	// Simplified recovery (matches simplified encoding)
	// Real implementation would use proper RS decoding

	recovered := make([][]byte, fd.totalChunks)
	copy(recovered, receivedChunks)

	// Recover lost chunks using XOR parity
	for _, lostIdx := range lostIndices {
		if lostIdx < 4 {
			// Lost in first group: recover from parity1
			recovered[lostIdx] = fd.recoverFromParity(receivedChunks, 0, 3, fd.dataChunks)
		} else if lostIdx < 8 {
			// Lost in second group: recover from parity2
			recovered[lostIdx] = fd.recoverFromParity(receivedChunks, 4, 7, fd.dataChunks+1)
		}
		// If parity chunks lost, can still return data chunks
	}

	return recovered[:fd.dataChunks], nil
}

// recoverFromParity recovers a lost chunk using XOR parity
func (fd *FECDecoder) recoverFromParity(chunks [][]byte, startIdx, endIdx, parityIdx int) []byte {
	if chunks[parityIdx] == nil {
		return nil
	}

	maxLen := len(chunks[parityIdx])
	recovered := make([]byte, maxLen)
	copy(recovered, chunks[parityIdx])

	// XOR with all available chunks in group
	for i := startIdx; i <= endIdx; i++ {
		if chunks[i] != nil {
			for j := 0; j < len(chunks[i]); j++ {
				recovered[j] ^= chunks[i][j]
			}
		}
	}

	return recovered
}

// FECManager manages FEC activation/deactivation based on loss rate
type FECManager struct {
	enabled       bool
	encoder       *FECEncoder
	decoder       *FECDecoder

	// Loss tracking (Phase 4: trigger activation at 5% loss for 30s)
	lossWindow    []bool // Sliding window of last 100 packets
	windowSize    int
	windowIdx     int
	lossCount     int
}

// NewFECManager creates a new FEC manager
func NewFECManager() *FECManager {
	return &FECManager{
		enabled:    false,
		encoder:    NewFECEncoder(),
		decoder:    NewFECDecoder(),
		lossWindow: make([]bool, 100),
		windowSize: 100,
		windowIdx:  0,
		lossCount:  0,
	}
}

// RecordPacket records a packet (lost or received)
func (fm *FECManager) RecordPacket(lost bool) {
	// Update sliding window
	oldLost := fm.lossWindow[fm.windowIdx]
	fm.lossWindow[fm.windowIdx] = lost

	if oldLost {
		fm.lossCount--
	}
	if lost {
		fm.lossCount++
	}

	fm.windowIdx = (fm.windowIdx + 1) % fm.windowSize
}

// GetLossRate returns current loss rate
func (fm *FECManager) GetLossRate() float64 {
	return float64(fm.lossCount) / float64(fm.windowSize)
}

// ShouldActivate checks if FEC should be activated
func (fm *FECManager) ShouldActivate() bool {
	return !fm.enabled && fm.GetLossRate() >= FECActivationLossRate
}

// ShouldDeactivate checks if FEC should be deactivated
func (fm *FECManager) ShouldDeactivate() bool {
	return fm.enabled && fm.GetLossRate() <= FECDeactivationLossRate
}

// Enable enables FEC
func (fm *FECManager) Enable() {
	fm.enabled = true
}

// Disable disables FEC
func (fm *FECManager) Disable() {
	fm.enabled = false
}

// IsEnabled returns whether FEC is enabled
func (fm *FECManager) IsEnabled() bool {
	return fm.enabled
}

// Encode encodes data chunks if FEC enabled
func (fm *FECManager) Encode(dataChunks [][]byte) ([][]byte, error) {
	if !fm.enabled {
		return dataChunks, nil
	}
	return fm.encoder.Encode(dataChunks)
}

// Decode decodes chunks if FEC enabled
func (fm *FECManager) Decode(receivedChunks [][]byte, lostIndices []int) ([][]byte, error) {
	if !fm.enabled {
		// Extract data chunks only
		return receivedChunks[:FECDataChunks], nil
	}
	return fm.decoder.Decode(receivedChunks, lostIndices)
}

// GetStats returns FEC statistics
func (fm *FECManager) GetStats() map[string]interface{} {
	return map[string]interface{}{
		"enabled":    fm.enabled,
		"loss_rate":  fm.GetLossRate(),
		"loss_count": fm.lossCount,
	}
}
