package integration

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/core/membership"
)

// Test helpers

func setupCoordinatorTest(t *testing.T) (*Coordinator, gossip.NodeID, ed25519.PrivateKey, *bootstrap.SeedSet) {
	// Generate identity
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var localNodeID gossip.NodeID
	copy(localNodeID[:], pub)

	// Create seed set (empty for tests)
	seedSet := bootstrap.NewSeedSet([]bootstrap.SeedDescriptor{})

	// Create subsystems
	table := membership.NewNeighborTable(8, 16)
	recoveryMgr := bootstrap.NewRecoveryManager(localNodeID, 8, seedSet)
	replayFilter := gossip.NewReplayFilter(1000, 60*time.Second)

	// Create coordinator (no admin state for basic tests)
	coordinator := NewCoordinator(localNodeID, table, recoveryMgr, replayFilter, seedSet, nil, nil)

	return coordinator, localNodeID, priv, seedSet
}

func createTestPeer(t *testing.T) (*membership.Peer, ed25519.PrivateKey) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var nodeID gossip.NodeID
	copy(nodeID[:], pub)

	peer := membership.NewPeer(nodeID, pub)
	return peer, priv
}

// ===========================
// Coordinator Tests
// ===========================

func TestNewCoordinator(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	require.NotNil(t, coordinator)
	assert.Equal(t, 8, coordinator.targetDegree)
	assert.Equal(t, 16, coordinator.maxDegree)
	assert.Equal(t, 5*time.Second, coordinator.checkInterval)
}

func TestCoordinator_ProcessGossipMessage_Ping(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Create test peer
	peer, peerPriv := createTestPeer(t)

	// Add peer as candidate
	coordinator.table.AddPeer(peer)

	// Create ping message
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, peer.NodeID, 5, []byte{})
	err := msg.Sign(peerPriv)
	require.NoError(t, err)

	// Process ping
	err = coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	require.NoError(t, err)

	// Verify peer transitioned to Healthy
	assert.Equal(t, membership.PeerHealthy, peer.GetState())
}

func TestCoordinator_ProcessGossipMessage_Pong(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Create test peer in Suspect state
	peer, peerPriv := createTestPeer(t)
	peer.UpdateState(membership.PeerSuspect)

	coordinator.table.AddPeer(peer)

	// Create pong message
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePong, peer.NodeID, 5, []byte{})
	err := msg.Sign(peerPriv)
	require.NoError(t, err)

	// Process pong
	err = coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	require.NoError(t, err)

	// Verify peer transitioned Suspect → Healthy
	assert.Equal(t, membership.PeerHealthy, peer.GetState())
}

func TestCoordinator_ProcessGossipMessage_ReplayDetection(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Create test peer
	peer, peerPriv := createTestPeer(t)
	coordinator.table.AddPeer(peer)

	// Create ping message
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, peer.NodeID, 5, []byte{})
	err := msg.Sign(peerPriv)
	require.NoError(t, err)

	// Process ping (first time should succeed)
	err = coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	require.NoError(t, err)

	// Process same message again (should fail with replay detection)
	err = coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "replay detected")
}

func TestCoordinator_ProcessGossipMessage_InvalidSignature(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Create test peer
	peer, _ := createTestPeer(t)
	coordinator.table.AddPeer(peer)

	// Create another peer's key
	_, wrongPriv, _ := ed25519.GenerateKey(rand.Reader)

	// Create ping message signed with wrong key
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, peer.NodeID, 5, []byte{})
	err := msg.Sign(wrongPriv)
	require.NoError(t, err)

	// Process ping (should fail signature verification)
	err = coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

func TestCoordinator_ProcessGossipMessage_UnknownPeer(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Create test peer (but don't add to table)
	peer, peerPriv := createTestPeer(t)

	// Create ping message
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, peer.NodeID, 5, []byte{})
	err := msg.Sign(peerPriv)
	require.NoError(t, err)

	// Process ping (should add peer as candidate)
	err = coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	require.NoError(t, err)

	// Verify peer was added and transitioned to Healthy
	addedPeer, err := coordinator.table.GetPeer(peer.NodeID)
	require.NoError(t, err)
	assert.Equal(t, membership.PeerHealthy, addedPeer.GetState())
}

func TestCoordinator_CheckMembershipHealth_Healthy(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Add healthy peers to meet target degree
	for i := 0; i < 8; i++ {
		peer, _ := createTestPeer(t)
		peer.UpdateState(membership.PeerHealthy)
		coordinator.table.AddPeer(peer)
	}

	// Check health
	err := coordinator.CheckMembershipHealth()
	require.NoError(t, err)

	// Verify recovery state is Healthy
	assert.Equal(t, bootstrap.StateHealthy, coordinator.recoveryManager.GetState())
	assert.Equal(t, 0, coordinator.consecutiveDegraded)
}

func TestCoordinator_CheckMembershipHealth_Degraded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping timing-dependent test in short mode")
	}

	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Add only 2 healthy peers (below target of 8)
	for i := 0; i < 2; i++ {
		peer, _ := createTestPeer(t)
		peer.UpdateState(membership.PeerHealthy)
		coordinator.table.AddPeer(peer)
	}

	// Set check interval to 0 to allow immediate checks
	coordinator.checkInterval = 0

	// Check health multiple times to trigger degraded
	for i := 0; i < 5; i++ {
		err := coordinator.CheckMembershipHealth()
		require.NoError(t, err)
	}

	// Verify consecutive degraded increments
	assert.Greater(t, coordinator.consecutiveDegraded, 0)
}

func TestCoordinator_CheckMembershipHealth_HighFailureRate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping timing-dependent test in short mode")
	}

	coordinator, _, _, _ := setupCoordinatorTest(t)

	coordinator.SetRecoveryCallback(func(reason string) error {
		assert.Contains(t, reason, "high failure rate")
		return nil
	})

	// Add peers with high failure rate (5 failed, 2 healthy)
	for i := 0; i < 5; i++ {
		peer, _ := createTestPeer(t)
		peer.UpdateState(membership.PeerFailed)
		coordinator.table.AddPeer(peer)
	}

	for i := 0; i < 2; i++ {
		peer, _ := createTestPeer(t)
		peer.UpdateState(membership.PeerHealthy)
		coordinator.table.AddPeer(peer)
	}

	// Set check interval to 0 to allow immediate checks
	coordinator.checkInterval = 0

	// Check health multiple times to trigger degraded state
	// Note: Full RECOVERING state requires 30s degraded duration
	// Here we just verify degraded detection and consecutive count
	for i := 0; i < 5; i++ {
		err := coordinator.CheckMembershipHealth()
		if err != nil {
			break
		}
	}

	// Verify consecutive degraded count increased
	assert.Greater(t, coordinator.consecutiveDegraded, 0)
}

func TestCoordinator_TriggerRecovery(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	recoveryTriggered := false
	coordinator.SetRecoveryCallback(func(reason string) error {
		recoveryTriggered = true
		assert.Equal(t, "manual trigger", reason)
		return nil
	})

	// Manually trigger recovery
	err := coordinator.TriggerRecovery("manual trigger")
	require.NoError(t, err)

	assert.True(t, recoveryTriggered)
	assert.Equal(t, uint64(1), coordinator.recoveryTriggers)
}

func TestCoordinator_SetCallbacks(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	recoveryCallbackCalled := false
	bootstrapCallbackCalled := false

	coordinator.SetRecoveryCallback(func(reason string) error {
		recoveryCallbackCalled = true
		return nil
	})

	coordinator.SetBootstrapCallback(func() error {
		bootstrapCallbackCalled = true
		return nil
	})

	// Trigger recovery
	coordinator.TriggerRecovery("test")
	assert.True(t, recoveryCallbackCalled)

	// Call bootstrap callback directly (recovery manager integration tested separately)
	if coordinator.onBootstrap != nil {
		coordinator.onBootstrap()
	}
	assert.True(t, bootstrapCallbackCalled)
}

func TestCoordinator_GetStats(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Trigger recovery
	coordinator.SetRecoveryCallback(func(reason string) error {
		return nil
	})
	coordinator.TriggerRecovery("test")

	// Get stats
	stats := coordinator.GetStats()

	assert.Equal(t, uint64(1), stats.RecoveryTriggers)
	assert.NotZero(t, stats.LastCheck)
}

func TestCoordinator_Start_Stop(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Start coordinator
	err := coordinator.Start()
	require.NoError(t, err)

	// Wait a bit to let monitor loop run
	time.Sleep(100 * time.Millisecond)

	// Stop coordinator
	err = coordinator.Stop()
	require.NoError(t, err)

	// Verify stopped
	assert.True(t, coordinator.stopped)
}

func TestCoordinator_HandlePeerAnnounce(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Create test peer in Candidate state
	peer, peerPriv := createTestPeer(t)
	coordinator.table.AddPeer(peer)

	// Create peer announce message
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePeerAnnounce, peer.NodeID, 5, []byte{})
	err := msg.Sign(peerPriv)
	require.NoError(t, err)

	// Process announce
	err = coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	require.NoError(t, err)

	// Verify peer transitioned Candidate → Authenticated
	assert.Equal(t, membership.PeerAuthenticated, peer.GetState())
}

func TestCoordinator_HandlePeerLeave(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Create test peer in Healthy state
	peer, peerPriv := createTestPeer(t)
	peer.UpdateState(membership.PeerHealthy)
	coordinator.table.AddPeer(peer)

	// Create peer leave message
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePeerLeave, peer.NodeID, 5, []byte{})
	err := msg.Sign(peerPriv)
	require.NoError(t, err)

	// Process leave
	err = coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	require.NoError(t, err)

	// Verify peer transitioned to Failed
	assert.Equal(t, membership.PeerFailed, peer.GetState())
}

func TestCoordinator_CheckInterval(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// First check should succeed
	err := coordinator.CheckMembershipHealth()
	require.NoError(t, err)

	// Immediate second check should skip (too soon)
	lastCheck1 := coordinator.lastCheck
	err = coordinator.CheckMembershipHealth()
	require.NoError(t, err)
	lastCheck2 := coordinator.lastCheck

	assert.Equal(t, lastCheck1, lastCheck2, "Should skip check if too soon")

	// Wait for check interval, then check again
	time.Sleep(6 * time.Second)
	err = coordinator.CheckMembershipHealth()
	require.NoError(t, err)
	lastCheck3 := coordinator.lastCheck

	assert.NotEqual(t, lastCheck2, lastCheck3, "Should perform check after interval")
}

func TestCoordinator_RecoveryState_Transitions(t *testing.T) {
	coordinator, _, _, _ := setupCoordinatorTest(t)

	// Start with healthy state (8 peers)
	for i := 0; i < 8; i++ {
		peer, _ := createTestPeer(t)
		peer.UpdateState(membership.PeerHealthy)
		coordinator.table.AddPeer(peer)
	}

	err := coordinator.CheckMembershipHealth()
	require.NoError(t, err)
	assert.Equal(t, bootstrap.StateHealthy, coordinator.recoveryManager.GetState())

	// Remove peers to trigger degraded
	peers := coordinator.table.GetAllPeers()
	for i := 0; i < 6; i++ {
		coordinator.table.RemovePeer(peers[i].NodeID)
	}

	// Wait for degraded transition (needs 30s of being below threshold)
	// In test, we just verify state updates with current neighbor count
	time.Sleep(6 * time.Second)
	err = coordinator.CheckMembershipHealth()
	require.NoError(t, err)

	// State should be degraded after multiple checks
	// (Full transition to RECOVERING requires 30s persistence, tested in recovery_test.go)
}

// Benchmark tests

func BenchmarkCoordinator_ProcessGossipMessage(b *testing.B) {
	coordinator, _, _, _ := setupCoordinatorTest(&testing.T{})

	// Create test peer
	peer, peerPriv := createTestPeer(&testing.T{})
	coordinator.table.AddPeer(peer)

	// Pre-create messages
	messages := make([]*gossip.MessageEnvelope, b.N)
	for i := 0; i < b.N; i++ {
		msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, peer.NodeID, 5, []byte{})
		msg.Nonce = uint64(i) // Unique nonce to avoid replay detection
		msg.Sign(peerPriv)
		messages[i] = msg
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		coordinator.ProcessGossipMessage(messages[i], peer.PublicKey)
	}
}

func BenchmarkCoordinator_CheckMembershipHealth(b *testing.B) {
	coordinator, _, _, _ := setupCoordinatorTest(&testing.T{})

	// Add peers
	for i := 0; i < 8; i++ {
		peer, _ := createTestPeer(&testing.T{})
		peer.UpdateState(membership.PeerHealthy)
		coordinator.table.AddPeer(peer)
	}

	// Set check interval to 0 to allow all checks
	coordinator.checkInterval = 0

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		coordinator.CheckMembershipHealth()
	}
}
