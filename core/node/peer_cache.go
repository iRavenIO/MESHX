package node

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/metrics"
	"go.uber.org/zap"
	"golang.org/x/crypto/hkdf"
)

// PeerCache stores last-known-good peers persistently (Approach B).
//
// Purpose: Enable cold-start recovery when no seeds are reachable.
// Security: Cache is encrypted at rest, TTL-enforced, bounded size.
//
// Cache is updated whenever:
// - New peer connection succeeds
// - Existing peer remains healthy
//
// Cache is consulted when:
// - Node starts with zero active sessions
// - Seed connections fail
type PeerCache struct {
	mu sync.RWMutex

	entries   map[gossip.NodeID]*CachedPeer // In-memory cache
	filePath  string                        // Persistent storage path
	maxSize   int                           // Max entries to cache
	ttl       time.Duration                 // Entry lifetime
	encryptKey [32]byte                     // AES-256 key for at-rest encryption

	logger *zap.Logger
}

// CachedPeer represents a peer stored in persistent cache.
type CachedPeer struct {
	PeerID       gossip.NodeID // Peer's node ID
	Endpoint     string        // Last known IP:port
	PublicKey    []byte        // Ed25519 public key (64 bytes)
	LastSeen     time.Time     // Last successful connection
	CachedAt     time.Time     // When added to cache
	SuccessCount int           // Number of successful connections
}

// NewPeerCache creates a new persistent peer cache.
//
// Parameters:
// - filePath: Where to store encrypted cache (e.g., ~/.meshx/peer_cache.enc)
// - maxSize: Maximum entries (default: 100)
// - ttl: Entry lifetime (default: 24 hours)
// - encryptKey: 32-byte key for at-rest encryption (derived from node identity)
func NewPeerCache(filePath string, maxSize int, ttl time.Duration, encryptKey [32]byte, logger *zap.Logger) *PeerCache {
	if maxSize <= 0 {
		maxSize = 100
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}

	return &PeerCache{
		entries:    make(map[gossip.NodeID]*CachedPeer),
		filePath:   filePath,
		maxSize:    maxSize,
		ttl:        ttl,
		encryptKey: encryptKey,
		logger:     logger,
	}
}

// Add adds or updates a peer in the cache.
func (pc *PeerCache) Add(peerID gossip.NodeID, endpoint string, publicKey []byte) error {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	now := time.Now()

	// Check if already cached
	if existing, exists := pc.entries[peerID]; exists {
		// Update existing entry
		existing.Endpoint = endpoint
		existing.LastSeen = now
		existing.SuccessCount++

		// METRIC: Peer cache add (update)
		metrics.PeerCacheOperation("add")

		pc.logger.Debug("Updated cached peer",
			zap.String("peer_id", formatNodeID(peerID)),
			zap.String("endpoint", endpoint),
			zap.Int("success_count", existing.SuccessCount))
		return nil
	}

	// Check size limit
	if len(pc.entries) >= pc.maxSize {
		pc.evictOldest()
	}

	// Add new entry
	pc.entries[peerID] = &CachedPeer{
		PeerID:       peerID,
		Endpoint:     endpoint,
		PublicKey:    publicKey,
		LastSeen:     now,
		CachedAt:     now,
		SuccessCount: 1,
	}

	// METRIC: Peer cache add
	metrics.PeerCacheOperation("add")

	pc.logger.Debug("Added peer to cache",
		zap.String("peer_id", formatNodeID(peerID)),
		zap.String("endpoint", endpoint),
		zap.Int("cache_size", len(pc.entries)))

	return nil
}

// Get retrieves a peer from cache.
// Returns nil if not found or expired.
func (pc *PeerCache) Get(peerID gossip.NodeID) *CachedPeer {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	peer, exists := pc.entries[peerID]
	if !exists {
		// METRIC: Peer cache miss
		metrics.PeerCacheOperation("miss")
		return nil
	}

	// Check expiry
	if time.Since(peer.CachedAt) > pc.ttl {
		// METRIC: Peer cache miss (expired)
		metrics.PeerCacheOperation("miss")
		return nil
	}

	// METRIC: Peer cache hit
	metrics.PeerCacheOperation("hit")

	return peer
}

// GetAll returns all valid (non-expired) cached peers.
func (pc *PeerCache) GetAll() []*CachedPeer {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	now := time.Now()
	valid := make([]*CachedPeer, 0, len(pc.entries))

	for _, peer := range pc.entries {
		if now.Sub(peer.CachedAt) <= pc.ttl {
			valid = append(valid, peer)
		}
	}

	return valid
}

// Remove removes a peer from cache.
func (pc *PeerCache) Remove(peerID gossip.NodeID) {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	if _, exists := pc.entries[peerID]; exists {
		delete(pc.entries, peerID)
		pc.logger.Debug("Removed peer from cache",
			zap.String("peer_id", formatNodeID(peerID)),
			zap.Int("cache_size", len(pc.entries)))
	}
}

// EvictExpired removes all expired entries.
// Returns the number of entries evicted.
func (pc *PeerCache) EvictExpired() int {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	now := time.Now()
	evicted := 0

	for peerID, peer := range pc.entries {
		if now.Sub(peer.CachedAt) > pc.ttl {
			delete(pc.entries, peerID)
			evicted++
		}
	}

	if evicted > 0 {
		pc.logger.Debug("Evicted expired cached peers",
			zap.Int("count", evicted),
			zap.Int("cache_size", len(pc.entries)))
	}

	return evicted
}

// evictOldest removes the oldest peer (by LastSeen).
// Must be called with lock held.
func (pc *PeerCache) evictOldest() {
	if len(pc.entries) == 0 {
		return
	}

	var oldestID gossip.NodeID
	var oldestTime time.Time
	first := true

	for peerID, peer := range pc.entries {
		if first || peer.LastSeen.Before(oldestTime) {
			oldestID = peerID
			oldestTime = peer.LastSeen
			first = false
		}
	}

	delete(pc.entries, oldestID)
	pc.logger.Debug("Evicted oldest cached peer (cache full)",
		zap.String("peer_id", formatNodeID(oldestID)),
		zap.Int("cache_size", len(pc.entries)))
}

// Size returns the current number of cached peers.
func (pc *PeerCache) Size() int {
	pc.mu.RLock()
	defer pc.mu.RUnlock()
	return len(pc.entries)
}

// Save persists cache to disk (encrypted).
//
// Format:
// - Version: 4 bytes
// - Nonce: 12 bytes (AES-GCM nonce)
// - Encrypted payload: variable
//   - Count: 4 bytes
//   - Entries: JSON array
// - Auth tag: 16 bytes (included in GCM ciphertext)
func (pc *PeerCache) Save() error {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	// Serialize entries to JSON
	serialized := make([]*serializedPeer, 0, len(pc.entries))
	for _, peer := range pc.entries {
		serialized = append(serialized, &serializedPeer{
			PeerID:       peer.PeerID[:],
			Endpoint:     peer.Endpoint,
			PublicKey:    peer.PublicKey,
			LastSeen:     peer.LastSeen.Unix(),
			CachedAt:     peer.CachedAt.Unix(),
			SuccessCount: peer.SuccessCount,
		})
	}

	jsonData, err := json.Marshal(serialized)
	if err != nil {
		return fmt.Errorf("failed to marshal cache: %w", err)
	}

	// Encrypt with AES-256-GCM
	block, err := aes.NewCipher(pc.encryptKey[:])
	if err != nil {
		return fmt.Errorf("failed to create cipher: %w", err)
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("failed to create GCM: %w", err)
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return fmt.Errorf("failed to generate nonce: %w", err)
	}

	ciphertext := aead.Seal(nil, nonce, jsonData, nil)

	// Build file format
	version := uint32(1)
	fileData := make([]byte, 4+len(nonce)+len(ciphertext))
	binary.BigEndian.PutUint32(fileData[0:4], version)
	copy(fileData[4:], nonce)
	copy(fileData[4+len(nonce):], ciphertext)

	// Write to file
	if err := os.WriteFile(pc.filePath, fileData, 0600); err != nil {
		return fmt.Errorf("failed to write cache file: %w", err)
	}

	// METRIC: Peer cache save
	metrics.PeerCacheOperation("save")

	pc.logger.Info("Saved peer cache to disk",
		zap.String("file", pc.filePath),
		zap.Int("peer_count", len(pc.entries)))

	return nil
}

// Load reads cache from disk (decrypt).
func (pc *PeerCache) Load() error {
	// Read file
	fileData, err := os.ReadFile(pc.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			pc.logger.Info("No existing peer cache found (first run)")
			return nil // Not an error
		}
		return fmt.Errorf("failed to read cache file: %w", err)
	}

	// Parse header
	if len(fileData) < 16 {
		return fmt.Errorf("cache file too short: %d bytes", len(fileData))
	}

	version := binary.BigEndian.Uint32(fileData[0:4])
	if version != 1 {
		return fmt.Errorf("unsupported cache version: %d", version)
	}

	// Decrypt with AES-256-GCM
	block, err := aes.NewCipher(pc.encryptKey[:])
	if err != nil {
		return fmt.Errorf("failed to create cipher: %w", err)
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("failed to create GCM: %w", err)
	}

	nonceSize := aead.NonceSize()
	if len(fileData) < 4+nonceSize {
		return fmt.Errorf("cache file too short for nonce")
	}

	nonce := fileData[4 : 4+nonceSize]
	ciphertext := fileData[4+nonceSize:]

	jsonData, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return fmt.Errorf("failed to decrypt cache (auth tag mismatch): %w", err)
	}

	// Deserialize JSON
	var serialized []*serializedPeer
	if err := json.Unmarshal(jsonData, &serialized); err != nil {
		return fmt.Errorf("failed to unmarshal cache: %w", err)
	}

	// Load into memory
	pc.mu.Lock()
	defer pc.mu.Unlock()

	pc.entries = make(map[gossip.NodeID]*CachedPeer)
	for _, sp := range serialized {
		var peerID gossip.NodeID
		copy(peerID[:], sp.PeerID)

		pc.entries[peerID] = &CachedPeer{
			PeerID:       peerID,
			Endpoint:     sp.Endpoint,
			PublicKey:    sp.PublicKey,
			LastSeen:     time.Unix(sp.LastSeen, 0),
			CachedAt:     time.Unix(sp.CachedAt, 0),
			SuccessCount: sp.SuccessCount,
		}
	}

	// METRIC: Peer cache load
	metrics.PeerCacheOperation("load")

	pc.logger.Info("Loaded peer cache from disk",
		zap.String("file", pc.filePath),
		zap.Int("peer_count", len(pc.entries)))

	// Evict expired entries
	evicted := 0
	now := time.Now()
	for peerID, peer := range pc.entries {
		if now.Sub(peer.CachedAt) > pc.ttl {
			delete(pc.entries, peerID)
			evicted++
		}
	}

	if evicted > 0 {
		pc.logger.Info("Evicted expired peers after load",
			zap.Int("evicted", evicted),
			zap.Int("remaining", len(pc.entries)))
	}

	return nil
}

// Clear removes all entries from cache (memory and disk).
func (pc *PeerCache) Clear() error {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	pc.entries = make(map[gossip.NodeID]*CachedPeer)

	if err := os.Remove(pc.filePath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove cache file: %w", err)
	}

	pc.logger.Info("Cleared peer cache")
	return nil
}

// DeriveEncryptionKey derives a 32-byte key for cache encryption.
// Input: node's Ed25519 private key (64 bytes).
// Output: AES-256 key (32 bytes).
func DeriveEncryptionKey(privateKey []byte) [32]byte {
	salt := []byte("meshx-peer-cache-v1")
	info := []byte("aes-256-gcm")

	hkdf := hkdf.New(sha256.New, privateKey, salt, info)
	var key [32]byte
	if _, err := io.ReadFull(hkdf, key[:]); err != nil {
		panic(fmt.Sprintf("hkdf failed: %v", err))
	}

	return key
}

// serializedPeer is the JSON representation for persistence.
type serializedPeer struct {
	PeerID       []byte `json:"peer_id"`
	Endpoint     string `json:"endpoint"`
	PublicKey    []byte `json:"public_key"`
	LastSeen     int64  `json:"last_seen"`
	CachedAt     int64  `json:"cached_at"`
	SuccessCount int    `json:"success_count"`
}
