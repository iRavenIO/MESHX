package bootstrap

import (
	"crypto/ed25519"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// Contact hint constants
const (
	// Maximum contact hints per peer
	MaxContactHintsPerPeer = 200

	// Contact hint TTL
	ContactHintTTL = 5 * time.Minute

	// Maximum endpoint length
	MaxEndpointLength = 256
)

// ContactHint represents a self-signed claim about how to reach a node
type ContactHint struct {
	// Node identity
	NodeID gossip.NodeID

	// Network endpoints
	Endpoints []string

	// Role
	Role string

	// Tags (sanitized)
	Region string
	ASN    string

	// Timestamp
	Timestamp time.Time

	// TTL
	TTL time.Duration

	// Signature (node signs the hint)
	Signature []byte
}

// Encode serializes ContactHint for signing
func (ch *ContactHint) Encode() []byte {
	// NodeID + endpoints (variable) + role + tags + timestamp + ttl
	// For simplicity, use a canonical format
	buf := make([]byte, 32+8+8)
	offset := 0

	// NodeID
	copy(buf[offset:], ch.NodeID[:])
	offset += 32

	// Timestamp
	binary.BigEndian.PutUint64(buf[offset:], uint64(ch.Timestamp.UnixMilli()))
	offset += 8

	// TTL
	binary.BigEndian.PutUint64(buf[offset:], uint64(ch.TTL.Milliseconds()))

	// Append endpoints, role, tags (string concat for signing)
	endpointsStr := strings.Join(ch.Endpoints, ",")
	buf = append(buf, []byte(endpointsStr)...)
	buf = append(buf, []byte(ch.Role)...)
	buf = append(buf, []byte(ch.Region)...)
	buf = append(buf, []byte(ch.ASN)...)

	return buf
}

// Sign signs the contact hint
func (ch *ContactHint) Sign(privateKey ed25519.PrivateKey) error {
	message := ch.Encode()
	ch.Signature = ed25519.Sign(privateKey, message)
	return nil
}

// Verify verifies the contact hint signature
func (ch *ContactHint) Verify(publicKey ed25519.PublicKey) error {
	message := ch.Encode()
	if !ed25519.Verify(publicKey, message, ch.Signature) {
		return fmt.Errorf("contact hint signature verification failed")
	}
	return nil
}

// IsExpired checks if the contact hint has expired
func (ch *ContactHint) IsExpired() bool {
	return time.Since(ch.Timestamp) > ch.TTL
}

// Validate validates a contact hint
func (ch *ContactHint) Validate() error {
	// Check NodeID
	if ch.NodeID == (gossip.NodeID{}) {
		return fmt.Errorf("contact hint has zero NodeID")
	}

	// Check endpoints
	if len(ch.Endpoints) == 0 {
		return fmt.Errorf("contact hint has no endpoints")
	}

	for _, ep := range ch.Endpoints {
		if len(ep) == 0 {
			return fmt.Errorf("contact hint has empty endpoint")
		}
		if len(ep) > MaxEndpointLength {
			return fmt.Errorf("endpoint too long: %d (max %d)", len(ep), MaxEndpointLength)
		}
	}

	// Check role
	if ch.Role == "" {
		return fmt.Errorf("contact hint has empty role")
	}

	// Sanitize tags (basic checks)
	if len(ch.Region) > 64 {
		return fmt.Errorf("region tag too long")
	}
	if len(ch.ASN) > 64 {
		return fmt.Errorf("ASN tag too long")
	}

	// Check TTL
	if ch.TTL <= 0 || ch.TTL > 24*time.Hour {
		return fmt.Errorf("invalid TTL: %s", ch.TTL)
	}

	// Check timestamp (not too old, not from future)
	now := time.Now()
	age := now.Sub(ch.Timestamp)
	if age > ch.TTL {
		return fmt.Errorf("contact hint expired")
	}
	if age < -10*time.Second {
		return fmt.Errorf("contact hint from future")
	}

	return nil
}

// ContactHintStore manages contact hints
type ContactHintStore struct {
	// Hints: NodeID -> ContactHint
	hints map[gossip.NodeID]*ContactHint

	mu sync.RWMutex
}

// NewContactHintStore creates a new contact hint store
func NewContactHintStore() *ContactHintStore {
	return &ContactHintStore{
		hints: make(map[gossip.NodeID]*ContactHint),
	}
}

// AddHint adds or updates a contact hint
func (chs *ContactHintStore) AddHint(hint *ContactHint, peerState string) error {
	chs.mu.Lock()
	defer chs.mu.Unlock()

	// Only accept from authenticated, non-suspect/failed peers
	if peerState != "Authenticated" && peerState != "Healthy" {
		return fmt.Errorf("only accept hints from authenticated/healthy peers, got: %s", peerState)
	}

	// Validate hint
	if err := hint.Validate(); err != nil {
		return fmt.Errorf("invalid contact hint: %w", err)
	}

	// Check per-peer cap
	if len(chs.hints) >= MaxContactHintsPerPeer {
		// Evict oldest expired hint
		if !chs.evictOldest() {
			return fmt.Errorf("contact hint store full (max %d)", MaxContactHintsPerPeer)
		}
	}

	// Store hint (overwrites existing)
	chs.hints[hint.NodeID] = hint
	return nil
}

// GetHint retrieves a contact hint
func (chs *ContactHintStore) GetHint(nodeID gossip.NodeID) (*ContactHint, error) {
	chs.mu.RLock()
	defer chs.mu.RUnlock()

	hint, exists := chs.hints[nodeID]
	if !exists {
		return nil, fmt.Errorf("no contact hint for node %x", nodeID[:8])
	}

	if hint.IsExpired() {
		return nil, fmt.Errorf("contact hint expired")
	}

	return hint, nil
}

// GetAllHints returns all non-expired hints
func (chs *ContactHintStore) GetAllHints() []*ContactHint {
	chs.mu.RLock()
	defer chs.mu.RUnlock()

	hints := make([]*ContactHint, 0, len(chs.hints))
	for _, hint := range chs.hints {
		if !hint.IsExpired() {
			hints = append(hints, hint)
		}
	}

	return hints
}

// CleanupExpired removes expired hints
func (chs *ContactHintStore) CleanupExpired() int {
	chs.mu.Lock()
	defer chs.mu.Unlock()

	removed := 0
	for id, hint := range chs.hints {
		if hint.IsExpired() {
			delete(chs.hints, id)
			removed++
		}
	}

	return removed
}

// evictOldest evicts the oldest expired hint (must be called with lock held)
func (chs *ContactHintStore) evictOldest() bool {
	var oldestID gossip.NodeID
	var oldestTime time.Time
	found := false

	// Find oldest expired hint
	for id, hint := range chs.hints {
		if hint.IsExpired() {
			if !found || hint.Timestamp.Before(oldestTime) {
				oldestID = id
				oldestTime = hint.Timestamp
				found = true
			}
		}
	}

	if found {
		delete(chs.hints, oldestID)
		return true
	}

	return false
}

// Size returns the number of hints
func (chs *ContactHintStore) Size() int {
	chs.mu.RLock()
	defer chs.mu.RUnlock()

	return len(chs.hints)
}

// CreateContactHint creates a new contact hint
func CreateContactHint(nodeID gossip.NodeID, endpoints []string, role, region, asn string) *ContactHint {
	return &ContactHint{
		NodeID:    nodeID,
		Endpoints: endpoints,
		Role:      role,
		Region:    region,
		ASN:       asn,
		Timestamp: time.Now(),
		TTL:       ContactHintTTL,
	}
}
