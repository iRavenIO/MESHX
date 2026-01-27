package normalizer

import (
	"crypto/rand"
	"encoding/binary"
	"math"
)

// PacketSizer determines packet sizes for normalization
type PacketSizer struct {
	cfg    Config
	rng    *secureRand
	lastOp sizeOperation
}

type sizeOperation int

const (
	opSmall sizeOperation = iota
	opMedium
)

// NewPacketSizer creates a new packet sizer
func NewPacketSizer(cfg Config) *PacketSizer {
	return &PacketSizer{
		cfg: cfg,
		rng: newSecureRand(),
	}
}

// NextPacketSize returns the next packet size for a chunk
// Takes into account:
// - Remaining bytes in chunk
// - Configured distribution
// - Previous operation (avoid repetition)
func (ps *PacketSizer) NextPacketSize(bytesRemaining int) int {
	if bytesRemaining <= 0 {
		return 0
	}

	// Determine if small or medium packet
	var targetSize int
	var op sizeOperation

	// Use probability to choose size category
	if ps.rng.Float64() < ps.cfg.SmallPacketRatio {
		targetSize = ps.logNormal(
			ps.cfg.SmallPacketMean,
			ps.cfg.SmallPacketStdDev,
			100,  // min
			1400, // max (below MTU)
		)
		op = opSmall
	} else {
		targetSize = ps.logNormal(
			ps.cfg.MediumPacketMean,
			ps.cfg.MediumPacketStdDev,
			400,  // min
			1400, // max
		)
		op = opMedium
	}

	// Avoid same operation twice in a row (add variability)
	if op == ps.lastOp {
		// Add small random perturbation
		perturbation := int(float64(targetSize) * 0.1 * (ps.rng.Float64() - 0.5))
		targetSize += perturbation
	}
	ps.lastOp = op

	// Ensure minimum size (avoid too-small packets)
	if targetSize < 100 {
		targetSize = 100
	}

	// Ensure we don't exceed MTU
	if targetSize > 1400 {
		targetSize = 1400
	}

	// Clamp to remaining bytes (must be last to respect actual limit)
	if targetSize > bytesRemaining {
		targetSize = bytesRemaining
	}

	return targetSize
}

// logNormal returns a random value from log-normal distribution
// This matches real HTTPS packet size distributions
func (ps *PacketSizer) logNormal(mean, stddev, min, max int) int {
	// Compute mu and sigma for log-normal distribution
	meanF := float64(mean)
	variance := float64(stddev * stddev)

	mu := math.Log(meanF*meanF / math.Sqrt(variance+meanF*meanF))
	sigma := math.Sqrt(math.Log(variance/(meanF*meanF) + 1))

	// Generate standard normal value
	normalValue := ps.rng.NormFloat64()

	// Transform to log-normal
	value := math.Exp(mu + sigma*normalValue)

	// Clamp to range
	result := int(value)
	if result < min {
		result = min
	}
	if result > max {
		result = max
	}

	return result
}

// FragmentPayload splits payload into normalized chunks
// Returns slice of chunk sizes that sum to len(payload)
func (ps *PacketSizer) FragmentPayload(payloadSize int) []int {
	if payloadSize <= 0 {
		return nil
	}

	fragments := make([]int, 0, 8) // Pre-allocate reasonable size
	remaining := payloadSize

	for remaining > 0 {
		chunkSize := ps.NextPacketSize(remaining)
		fragments = append(fragments, chunkSize)
		remaining -= chunkSize
	}

	return fragments
}

// secureRand provides cryptographically secure randomness
type secureRand struct {
	buffer [8192]byte // Buffer for batch reading
	pos    int        // Current position in buffer
}

func newSecureRand() *secureRand {
	sr := &secureRand{}
	sr.pos = len(sr.buffer) // Force initial fill
	return sr
}

func (sr *secureRand) refill() {
	rand.Read(sr.buffer[:])
	sr.pos = 0
}

func (sr *secureRand) Uint64() uint64 {
	if sr.pos+8 > len(sr.buffer) {
		sr.refill()
	}
	v := binary.LittleEndian.Uint64(sr.buffer[sr.pos:])
	sr.pos += 8
	return v
}

func (sr *secureRand) Float64() float64 {
	// Convert uint64 to float64 in [0, 1)
	return float64(sr.Uint64()>>11) / (1 << 53)
}

func (sr *secureRand) NormFloat64() float64 {
	// Box-Muller transform for normal distribution
	u1 := sr.Float64()
	u2 := sr.Float64()

	// Avoid log(0)
	if u1 < 1e-10 {
		u1 = 1e-10
	}

	z := math.Sqrt(-2*math.Log(u1)) * math.Cos(2*math.Pi*u2)
	return z
}

func (sr *secureRand) Int63n(n int64) int64 {
	if n <= 0 {
		// Phase 5.6 Sprint 3: No panics in production - return safe fallback
		return 0
	}
	return int64(sr.Uint64() % uint64(n))
}

func (sr *secureRand) Intn(n int) int {
	if n <= 0 {
		// Phase 5.6 Sprint 3: No panics in production - return safe fallback
		return 0
	}
	return int(sr.Int63n(int64(n)))
}
