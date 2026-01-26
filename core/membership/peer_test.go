package membership

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// ===========================
// Peer Tests
// ===========================

func TestNewPeer(t *testing.T) {
	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	publicKey := make([]byte, 32)
	rand.Read(publicKey)

	peer := NewPeer(nodeID, publicKey)

	require.NotNil(t, peer)
	assert.Equal(t, nodeID, peer.NodeID)
	assert.Equal(t, publicKey, peer.PublicKey)
	assert.Equal(t, PeerCandidate, peer.State)
	assert.Equal(t, 0, peer.ReputationScore)
	assert.Equal(t, uint64(0), peer.Incarnation)
}

func TestPeer_UpdateState(t *testing.T) {
	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	peer := NewPeer(nodeID, nil)
	assert.Equal(t, PeerCandidate, peer.GetState())

	// Transition to Authenticated
	peer.UpdateState(PeerAuthenticated)
	assert.Equal(t, PeerAuthenticated, peer.GetState())

	// Transition to Healthy
	peer.UpdateState(PeerHealthy)
	assert.Equal(t, PeerHealthy, peer.GetState())

	// Transition to Suspect
	peer.UpdateState(PeerSuspect)
	assert.Equal(t, PeerSuspect, peer.GetState())

	// Transition to Failed
	peer.UpdateState(PeerFailed)
	assert.Equal(t, PeerFailed, peer.GetState())
}

func TestPeer_MarkSeen(t *testing.T) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)

	initialTime := peer.LastSeen
	time.Sleep(10 * time.Millisecond)

	peer.MarkSeen()

	assert.True(t, peer.LastSeen.After(initialTime))
}

func TestPeer_MarkPongReceived(t *testing.T) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)
	peer.UpdateState(PeerSuspect)

	rtt := 50 * time.Millisecond
	peer.MarkPongReceived(rtt)

	assert.Equal(t, rtt, peer.RTT)
	assert.Equal(t, PeerHealthy, peer.GetState()) // Should transition Suspect → Healthy
}

func TestPeer_Incarnation(t *testing.T) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)

	assert.Equal(t, uint64(0), peer.GetIncarnation())

	inc1 := peer.IncrementIncarnation()
	assert.Equal(t, uint64(1), inc1)
	assert.Equal(t, uint64(1), peer.GetIncarnation())

	inc2 := peer.IncrementIncarnation()
	assert.Equal(t, uint64(2), inc2)
	assert.Equal(t, uint64(2), peer.GetIncarnation())
}

func TestPeer_Endpoints(t *testing.T) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)

	// Add endpoints
	peer.AddEndpoint("10.0.0.1:8000")
	peer.AddEndpoint("10.0.0.2:8000")

	endpoints := peer.GetEndpoints()
	assert.Len(t, endpoints, 2)
	assert.Contains(t, endpoints, "10.0.0.1:8000")
	assert.Contains(t, endpoints, "10.0.0.2:8000")

	// Adding duplicate should be ignored
	peer.AddEndpoint("10.0.0.1:8000")
	endpoints = peer.GetEndpoints()
	assert.Len(t, endpoints, 2)
}

func TestPeer_Reputation(t *testing.T) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)

	assert.Equal(t, 0, peer.GetReputation())

	// Increase reputation
	peer.AdjustReputation(10)
	assert.Equal(t, 10, peer.GetReputation())

	// Decrease reputation
	peer.AdjustReputation(-5)
	assert.Equal(t, 5, peer.GetReputation())

	// Test upper bound (max 100)
	peer.AdjustReputation(200)
	assert.Equal(t, 100, peer.GetReputation())

	// Test lower bound (min -100)
	peer.AdjustReputation(-300)
	assert.Equal(t, -100, peer.GetReputation())
}

func TestPeer_IsSuspicious(t *testing.T) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)
	peer.UpdateState(PeerHealthy)

	// No ping sent yet
	assert.False(t, peer.IsSuspicious(1*time.Second))

	// Send ping
	peer.MarkPingSent()

	// Immediately after ping, not suspicious
	assert.False(t, peer.IsSuspicious(1*time.Second))

	// Wait for timeout
	time.Sleep(10 * time.Millisecond)
	assert.True(t, peer.IsSuspicious(5*time.Millisecond))
}

func TestPeerState_String(t *testing.T) {
	assert.Equal(t, "Candidate", PeerCandidate.String())
	assert.Equal(t, "Authenticated", PeerAuthenticated.String())
	assert.Equal(t, "Healthy", PeerHealthy.String())
	assert.Equal(t, "Suspect", PeerSuspect.String())
	assert.Equal(t, "Failed", PeerFailed.String())
}

func TestPeer_ConcurrentAccess(t *testing.T) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)

	done := make(chan bool)

	// Concurrent state updates
	for i := 0; i < 10; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				peer.UpdateState(PeerHealthy)
				peer.GetState()
				peer.MarkSeen()
				peer.IncrementIncarnation()
			}
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	// No race conditions (verified by -race flag)
	assert.Equal(t, PeerHealthy, peer.GetState())
	assert.Equal(t, uint64(1000), peer.GetIncarnation())
}

func BenchmarkPeer_UpdateState(b *testing.B) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		peer.UpdateState(PeerHealthy)
	}
}

func BenchmarkPeer_MarkPongReceived(b *testing.B) {
	var nodeID gossip.NodeID
	peer := NewPeer(nodeID, nil)
	rtt := 50 * time.Millisecond

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		peer.MarkPongReceived(rtt)
	}
}
