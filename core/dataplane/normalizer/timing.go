package normalizer

import (
	"time"
)

// BurstController manages burst-based sending patterns
type BurstController struct {
	cfg Config
	rng *secureRand

	// Burst state
	currentBurstSize int
	currentBurstUsed int
	lastBurstEnd     time.Time
	burstCount       int64
}

// NewBurstController creates a new burst controller
func NewBurstController(cfg Config) *BurstController {
	return &BurstController{
		cfg: cfg,
		rng: newSecureRand(),
		// Initialize lastBurstEnd to far past so first burst can start immediately
		lastBurstEnd: time.Now().Add(-cfg.MinBurstInterval),
	}
}

// StartBurst begins a new burst and returns its size
func (bc *BurstController) StartBurst() int {
	// Generate burst size with variance
	variance := float64(bc.cfg.MaxBurstSize) * bc.cfg.BurstSizeVariance
	jitter := variance * (bc.rng.Float64()*2 - 1) // ±variance

	burstSize := int(float64(bc.cfg.MaxBurstSize) + jitter)

	// Clamp to reasonable range
	minBurst := bc.cfg.MaxBurstSize / 2
	if burstSize < minBurst {
		burstSize = minBurst
	}

	bc.currentBurstSize = burstSize
	bc.currentBurstUsed = 0
	bc.burstCount++

	return burstSize
}

// CanSend checks if we can send more data in current burst
// Returns: (canSend, bytesAvailable, waitDuration)
func (bc *BurstController) CanSend(bytesWanted int) (bool, int, time.Duration) {
	// Check if we need to wait between bursts
	elapsed := time.Since(bc.lastBurstEnd)
	if elapsed < bc.cfg.MinBurstInterval {
		return false, 0, bc.cfg.MinBurstInterval - elapsed
	}

	// Start new burst if needed
	if bc.currentBurstUsed >= bc.currentBurstSize {
		bc.StartBurst()
	}

	// Calculate available space in current burst
	available := bc.currentBurstSize - bc.currentBurstUsed

	if available <= 0 {
		// Burst exhausted, need new one
		bc.lastBurstEnd = time.Now()
		return false, 0, bc.cfg.MinBurstInterval
	}

	// Limit to available space
	if bytesWanted > available {
		bytesWanted = available
	}

	return true, bytesWanted, 0
}

// RecordSent records bytes sent in current burst
func (bc *BurstController) RecordSent(bytes int) {
	bc.currentBurstUsed += bytes

	// If burst exhausted, mark end time
	if bc.currentBurstUsed >= bc.currentBurstSize {
		bc.lastBurstEnd = time.Now()
	}
}

// PacketPacer manages inter-packet timing
type PacketPacer struct {
	cfg      Config
	rng      *secureRand
	lastSent time.Time
	sendCount int64
}

// NewPacketPacer creates a new packet pacer
func NewPacketPacer(cfg Config) *PacketPacer {
	return &PacketPacer{
		cfg:      cfg,
		rng:      newSecureRand(),
		lastSent: time.Now(),
	}
}

// WaitBeforeSend returns duration to wait before sending next packet
func (pp *PacketPacer) WaitBeforeSend() time.Duration {
	pp.sendCount++

	// Randomly insert idle gaps (human-like pauses)
	if pp.rng.Float64() < pp.cfg.IdleInsertionRate {
		return pp.randomIdleGap()
	}

	// Normal inter-packet delay with jitter
	minDelay := pp.cfg.MinInterPacketDelay
	maxDelay := pp.cfg.MaxInterPacketDelay

	// Random delay in range
	delayRange := maxDelay - minDelay
	randomDelay := time.Duration(pp.rng.Int63n(int64(delayRange)))

	return minDelay + randomDelay
}

// randomIdleGap returns a random idle duration (human pause)
func (pp *PacketPacer) randomIdleGap() time.Duration {
	minIdle := pp.cfg.IdleMinDuration
	maxIdle := pp.cfg.IdleMaxDuration

	idleRange := maxIdle - minIdle
	randomIdle := time.Duration(pp.rng.Int63n(int64(idleRange)))

	return minIdle + randomIdle
}

// RecordSent updates last send time
func (pp *PacketPacer) RecordSent() {
	pp.lastSent = time.Now()
}

// TimeSinceLastSend returns time since last packet sent
func (pp *PacketPacer) TimeSinceLastSend() time.Duration {
	return time.Since(pp.lastSent)
}

// RateLimiter enforces maximum throughput
type RateLimiter struct {
	maxBytesPerSec int
	tokenBucket    int
	lastRefill     time.Time
}

// NewRateLimiter creates a new rate limiter
func NewRateLimiter(maxBytesPerSec int) *RateLimiter {
	return &RateLimiter{
		maxBytesPerSec: maxBytesPerSec,
		tokenBucket:    maxBytesPerSec, // Start with full bucket
		lastRefill:     time.Now(),
	}
}

// CanSend checks if we can send bytes respecting rate limit
// Returns: (canSend, bytesAllowed, waitDuration)
func (rl *RateLimiter) CanSend(bytesWanted int) (bool, int, time.Duration) {
	if rl.maxBytesPerSec == 0 {
		// No rate limit
		return true, bytesWanted, 0
	}

	// Refill token bucket based on elapsed time
	now := time.Now()
	elapsed := now.Sub(rl.lastRefill)
	tokensToAdd := int(elapsed.Seconds() * float64(rl.maxBytesPerSec))

	if tokensToAdd > 0 {
		rl.tokenBucket += tokensToAdd
		rl.lastRefill = now

		// Cap at max rate
		if rl.tokenBucket > rl.maxBytesPerSec {
			rl.tokenBucket = rl.maxBytesPerSec
		}
	}

	// Check if we have tokens
	if rl.tokenBucket <= 0 {
		// Need to wait
		waitTime := time.Second / time.Duration(rl.maxBytesPerSec)
		return false, 0, waitTime
	}

	// Limit to available tokens
	allowed := bytesWanted
	if allowed > rl.tokenBucket {
		allowed = rl.tokenBucket
	}

	return true, allowed, 0
}

// RecordSent deducts tokens from bucket
func (rl *RateLimiter) RecordSent(bytes int) {
	rl.tokenBucket -= bytes
	if rl.tokenBucket < 0 {
		rl.tokenBucket = 0
	}
}
