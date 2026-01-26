package cc

import (
	"sync"
	"time"
)

// Pacer implements token bucket pacing for rate limiting
type Pacer struct {
	rate float64 // bytes/sec

	// Token bucket
	tokens      float64
	maxTokens   float64
	lastRefill  time.Time
	minInterval time.Duration // Minimum interval between sends

	mu sync.Mutex
}

// NewPacer creates a new pacer with given rate (bytes/sec)
func NewPacer(rate float64) *Pacer {
	maxTokens := rate * 0.1 // Allow 100ms burst
	if maxTokens < 14000 {
		maxTokens = 14000 // At least 10 chunks
	}

	return &Pacer{
		rate:        rate,
		tokens:      maxTokens,
		maxTokens:   maxTokens,
		lastRefill:  time.Now(),
		minInterval: time.Microsecond * 100, // Min 100μs between sends
	}
}

// TryConsume attempts to consume tokens for sending bytes
// Returns true if tokens available, false if rate limited
func (p *Pacer) TryConsume(bytes uint32, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	// Refill tokens based on elapsed time
	p.refillTokens(now)

	// Check if enough tokens available
	if p.tokens >= float64(bytes) {
		p.tokens -= float64(bytes)
		return true
	}

	return false
}

// ConsumeBlocking waits until tokens are available
// Returns delay duration (0 if immediate, >0 if had to wait)
func (p *Pacer) ConsumeBlocking(bytes uint32) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := time.Now()
	p.refillTokens(now)

	// If tokens available, consume immediately
	if p.tokens >= float64(bytes) {
		p.tokens -= float64(bytes)
		return 0
	}

	// Compute how long to wait
	tokensNeeded := float64(bytes) - p.tokens
	delaySeconds := tokensNeeded / p.rate
	delay := time.Duration(delaySeconds * 1e9) // Convert to nanoseconds

	// Cap delay to reasonable maximum (1 second)
	if delay > time.Second {
		delay = time.Second
	}

	return delay
}

// refillTokens adds tokens based on elapsed time (must be called with lock held)
func (p *Pacer) refillTokens(now time.Time) {
	elapsed := now.Sub(p.lastRefill)
	if elapsed <= 0 {
		return
	}

	// Add tokens: rate * time_seconds
	tokensToAdd := p.rate * elapsed.Seconds()
	p.tokens += tokensToAdd

	// Cap at max tokens (burst limit)
	if p.tokens > p.maxTokens {
		p.tokens = p.maxTokens
	}

	p.lastRefill = now
}

// SetRate updates the pacing rate
func (p *Pacer) SetRate(rate float64) {
	p.mu.Lock()
	defer p.mu.Unlock()

	// Refill tokens with old rate first
	now := time.Now()
	p.refillTokens(now)

	// Update rate and max tokens
	p.rate = rate
	p.maxTokens = rate * 0.1 // 100ms burst
	if p.maxTokens < 14000 {
		p.maxTokens = 14000
	}

	// Cap current tokens if necessary
	if p.tokens > p.maxTokens {
		p.tokens = p.maxTokens
	}
}

// GetRate returns current pacing rate (bytes/sec)
func (p *Pacer) GetRate() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.rate
}

// GetTokens returns current token count (for debugging)
func (p *Pacer) GetTokens() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()

	// Refill first to get current value
	now := time.Now()
	p.refillTokens(now)

	return p.tokens
}

// Reset resets the pacer state
func (p *Pacer) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.tokens = p.maxTokens
	p.lastRefill = time.Now()
}
