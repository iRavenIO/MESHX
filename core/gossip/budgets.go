package gossip

import (
	"sync"
	"time"
)

// BudgetConfig defines gossip rate limit configuration
type BudgetConfig struct {
	PerNeighborBytesPerSec int `yaml:"per_neighbor_bytes_per_sec"`
	GlobalBytesPerSec      int `yaml:"global_bytes_per_sec"`
}

// DefaultBudgetConfig returns default budget values
func DefaultBudgetConfig() BudgetConfig {
	return BudgetConfig{
		PerNeighborBytesPerSec: 100_000,   // 100 KB/s per neighbor
		GlobalBytesPerSec:      1_000_000, // 1 MB/s global
	}
}

// BudgetEnforcer enforces both per-neighbor and global gossip budgets
type BudgetEnforcer struct {
	mu                     sync.Mutex
	config                 BudgetConfig
	perNeighborBuckets     map[string]*TokenBucket // neighborID -> bucket
	globalBucket           *TokenBucket

	// Metrics
	bytesSentTotal         uint64
	droppedTotal           map[Priority]uint64
	budgetThrottlesTotal   uint64
}

// Priority defines gossip message priority
type Priority int

const (
	P0 Priority = iota // Highest (control plane)
	P1                 // Medium (topology)
	P2                 // Lowest (data)
)

// NewBudgetEnforcer creates a new budget enforcer
func NewBudgetEnforcer(config BudgetConfig) *BudgetEnforcer {
	return &BudgetEnforcer{
		config:             config,
		perNeighborBuckets: make(map[string]*TokenBucket),
		globalBucket:       NewTokenBucket(config.GlobalBytesPerSec, config.GlobalBytesPerSec),
		droppedTotal:       make(map[Priority]uint64),
	}
}

// CanSend checks if message can be sent to neighbor (both budgets)
func (be *BudgetEnforcer) CanSend(neighborID string, msgSize int, priority Priority) bool {
	be.mu.Lock()
	defer be.mu.Unlock()

	// P0 messages MUST NOT be dropped due to budgets if possible
	// Check budgets but allow P0 to bypass if critical

	// Check per-neighbor budget
	neighborBucket := be.getOrCreateNeighborBucket(neighborID)
	if !neighborBucket.Allow(msgSize) {
		if priority != P0 {
			be.droppedTotal[priority]++
			be.budgetThrottlesTotal++
			return false
		}
		// P0: allow but record throttle
		be.budgetThrottlesTotal++
	}

	// Check global budget
	if !be.globalBucket.Allow(msgSize) {
		if priority != P0 {
			be.droppedTotal[priority]++
			be.budgetThrottlesTotal++
			return false
		}
		// P0: allow but record throttle
		be.budgetThrottlesTotal++
	}

	// Both budgets OK or P0 bypass
	be.bytesSentTotal += uint64(msgSize)
	return true
}

// RecordSent records a sent message (updates metrics)
func (be *BudgetEnforcer) RecordSent(msgSize int) {
	be.mu.Lock()
	defer be.mu.Unlock()
	be.bytesSentTotal += uint64(msgSize)
}

// RecordDropped records a dropped message due to priority
func (be *BudgetEnforcer) RecordDropped(priority Priority) {
	be.mu.Lock()
	defer be.mu.Unlock()
	be.droppedTotal[priority]++
}

// GetMetrics returns current metrics
func (be *BudgetEnforcer) GetMetrics() BudgetMetrics {
	be.mu.Lock()
	defer be.mu.Unlock()

	return BudgetMetrics{
		BytesSentTotal:       be.bytesSentTotal,
		DroppedP0:            be.droppedTotal[P0],
		DroppedP1:            be.droppedTotal[P1],
		DroppedP2:            be.droppedTotal[P2],
		BudgetThrottlesTotal: be.budgetThrottlesTotal,
	}
}

// getOrCreateNeighborBucket creates or retrieves neighbor bucket
func (be *BudgetEnforcer) getOrCreateNeighborBucket(neighborID string) *TokenBucket {
	bucket, ok := be.perNeighborBuckets[neighborID]
	if !ok {
		bucket = NewTokenBucket(
			be.config.PerNeighborBytesPerSec,
			be.config.PerNeighborBytesPerSec,
		)
		be.perNeighborBuckets[neighborID] = bucket
	}
	return bucket
}

// BudgetMetrics contains gossip budget metrics
type BudgetMetrics struct {
	BytesSentTotal       uint64
	DroppedP0            uint64
	DroppedP1            uint64
	DroppedP2            uint64
	BudgetThrottlesTotal uint64
}

// TokenBucket implements a token bucket rate limiter
type TokenBucket struct {
	mu         sync.Mutex
	capacity   int
	tokens     int
	refillRate int       // tokens per second
	lastRefill time.Time
}

// NewTokenBucket creates a new token bucket
func NewTokenBucket(capacity, refillRate int) *TokenBucket {
	return &TokenBucket{
		capacity:   capacity,
		tokens:     capacity,
		refillRate: refillRate,
		lastRefill: time.Now(),
	}
}

// Allow checks if n tokens can be consumed
func (tb *TokenBucket) Allow(n int) bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	tb.refill()

	if tb.tokens >= n {
		tb.tokens -= n
		return true
	}

	return false
}

// refill adds tokens based on elapsed time
func (tb *TokenBucket) refill() {
	now := time.Now()
	elapsed := now.Sub(tb.lastRefill)
	tb.lastRefill = now

	tokensToAdd := int(elapsed.Seconds() * float64(tb.refillRate))
	tb.tokens += tokensToAdd

	if tb.tokens > tb.capacity {
		tb.tokens = tb.capacity
	}
}
