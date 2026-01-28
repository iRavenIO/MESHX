package node

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/metrics"
)

// VerifiedPeerIdentity represents a verified peer identity from a successful handshake.
// This is cached to avoid re-verifying certificates on every message.
type VerifiedPeerIdentity struct {
	NodeID         gossip.NodeID
	PublicKey      ed25519.PublicKey
	AllowedRoles   []string
	Platform       string
	Region         string
	CertExpiry     time.Time
	VerifiedAt     time.Time
	CertFingerprint [32]byte // SHA256(cert) for cache invalidation
}

// PeerIdentityCache is a bounded LRU cache for verified peer identities.
// This prevents unbounded memory growth from malicious peers and ensures
// stale entries are evicted.
//
// Security properties:
// - Bounded size (max entries, default 10,000)
// - TTL-based expiration (default 1 hour)
// - Certificate expiry enforcement
// - Thread-safe (mutex-protected)
type PeerIdentityCache struct {
	mu sync.RWMutex

	// Configuration
	maxEntries int           // Maximum cache entries (default 10,000)
	ttl        time.Duration // Entry TTL (default 1 hour)

	// Cache storage
	entries map[gossip.NodeID]*cacheEntry

	// LRU tracking
	lruList *lruList
}

// cacheEntry is an internal cache entry with LRU metadata.
type cacheEntry struct {
	identity *VerifiedPeerIdentity
	addedAt  time.Time
	lruNode  *lruNode
}

// lruNode is a doubly-linked list node for LRU eviction.
type lruNode struct {
	nodeID gossip.NodeID
	prev   *lruNode
	next   *lruNode
}

// lruList is a doubly-linked list for LRU tracking.
type lruList struct {
	head *lruNode
	tail *lruNode
	size int
}

// NewPeerIdentityCache creates a new bounded identity cache.
// Default: 10,000 entries, 1 hour TTL.
func NewPeerIdentityCache(maxEntries int, ttl time.Duration) *PeerIdentityCache {
	if maxEntries <= 0 {
		maxEntries = 10000 // Default: 10k entries
	}
	if ttl <= 0 {
		ttl = 1 * time.Hour // Default: 1 hour
	}

	return &PeerIdentityCache{
		maxEntries: maxEntries,
		ttl:        ttl,
		entries:    make(map[gossip.NodeID]*cacheEntry),
		lruList:    &lruList{},
	}
}

// Add adds a verified peer identity to the cache.
// If cache is full, evicts least-recently-used entry.
func (c *PeerIdentityCache) Add(identity *VerifiedPeerIdentity) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Check if already cached (update instead of add)
	if existing, ok := c.entries[identity.NodeID]; ok {
		// Update identity
		existing.identity = identity
		existing.addedAt = time.Now()

		// Move to front of LRU
		c.lruList.moveToFront(existing.lruNode)
		return
	}

	// Evict LRU entry if cache is full
	if len(c.entries) >= c.maxEntries {
		c.evictLRU()
	}

	// Add new entry
	entry := &cacheEntry{
		identity: identity,
		addedAt:  time.Now(),
	}

	// Add to LRU list (front = most recent)
	entry.lruNode = c.lruList.pushFront(identity.NodeID)

	// Add to map
	c.entries[identity.NodeID] = entry

	// METRIC: Cache add
	metrics.IdentityCacheOperation("add")

	// METRIC: Update cache size
	metrics.SetCacheSize("identity", len(c.entries))
}

// Get retrieves a verified identity from cache.
// Returns nil if not found or expired.
func (c *PeerIdentityCache) Get(nodeID gossip.NodeID) *VerifiedPeerIdentity {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[nodeID]
	if !ok {
		// METRIC: Cache miss
		metrics.IdentityCacheOperation("miss")
		return nil
	}

	now := time.Now()

	// Check TTL expiration
	if now.Sub(entry.addedAt) > c.ttl {
		c.removeEntry(nodeID, entry)
		// METRIC: Cache miss (expired)
		metrics.IdentityCacheOperation("miss")
		return nil
	}

	// Check certificate expiration
	if now.After(entry.identity.CertExpiry) {
		c.removeEntry(nodeID, entry)
		// METRIC: Cache miss (expired)
		metrics.IdentityCacheOperation("miss")
		return nil
	}

	// Move to front of LRU (mark as recently used)
	c.lruList.moveToFront(entry.lruNode)

	// METRIC: Cache hit
	metrics.IdentityCacheOperation("hit")

	return entry.identity
}

// Remove removes a peer identity from cache (e.g., on revocation).
func (c *PeerIdentityCache) Remove(nodeID gossip.NodeID) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if entry, ok := c.entries[nodeID]; ok {
		c.removeEntry(nodeID, entry)
	}
}

// EvictExpired removes all expired entries (based on TTL or cert expiry).
// This should be called periodically (e.g., every 5 minutes).
func (c *PeerIdentityCache) EvictExpired() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	evicted := 0

	// Collect expired entries
	toEvict := make([]gossip.NodeID, 0)
	for nodeID, entry := range c.entries {
		// Check TTL expiration
		if now.Sub(entry.addedAt) > c.ttl {
			toEvict = append(toEvict, nodeID)
			continue
		}

		// Check certificate expiration
		if now.After(entry.identity.CertExpiry) {
			toEvict = append(toEvict, nodeID)
			continue
		}
	}

	// Remove expired entries
	for _, nodeID := range toEvict {
		if entry, ok := c.entries[nodeID]; ok {
			c.removeEntry(nodeID, entry)
			evicted++

			// METRIC: Cache evict
			metrics.IdentityCacheOperation("evict")
		}
	}

	if evicted > 0 {
		// METRIC: Update cache size
		metrics.SetCacheSize("identity", len(c.entries))
	}

	return evicted
}

// Size returns current cache size.
func (c *PeerIdentityCache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}

// evictLRU evicts the least-recently-used entry.
// Caller must hold c.mu lock.
func (c *PeerIdentityCache) evictLRU() {
	if c.lruList.tail == nil {
		return
	}

	// Remove tail (least recently used)
	nodeID := c.lruList.tail.nodeID
	if entry, ok := c.entries[nodeID]; ok {
		c.removeEntry(nodeID, entry)
	}
}

// removeEntry removes an entry from both map and LRU list.
// Caller must hold c.mu lock.
func (c *PeerIdentityCache) removeEntry(nodeID gossip.NodeID, entry *cacheEntry) {
	// Remove from LRU list
	c.lruList.remove(entry.lruNode)

	// Remove from map
	delete(c.entries, nodeID)
}

// LRU list operations

func (l *lruList) pushFront(nodeID gossip.NodeID) *lruNode {
	node := &lruNode{nodeID: nodeID}

	if l.head == nil {
		// Empty list
		l.head = node
		l.tail = node
	} else {
		// Insert at head
		node.next = l.head
		l.head.prev = node
		l.head = node
	}

	l.size++
	return node
}

func (l *lruList) remove(node *lruNode) {
	if node.prev != nil {
		node.prev.next = node.next
	} else {
		// Removing head
		l.head = node.next
	}

	if node.next != nil {
		node.next.prev = node.prev
	} else {
		// Removing tail
		l.tail = node.prev
	}

	l.size--
}

func (l *lruList) moveToFront(node *lruNode) {
	if node == l.head {
		// Already at front
		return
	}

	// Remove from current position
	if node.prev != nil {
		node.prev.next = node.next
	}
	if node.next != nil {
		node.next.prev = node.prev
	} else {
		// Was tail
		l.tail = node.prev
	}

	// Insert at head
	node.prev = nil
	node.next = l.head
	if l.head != nil {
		l.head.prev = node
	}
	l.head = node
}

// ComputeCertFingerprint computes SHA256 fingerprint of a certificate.
// This is used for cache invalidation when certificates are updated.
func ComputeCertFingerprint(cert *controlplane.MembershipCertificate) ([32]byte, error) {
	// Use JSON marshaling for fingerprinting
	// This includes the admin signature, so any certificate change will change the fingerprint
	jsonBytes, err := json.Marshal(cert)
	if err != nil {
		return [32]byte{}, fmt.Errorf("failed to marshal certificate: %w", err)
	}

	// Compute SHA256 hash
	fingerprint := sha256.Sum256(jsonBytes)
	return fingerprint, nil
}
