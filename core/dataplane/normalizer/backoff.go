package normalizer

import (
	"time"
)

// FailureType categorizes connection failures
type FailureType int

const (
	FailureNone FailureType = iota
	FailureTimeout
	FailureRST
	FailureHandshake
	FailureCurtain    // 16KB curtain hit
	FailureThrottled  // Port/bandwidth throttling
	FailureUnknown
)

// BackoffPolicy manages retry delays and silence periods
type BackoffPolicy struct {
	cfg           Config
	rng           *secureRand
	attemptCount  int
	lastAttempt   time.Time
	silenceUntil  time.Time
	lastFailure   FailureType
	failureCount  map[FailureType]int
}

// NewBackoffPolicy creates a new backoff policy
func NewBackoffPolicy(cfg Config) *BackoffPolicy {
	return &BackoffPolicy{
		cfg:          cfg,
		rng:          newSecureRand(),
		failureCount: make(map[FailureType]int),
	}
}

// ShouldRetry determines if retry is allowed and when
// Returns: (canRetry, waitDuration)
func (bp *BackoffPolicy) ShouldRetry(now time.Time) (bool, time.Duration) {
	if !bp.cfg.EnableSilence {
		// Silence disabled, always allow retry after backoff
		return bp.shouldRetrySimple(now)
	}

	// Check if in silence period
	if now.Before(bp.silenceUntil) {
		return false, bp.silenceUntil.Sub(now)
	}

	// Check backoff
	backoff := bp.computeBackoff()
	elapsed := now.Sub(bp.lastAttempt)

	if elapsed < backoff {
		return false, backoff - elapsed
	}

	return true, 0
}

// RecordAttempt records a connection attempt
func (bp *BackoffPolicy) RecordAttempt(now time.Time, success bool, failureType FailureType) {
	bp.lastAttempt = now

	if success {
		// Reset on success
		bp.attemptCount = 0
		bp.lastFailure = FailureNone
		bp.silenceUntil = time.Time{}
		return
	}

	// Record failure
	bp.attemptCount++
	bp.lastFailure = failureType
	bp.failureCount[failureType]++

	// Determine if silence needed
	if bp.shouldEnterSilence(failureType) {
		silenceDuration := bp.computeSilenceDuration(failureType)
		bp.silenceUntil = now.Add(silenceDuration)
	}
}

// shouldRetrySimple is simple exponential backoff without silence
func (bp *BackoffPolicy) shouldRetrySimple(now time.Time) (bool, time.Duration) {
	backoff := bp.computeBackoff()
	elapsed := now.Sub(bp.lastAttempt)

	if elapsed < backoff {
		return false, backoff - elapsed
	}

	return true, 0
}

// computeBackoff calculates exponential backoff with jitter
func (bp *BackoffPolicy) computeBackoff() time.Duration {
	// Exponential: initial * (multiplier ^ attempts)
	base := float64(bp.cfg.InitialBackoff)
	multiplier := bp.cfg.BackoffMultiplier

	backoff := base
	for i := 0; i < bp.attemptCount; i++ {
		backoff *= multiplier
	}

	// Cap at maximum
	if time.Duration(backoff) > bp.cfg.MaxBackoff {
		backoff = float64(bp.cfg.MaxBackoff)
	}

	// Add jitter: ±25% randomness
	jitter := backoff * 0.25 * (bp.rng.Float64()*2 - 1)
	backoff += jitter

	// Ensure minimum
	if backoff < float64(bp.cfg.InitialBackoff) {
		backoff = float64(bp.cfg.InitialBackoff)
	}

	return time.Duration(backoff)
}

// shouldEnterSilence determines if silence is warranted
func (bp *BackoffPolicy) shouldEnterSilence(failureType FailureType) bool {
	switch failureType {
	case FailureCurtain:
		// Always enter silence for curtain detection
		return true
	case FailureHandshake:
		// Handshake failures suggest active probing
		return true
	case FailureRST:
		// Multiple RSTs = suspicious
		return bp.failureCount[FailureRST] >= 3
	case FailureThrottled:
		// Throttling after 5 attempts
		return bp.failureCount[FailureThrottled] >= 5
	default:
		return false
	}
}

// computeSilenceDuration calculates how long to stay silent
func (bp *BackoffPolicy) computeSilenceDuration(failureType FailureType) time.Duration {
	var baseSilence time.Duration

	switch failureType {
	case FailureCurtain:
		baseSilence = bp.cfg.SilenceAfterCurtain
	case FailureHandshake:
		baseSilence = bp.cfg.SilenceAfterHandshake
	case FailureRST:
		baseSilence = bp.cfg.SilenceAfterRST
	case FailureThrottled:
		// Progressive silence for throttling
		baseSilence = time.Duration(bp.failureCount[FailureThrottled]) * time.Minute
		if baseSilence > 10*time.Minute {
			baseSilence = 10 * time.Minute
		}
	default:
		baseSilence = bp.cfg.InitialBackoff
	}

	// Add jitter to silence (avoid synchronized behavior)
	jitter := float64(baseSilence) * bp.cfg.SilenceJitter * (bp.rng.Float64()*2 - 1)
	silence := time.Duration(float64(baseSilence) + jitter)

	// Ensure non-negative
	if silence < 0 {
		silence = baseSilence
	}

	return silence
}

// GetAttemptCount returns current attempt counter
func (bp *BackoffPolicy) GetAttemptCount() int {
	return bp.attemptCount
}

// GetFailureCount returns count for specific failure type
func (bp *BackoffPolicy) GetFailureCount(ft FailureType) int {
	return bp.failureCount[ft]
}

// IsSilent returns true if currently in silence period
func (bp *BackoffPolicy) IsSilent(now time.Time) bool {
	return now.Before(bp.silenceUntil)
}

// GetSilenceRemaining returns remaining silence duration
func (bp *BackoffPolicy) GetSilenceRemaining(now time.Time) time.Duration {
	if !bp.IsSilent(now) {
		return 0
	}
	return bp.silenceUntil.Sub(now)
}

// Reset resets backoff state (call after long success period)
func (bp *BackoffPolicy) Reset() {
	bp.attemptCount = 0
	bp.lastFailure = FailureNone
	bp.silenceUntil = time.Time{}
	bp.failureCount = make(map[FailureType]int)
}
