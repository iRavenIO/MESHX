package node

import (
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/metrics"
	"go.uber.org/zap"
)

// SuggestionCache stores peer suggestions with bounded size, TTL, and rate limiting.
//
// Security Properties:
// - Bounded size prevents memory exhaustion
// - TTL prevents stale suggestions
// - Per-source limits prevent spam from single peer
// - Request rate limiting prevents amplification
//
// This cache stores UNTRUSTED hints. All entries must be verified before use.
type SuggestionCache struct {
	mu sync.RWMutex

	suggestions map[gossip.NodeID]*PeerSuggestion // Cached suggestions
	maxSize     int                               // Hard limit on total suggestions
	ttl         time.Duration                     // Suggestion lifetime

	// Per-source tracking
	sourceQuality map[gossip.NodeID]*SuggestionQuality // Track suggestion quality per peer
	sourceCount   map[gossip.NodeID]int                // Count suggestions per source
	maxPerSource  int                                  // Max suggestions from one peer

	// Rate limiting
	requestLimiter *RateLimiter // Limit suggestion requests per peer
	maxRequestRate int          // Max requests per peer per minute

	logger *zap.Logger
}

// NewSuggestionCache creates a new suggestion cache.
//
// Parameters:
// - maxSize: Maximum total suggestions (default: 200)
// - ttl: Suggestion lifetime (default: 1 hour)
// - maxPerSource: Max suggestions from one peer (default: 10)
// - maxRequestRate: Max requests per peer per minute (default: 5)
func NewSuggestionCache(maxSize int, ttl time.Duration, maxPerSource int, maxRequestRate int, logger *zap.Logger) *SuggestionCache {
	if maxSize <= 0 {
		maxSize = 200
	}
	if ttl <= 0 {
		ttl = 1 * time.Hour
	}
	if maxPerSource <= 0 {
		maxPerSource = 10
	}
	if maxRequestRate <= 0 {
		maxRequestRate = 5
	}

	return &SuggestionCache{
		suggestions:    make(map[gossip.NodeID]*PeerSuggestion),
		maxSize:        maxSize,
		ttl:            ttl,
		sourceQuality:  make(map[gossip.NodeID]*SuggestionQuality),
		sourceCount:    make(map[gossip.NodeID]int),
		maxPerSource:   maxPerSource,
		requestLimiter: NewRateLimiter(maxRequestRate, 1*time.Minute),
		maxRequestRate: maxRequestRate,
		logger:         logger,
	}
}

// Add adds a suggestion to the cache.
// Returns error if cache is full and suggestion cannot be added.
func (sc *SuggestionCache) Add(suggestion *PeerSuggestion) error {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	now := time.Now()

	// Validate suggestion
	if !suggestion.IsValid(now) {
		sc.logger.Debug("Rejected invalid suggestion",
			zap.String("peer_id", formatNodeID(suggestion.PeerID)),
			zap.String("reason", "validation_failed"))

		// METRIC: Suggestion rejected (invalid)
		metrics.SuggestionCacheOperation("reject_invalid")

		return nil // Silent rejection
	}

	// Check if source is penalized
	quality, exists := sc.sourceQuality[suggestion.SuggestedBy]
	if exists && quality.IsPenalized(now) {
		sc.logger.Debug("Rejected suggestion from penalized source",
			zap.String("source", formatNodeID(suggestion.SuggestedBy)),
			zap.Float64("quality_score", quality.Score()))

		// METRIC: Suggestion rejected (rate limit / quality)
		metrics.SuggestionCacheOperation("reject_rate_limit")

		return nil // Silent rejection
	}

	// Check per-source limit
	sourceCount := sc.sourceCount[suggestion.SuggestedBy]
	if sourceCount >= sc.maxPerSource {
		sc.logger.Debug("Rejected suggestion: source limit reached",
			zap.String("source", formatNodeID(suggestion.SuggestedBy)),
			zap.Int("count", sourceCount),
			zap.Int("limit", sc.maxPerSource))

		// METRIC: Suggestion rejected (rate limit)
		metrics.SuggestionCacheOperation("reject_rate_limit")

		return nil // Silent rejection
	}

	// Check if already cached
	if existing, exists := sc.suggestions[suggestion.PeerID]; exists {
		// Update if newer
		if suggestion.SuggestedAt.After(existing.SuggestedAt) {
			sc.suggestions[suggestion.PeerID] = suggestion
			sc.logger.Debug("Updated existing suggestion",
				zap.String("peer_id", formatNodeID(suggestion.PeerID)))
		}
		return nil
	}

	// Check total size limit
	if len(sc.suggestions) >= sc.maxSize {
		// Evict oldest suggestion
		sc.evictOldest()
	}

	// Add suggestion
	sc.suggestions[suggestion.PeerID] = suggestion
	sc.sourceCount[suggestion.SuggestedBy]++

	// METRIC: Suggestion added
	metrics.SuggestionCacheOperation("add")

	// METRIC: Update cache size
	metrics.SetCacheSize("suggestion", len(sc.suggestions))

	sc.logger.Debug("Added suggestion to cache",
		zap.String("peer_id", formatNodeID(suggestion.PeerID)),
		zap.String("suggested_by", formatNodeID(suggestion.SuggestedBy)),
		zap.String("endpoint", suggestion.Endpoint),
		zap.Int("cache_size", len(sc.suggestions)))

	return nil
}

// Get retrieves a suggestion from the cache.
// Returns nil if not found or expired.
func (sc *SuggestionCache) Get(peerID gossip.NodeID) *PeerSuggestion {
	sc.mu.RLock()
	defer sc.mu.RUnlock()

	suggestion, exists := sc.suggestions[peerID]
	if !exists {
		return nil
	}

	// Check expiry
	if suggestion.IsExpired(time.Now()) {
		return nil
	}

	return suggestion
}

// GetAll returns all valid (non-expired) suggestions.
func (sc *SuggestionCache) GetAll() []*PeerSuggestion {
	sc.mu.RLock()
	defer sc.mu.RUnlock()

	now := time.Now()
	valid := make([]*PeerSuggestion, 0, len(sc.suggestions))

	for _, s := range sc.suggestions {
		if !s.IsExpired(now) {
			valid = append(valid, s)
		}
	}

	return valid
}

// Remove removes a suggestion from the cache.
func (sc *SuggestionCache) Remove(peerID gossip.NodeID) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	suggestion, exists := sc.suggestions[peerID]
	if !exists {
		return
	}

	delete(sc.suggestions, peerID)
	sc.sourceCount[suggestion.SuggestedBy]--

	sc.logger.Debug("Removed suggestion from cache",
		zap.String("peer_id", formatNodeID(peerID)),
		zap.Int("cache_size", len(sc.suggestions)))
}

// RecordSuccess records a successful connection to a suggested peer.
// This increases the quality score of the suggesting peer.
func (sc *SuggestionCache) RecordSuccess(peerID gossip.NodeID) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	suggestion, exists := sc.suggestions[peerID]
	if !exists {
		return
	}

	quality, exists := sc.sourceQuality[suggestion.SuggestedBy]
	if !exists {
		quality = &SuggestionQuality{}
		sc.sourceQuality[suggestion.SuggestedBy] = quality
	}

	quality.RecordSuccess()

	sc.logger.Debug("Recorded successful suggestion",
		zap.String("source", formatNodeID(suggestion.SuggestedBy)),
		zap.Float64("quality_score", quality.Score()))
}

// RecordFailure records a failed connection to a suggested peer.
// This decreases the quality score of the suggesting peer.
func (sc *SuggestionCache) RecordFailure(peerID gossip.NodeID) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	suggestion, exists := sc.suggestions[peerID]
	if !exists {
		return
	}

	quality, exists := sc.sourceQuality[suggestion.SuggestedBy]
	if !exists {
		quality = &SuggestionQuality{}
		sc.sourceQuality[suggestion.SuggestedBy] = quality
	}

	quality.RecordFailure()

	sc.logger.Debug("Recorded failed suggestion",
		zap.String("source", formatNodeID(suggestion.SuggestedBy)),
		zap.Float64("quality_score", quality.Score()))
}

// EvictExpired removes all expired suggestions.
// Returns the number of suggestions evicted.
func (sc *SuggestionCache) EvictExpired() int {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	now := time.Now()
	evicted := 0

	for peerID, suggestion := range sc.suggestions {
		if suggestion.IsExpired(now) {
			delete(sc.suggestions, peerID)
			sc.sourceCount[suggestion.SuggestedBy]--
			evicted++
		}
	}

	if evicted > 0 {
		// METRIC: Update cache size
		metrics.SetCacheSize("suggestion", len(sc.suggestions))

		sc.logger.Debug("Evicted expired suggestions",
			zap.Int("count", evicted),
			zap.Int("cache_size", len(sc.suggestions)))
	}

	return evicted
}

// evictOldest evicts the oldest suggestion (by SuggestedAt timestamp).
// Must be called with lock held.
func (sc *SuggestionCache) evictOldest() {
	if len(sc.suggestions) == 0 {
		return
	}

	var oldestID gossip.NodeID
	var oldestTime time.Time
	first := true

	for peerID, suggestion := range sc.suggestions {
		if first || suggestion.SuggestedAt.Before(oldestTime) {
			oldestID = peerID
			oldestTime = suggestion.SuggestedAt
			first = false
		}
	}

	suggestion := sc.suggestions[oldestID]
	delete(sc.suggestions, oldestID)
	sc.sourceCount[suggestion.SuggestedBy]--

	sc.logger.Debug("Evicted oldest suggestion (cache full)",
		zap.String("peer_id", formatNodeID(oldestID)),
		zap.Int("cache_size", len(sc.suggestions)))
}

// CanRequest checks if a peer is allowed to send a suggestion request.
// Returns true if request is allowed (rate limit not exceeded).
func (sc *SuggestionCache) CanRequest(peerID gossip.NodeID) bool {
	return sc.requestLimiter.Allow(peerID)
}

// Size returns the current number of cached suggestions.
func (sc *SuggestionCache) Size() int {
	sc.mu.RLock()
	defer sc.mu.RUnlock()
	return len(sc.suggestions)
}

// Clear removes all suggestions from the cache.
func (sc *SuggestionCache) Clear() {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	sc.suggestions = make(map[gossip.NodeID]*PeerSuggestion)
	sc.sourceCount = make(map[gossip.NodeID]int)
	// Keep quality history
	sc.logger.Info("Cleared suggestion cache")
}

// RateLimiter implements token bucket rate limiting per peer.
type RateLimiter struct {
	mu sync.Mutex

	tokens      map[gossip.NodeID]int // Current tokens per peer
	lastRefill  map[gossip.NodeID]time.Time
	maxTokens   int           // Max tokens per peer
	refillRate  time.Duration // Refill interval
	refillCount int           // Tokens to add per refill
}

// NewRateLimiter creates a new rate limiter.
//
// Parameters:
// - maxTokens: Maximum tokens per peer
// - refillInterval: Interval to refill tokens
//
// Example: NewRateLimiter(5, 1*time.Minute) = max 5 requests per minute
func NewRateLimiter(maxTokens int, refillInterval time.Duration) *RateLimiter {
	return &RateLimiter{
		tokens:      make(map[gossip.NodeID]int),
		lastRefill:  make(map[gossip.NodeID]time.Time),
		maxTokens:   maxTokens,
		refillRate:  refillInterval,
		refillCount: maxTokens,
	}
}

// Allow checks if an action is allowed for a peer.
// Consumes one token if allowed.
func (rl *RateLimiter) Allow(peerID gossip.NodeID) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()

	// Initialize if first request
	if _, exists := rl.tokens[peerID]; !exists {
		rl.tokens[peerID] = rl.maxTokens - 1 // Consume one token
		rl.lastRefill[peerID] = now
		return true
	}

	// Refill tokens if interval passed
	lastRefill := rl.lastRefill[peerID]
	if now.Sub(lastRefill) >= rl.refillRate {
		rl.tokens[peerID] = rl.maxTokens
		rl.lastRefill[peerID] = now
	}

	// Check if tokens available
	if rl.tokens[peerID] > 0 {
		rl.tokens[peerID]--
		return true
	}

	return false
}

// Helper function to format node ID for logging.
func formatNodeID(nodeID gossip.NodeID) string {
	return string(nodeID[:8])
}
