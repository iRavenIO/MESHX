package node

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func generateTestNodeID(t *testing.T) gossip.NodeID {
	var nodeID gossip.NodeID
	_, err := rand.Read(nodeID[:])
	require.NoError(t, err)
	return nodeID
}

func generateTestIdentity(t *testing.T, nodeID gossip.NodeID, certExpiry time.Time) *VerifiedPeerIdentity {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	return &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		Region:       "US",
		CertExpiry:   certExpiry,
		VerifiedAt:   time.Now(),
	}
}

func TestNewPeerIdentityCache(t *testing.T) {
	cache := NewPeerIdentityCache(1000, 30*time.Minute)
	require.NotNil(t, cache)
	assert.Equal(t, 1000, cache.maxEntries)
	assert.Equal(t, 30*time.Minute, cache.ttl)
	assert.Equal(t, 0, cache.Size())
}

func TestNewPeerIdentityCache_DefaultValues(t *testing.T) {
	cache := NewPeerIdentityCache(0, 0) // Invalid values should use defaults
	require.NotNil(t, cache)
	assert.Equal(t, 10000, cache.maxEntries) // Default max entries
	assert.Equal(t, 1*time.Hour, cache.ttl)  // Default TTL
}

func TestPeerIdentityCache_AddAndGet(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)

	nodeID := generateTestNodeID(t)
	identity := generateTestIdentity(t, nodeID, time.Now().Add(24*time.Hour))

	// Add identity
	cache.Add(identity)
	assert.Equal(t, 1, cache.Size())

	// Retrieve identity
	retrieved := cache.Get(nodeID)
	require.NotNil(t, retrieved)
	assert.Equal(t, identity.NodeID, retrieved.NodeID)
	assert.Equal(t, identity.Platform, retrieved.Platform)
}

func TestPeerIdentityCache_GetNonExistent(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)

	nodeID := generateTestNodeID(t)
	retrieved := cache.Get(nodeID)
	assert.Nil(t, retrieved)
}

func TestPeerIdentityCache_UpdateExisting(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)

	nodeID := generateTestNodeID(t)
	identity1 := generateTestIdentity(t, nodeID, time.Now().Add(24*time.Hour))
	identity1.Platform = "mobile"

	identity2 := generateTestIdentity(t, nodeID, time.Now().Add(48*time.Hour))
	identity2.Platform = "desktop"

	// Add first identity
	cache.Add(identity1)
	assert.Equal(t, 1, cache.Size())

	// Update with second identity
	cache.Add(identity2)
	assert.Equal(t, 1, cache.Size()) // Still only 1 entry

	// Retrieve should get updated identity
	retrieved := cache.Get(nodeID)
	require.NotNil(t, retrieved)
	assert.Equal(t, "desktop", retrieved.Platform)
}

func TestPeerIdentityCache_TTLExpiration(t *testing.T) {
	cache := NewPeerIdentityCache(100, 100*time.Millisecond) // Short TTL

	nodeID := generateTestNodeID(t)
	identity := generateTestIdentity(t, nodeID, time.Now().Add(24*time.Hour))

	// Add identity
	cache.Add(identity)
	assert.Equal(t, 1, cache.Size())

	// Should be retrievable immediately
	retrieved := cache.Get(nodeID)
	require.NotNil(t, retrieved)

	// Wait for TTL to expire
	time.Sleep(150 * time.Millisecond)

	// Should be expired and removed
	retrieved = cache.Get(nodeID)
	assert.Nil(t, retrieved)
	assert.Equal(t, 0, cache.Size()) // Removed on Get
}

func TestPeerIdentityCache_CertificateExpiration(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)

	nodeID := generateTestNodeID(t)
	// Certificate already expired
	identity := generateTestIdentity(t, nodeID, time.Now().Add(-1*time.Hour))

	// Add identity
	cache.Add(identity)
	assert.Equal(t, 1, cache.Size())

	// Should be expired on Get
	retrieved := cache.Get(nodeID)
	assert.Nil(t, retrieved)
	assert.Equal(t, 0, cache.Size()) // Removed on Get
}

func TestPeerIdentityCache_Remove(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)

	nodeID := generateTestNodeID(t)
	identity := generateTestIdentity(t, nodeID, time.Now().Add(24*time.Hour))

	// Add identity
	cache.Add(identity)
	assert.Equal(t, 1, cache.Size())

	// Remove identity
	cache.Remove(nodeID)
	assert.Equal(t, 0, cache.Size())

	// Should not be retrievable
	retrieved := cache.Get(nodeID)
	assert.Nil(t, retrieved)
}

func TestPeerIdentityCache_RemoveNonExistent(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)

	nodeID := generateTestNodeID(t)
	cache.Remove(nodeID) // Should not panic
	assert.Equal(t, 0, cache.Size())
}

func TestPeerIdentityCache_LRUEviction(t *testing.T) {
	cache := NewPeerIdentityCache(3, 1*time.Hour) // Max 3 entries

	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)
	nodeID3 := generateTestNodeID(t)
	nodeID4 := generateTestNodeID(t)

	identity1 := generateTestIdentity(t, nodeID1, time.Now().Add(24*time.Hour))
	identity2 := generateTestIdentity(t, nodeID2, time.Now().Add(24*time.Hour))
	identity3 := generateTestIdentity(t, nodeID3, time.Now().Add(24*time.Hour))
	identity4 := generateTestIdentity(t, nodeID4, time.Now().Add(24*time.Hour))

	// Add 3 entries (fill cache)
	cache.Add(identity1)
	cache.Add(identity2)
	cache.Add(identity3)
	assert.Equal(t, 3, cache.Size())

	// Add 4th entry (should evict LRU, which is identity1)
	cache.Add(identity4)
	assert.Equal(t, 3, cache.Size())

	// identity1 should be evicted
	assert.Nil(t, cache.Get(nodeID1))

	// Others should still be present
	assert.NotNil(t, cache.Get(nodeID2))
	assert.NotNil(t, cache.Get(nodeID3))
	assert.NotNil(t, cache.Get(nodeID4))
}

func TestPeerIdentityCache_LRUOrdering(t *testing.T) {
	cache := NewPeerIdentityCache(3, 1*time.Hour)

	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)
	nodeID3 := generateTestNodeID(t)
	nodeID4 := generateTestNodeID(t)

	identity1 := generateTestIdentity(t, nodeID1, time.Now().Add(24*time.Hour))
	identity2 := generateTestIdentity(t, nodeID2, time.Now().Add(24*time.Hour))
	identity3 := generateTestIdentity(t, nodeID3, time.Now().Add(24*time.Hour))
	identity4 := generateTestIdentity(t, nodeID4, time.Now().Add(24*time.Hour))

	// Add 3 entries
	cache.Add(identity1)
	cache.Add(identity2)
	cache.Add(identity3)

	// Access identity1 (moves to front)
	cache.Get(nodeID1)

	// Now LRU order is: identity2 (oldest), identity3, identity1 (newest)
	// Add 4th entry (should evict identity2)
	cache.Add(identity4)

	// identity2 should be evicted
	assert.Nil(t, cache.Get(nodeID2))

	// Others should still be present
	assert.NotNil(t, cache.Get(nodeID1))
	assert.NotNil(t, cache.Get(nodeID3))
	assert.NotNil(t, cache.Get(nodeID4))
}

func TestPeerIdentityCache_EvictExpired(t *testing.T) {
	cache := NewPeerIdentityCache(100, 100*time.Millisecond)

	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)
	nodeID3 := generateTestNodeID(t)

	identity1 := generateTestIdentity(t, nodeID1, time.Now().Add(24*time.Hour))
	identity2 := generateTestIdentity(t, nodeID2, time.Now().Add(24*time.Hour))
	identity3 := generateTestIdentity(t, nodeID3, time.Now().Add(-1*time.Hour)) // Already expired cert

	// Add identities
	cache.Add(identity1)
	cache.Add(identity2)
	cache.Add(identity3)
	assert.Equal(t, 3, cache.Size())

	// Wait for TTL to expire (identity1 and identity2)
	time.Sleep(150 * time.Millisecond)

	// Evict expired entries
	evicted := cache.EvictExpired()
	assert.Equal(t, 3, evicted) // All 3 expired (2 by TTL, 1 by cert)
	assert.Equal(t, 0, cache.Size())
}

func TestPeerIdentityCache_EvictExpiredPartial(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)

	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)

	// identity1 with expired cert
	identity1 := generateTestIdentity(t, nodeID1, time.Now().Add(-1*time.Hour))

	// identity2 with valid cert
	identity2 := generateTestIdentity(t, nodeID2, time.Now().Add(24*time.Hour))

	cache.Add(identity1)
	cache.Add(identity2)
	assert.Equal(t, 2, cache.Size())

	// Evict expired
	evicted := cache.EvictExpired()
	assert.Equal(t, 1, evicted) // Only identity1
	assert.Equal(t, 1, cache.Size())

	// identity2 should still be present
	assert.NotNil(t, cache.Get(nodeID2))
}

func TestPeerIdentityCache_ConcurrentAccess(t *testing.T) {
	cache := NewPeerIdentityCache(1000, 1*time.Hour)

	// Add 100 identities concurrently
	done := make(chan bool, 100)
	for i := 0; i < 100; i++ {
		go func() {
			nodeID := generateTestNodeID(t)
			identity := generateTestIdentity(t, nodeID, time.Now().Add(24*time.Hour))
			cache.Add(identity)
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 100; i++ {
		<-done
	}

	assert.Equal(t, 100, cache.Size())
}

func TestPeerIdentityCache_ConcurrentReadWrite(t *testing.T) {
	cache := NewPeerIdentityCache(1000, 1*time.Hour)

	// Pre-populate cache
	nodeIDs := make([]gossip.NodeID, 50)
	for i := 0; i < 50; i++ {
		nodeID := generateTestNodeID(t)
		nodeIDs[i] = nodeID
		identity := generateTestIdentity(t, nodeID, time.Now().Add(24*time.Hour))
		cache.Add(identity)
	}

	// Concurrent reads and writes
	done := make(chan bool, 100)

	// 50 readers
	for i := 0; i < 50; i++ {
		go func(idx int) {
			cache.Get(nodeIDs[idx%50])
			done <- true
		}(i)
	}

	// 50 writers
	for i := 0; i < 50; i++ {
		go func() {
			nodeID := generateTestNodeID(t)
			identity := generateTestIdentity(t, nodeID, time.Now().Add(24*time.Hour))
			cache.Add(identity)
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 100; i++ {
		<-done
	}

	assert.GreaterOrEqual(t, cache.Size(), 50) // At least original entries
}

func TestLRUList_PushFront(t *testing.T) {
	list := &lruList{}

	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)

	node1 := list.pushFront(nodeID1)
	assert.Equal(t, 1, list.size)
	assert.Equal(t, node1, list.head)
	assert.Equal(t, node1, list.tail)

	node2 := list.pushFront(nodeID2)
	assert.Equal(t, 2, list.size)
	assert.Equal(t, node2, list.head)
	assert.Equal(t, node1, list.tail)
}

func TestLRUList_Remove(t *testing.T) {
	list := &lruList{}

	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)
	nodeID3 := generateTestNodeID(t)

	node1 := list.pushFront(nodeID1)
	node2 := list.pushFront(nodeID2)
	node3 := list.pushFront(nodeID3)

	// Remove middle node
	list.remove(node2)
	assert.Equal(t, 2, list.size)
	assert.Equal(t, node3, list.head)
	assert.Equal(t, node1, list.tail)

	// Remove head
	list.remove(node3)
	assert.Equal(t, 1, list.size)
	assert.Equal(t, node1, list.head)
	assert.Equal(t, node1, list.tail)

	// Remove tail (last node)
	list.remove(node1)
	assert.Equal(t, 0, list.size)
	assert.Nil(t, list.head)
	assert.Nil(t, list.tail)
}

func TestLRUList_MoveToFront(t *testing.T) {
	list := &lruList{}

	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)
	nodeID3 := generateTestNodeID(t)

	node1 := list.pushFront(nodeID1)
	node2 := list.pushFront(nodeID2)
	node3 := list.pushFront(nodeID3)

	// Move tail to front
	list.moveToFront(node1)
	assert.Equal(t, node1, list.head)
	assert.Equal(t, node2, list.tail)

	// Move already-front node (should be no-op)
	list.moveToFront(node1)
	assert.Equal(t, node1, list.head)
	assert.Equal(t, node2, list.tail)

	_ = node3 // Avoid unused variable
}
