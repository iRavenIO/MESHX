// Package provider defines provider-neutral cloud infrastructure types.
package provider

import (
	"sync"
	"time"
)

const (
	// DefaultCapabilitiesTTL is the cache duration for provider capabilities.
	DefaultCapabilitiesTTL = 5 * time.Minute

	// MaxCacheEntries limits memory usage for the capabilities cache.
	MaxCacheEntries = 20
)

// Capabilities represents the cached capabilities for a provider account.
type Capabilities struct {
	AccountID  string     `json:"account_id"`
	Regions    []Region   `json:"regions"`
	Sizes      []Size     `json:"sizes"`
	Images     []Image    `json:"images"`
	Firewalls  []Firewall `json:"firewalls,omitempty"`
	Droplets   []Droplet  `json:"droplets,omitempty"`
	FetchedAt  time.Time  `json:"fetched_at"`
	FetchError string     `json:"fetch_error,omitempty"`
}

// IsExpired returns true if the cached capabilities are older than TTL.
func (c *Capabilities) IsExpired(ttl time.Duration) bool {
	return time.Since(c.FetchedAt) > ttl
}

// CapabilitiesCache provides a thread-safe, TTL-based cache for provider capabilities.
// It is bounded to MaxCacheEntries to prevent unbounded memory growth.
type CapabilitiesCache struct {
	mu      sync.RWMutex
	entries map[string]*cachedEntry
	ttl     time.Duration
}

type cachedEntry struct {
	capabilities *Capabilities
	accessedAt   time.Time
}

// NewCapabilitiesCache creates a new capabilities cache with the given TTL.
func NewCapabilitiesCache(ttl time.Duration) *CapabilitiesCache {
	if ttl <= 0 {
		ttl = DefaultCapabilitiesTTL
	}
	return &CapabilitiesCache{
		entries: make(map[string]*cachedEntry),
		ttl:     ttl,
	}
}

// Get retrieves cached capabilities for a provider account.
// Returns nil if not found or expired.
func (c *CapabilitiesCache) Get(accountID string) *Capabilities {
	c.mu.RLock()
	entry, ok := c.entries[accountID]
	c.mu.RUnlock()

	if !ok {
		return nil
	}

	// Check expiration
	if entry.capabilities.IsExpired(c.ttl) {
		// Don't remove here to avoid write lock contention
		// Lazy cleanup happens on Set
		return nil
	}

	// Update access time under write lock
	c.mu.Lock()
	entry.accessedAt = time.Now()
	c.mu.Unlock()

	return entry.capabilities
}

// Set stores capabilities for a provider account.
// If the cache is at capacity, the least recently accessed entry is evicted.
func (c *CapabilitiesCache) Set(accountID string, caps *Capabilities) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// First, clean up expired entries
	c.cleanupExpiredLocked()

	// Enforce max entries by evicting LRU
	if len(c.entries) >= MaxCacheEntries {
		if _, exists := c.entries[accountID]; !exists {
			// Need to evict one entry
			c.evictLRULocked()
		}
	}

	c.entries[accountID] = &cachedEntry{
		capabilities: caps,
		accessedAt:   time.Now(),
	}
}

// Invalidate removes cached capabilities for a provider account.
func (c *CapabilitiesCache) Invalidate(accountID string) {
	c.mu.Lock()
	delete(c.entries, accountID)
	c.mu.Unlock()
}

// InvalidateAll clears all cached capabilities.
func (c *CapabilitiesCache) InvalidateAll() {
	c.mu.Lock()
	c.entries = make(map[string]*cachedEntry)
	c.mu.Unlock()
}

// Size returns the number of cached entries.
func (c *CapabilitiesCache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}

// cleanupExpiredLocked removes all expired entries. Must be called with write lock held.
func (c *CapabilitiesCache) cleanupExpiredLocked() {
	for id, entry := range c.entries {
		if entry.capabilities.IsExpired(c.ttl) {
			delete(c.entries, id)
		}
	}
}

// evictLRULocked removes the least recently accessed entry. Must be called with write lock held.
func (c *CapabilitiesCache) evictLRULocked() {
	var oldestID string
	var oldestTime time.Time
	first := true

	for id, entry := range c.entries {
		if first || entry.accessedAt.Before(oldestTime) {
			oldestID = id
			oldestTime = entry.accessedAt
			first = false
		}
	}

	if oldestID != "" {
		delete(c.entries, oldestID)
	}
}

// GetLastFetchTime returns the fetch time for a cached entry, or zero time if not found.
func (c *CapabilitiesCache) GetLastFetchTime(accountID string) time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, ok := c.entries[accountID]
	if !ok {
		return time.Time{}
	}
	return entry.capabilities.FetchedAt
}

// GetLastError returns the last fetch error for a cached entry, or empty if not found.
func (c *CapabilitiesCache) GetLastError(accountID string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, ok := c.entries[accountID]
	if !ok {
		return ""
	}
	return entry.capabilities.FetchError
}

// SetError stores an error for a provider account without caching capabilities.
// This allows the UI to show the last error even if fetch failed.
func (c *CapabilitiesCache) SetError(accountID string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}

	c.entries[accountID] = &cachedEntry{
		capabilities: &Capabilities{
			AccountID:  accountID,
			FetchedAt:  time.Now(),
			FetchError: errMsg,
		},
		accessedAt: time.Now(),
	}
}
