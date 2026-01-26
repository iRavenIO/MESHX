package dataplane

import "time"

// ReceiverConfig defines receiver-side configuration
type ReceiverConfig struct {
	// Buffer limits
	MaxBufferedChunks uint32 // Max chunks buffered (default: 2048)
	MaxBufferedBytes  uint64 // Max bytes buffered (default: 8 MiB)
	MaxReorderWindow  uint64 // Max seq distance for acceptance (default: 10000)

	// Replay protection
	ReplayWindowSize uint32 // Sliding window size (default: 1024)

	// ACK/SACK
	SackMaxRanges uint32 // Max SACK ranges (default: 4)

	// Delayed ACK
	DelayedAckTimeout time.Duration // ACK timeout (default: 25ms)
	DelayedAckRatio   uint32        // ACK every N chunks when in-order (default: 2)

	// Immediate ACK triggers
	AckImmediateOnGap            bool // ACK on gap detection (default: true)
	AckImmediateOnRetransmit     bool // ACK on retransmit flag (default: true)
	AckImmediateOnBufferPressure bool // ACK on buffer >80% (default: true)
	BufferPressureThreshold      float64 // Buffer pressure threshold (default: 0.8)
}

// DefaultReceiverConfig returns default receiver configuration
func DefaultReceiverConfig() ReceiverConfig {
	return ReceiverConfig{
		MaxBufferedChunks:            2048,
		MaxBufferedBytes:             8 * 1024 * 1024, // 8 MiB
		MaxReorderWindow:             10000,
		ReplayWindowSize:             1024,
		SackMaxRanges:                4,
		DelayedAckTimeout:            25 * time.Millisecond,
		DelayedAckRatio:              2,
		AckImmediateOnGap:            true,
		AckImmediateOnRetransmit:     true,
		AckImmediateOnBufferPressure: true,
		BufferPressureThreshold:      0.8,
	}
}

// Validate checks if configuration is valid
func (c *ReceiverConfig) Validate() error {
	if c.MaxBufferedChunks == 0 {
		return ErrInvalidConfig
	}
	if c.MaxBufferedBytes == 0 {
		return ErrInvalidConfig
	}
	if c.MaxReorderWindow == 0 {
		return ErrInvalidConfig
	}
	if c.ReplayWindowSize == 0 {
		return ErrInvalidConfig
	}
	if c.SackMaxRanges == 0 || c.SackMaxRanges > 10 {
		return ErrInvalidConfig
	}
	if c.DelayedAckTimeout == 0 {
		return ErrInvalidConfig
	}
	if c.DelayedAckRatio == 0 {
		return ErrInvalidConfig
	}
	return nil
}
