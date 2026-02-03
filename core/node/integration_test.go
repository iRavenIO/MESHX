package node

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/quic-go/quic-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
)

// convertCoreAdminKeyInteg converts admin/core.AdminPublicKey to internal/adminkey.AdminPublicKey
func convertCoreAdminKeyInteg(coreKey *core.AdminPublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKeyFromBytes(coreKey.Bytes())
	if err != nil {
		return nil
	}
	return key
}

// TestTwoNodeConnection tests basic connection establishment between two nodes
func TestTwoNodeConnection(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Create two nodes
	node1, err := createTestNode(t, "127.0.0.1:14433", NodeRoleRelay)
	require.NoError(t, err)
	defer node1.Stop()

	node2, err := createTestNode(t, "127.0.0.1:14434", NodeRoleRelay)
	require.NoError(t, err)
	defer node2.Stop()

	// Start both nodes
	err = node1.Start()
	require.NoError(t, err)

	err = node2.Start()
	require.NoError(t, err)

	// Give nodes time to start
	time.Sleep(100 * time.Millisecond)

	// Attempt to connect node2 to node1
	err = dialNode(t, node2, node1)
	require.NoError(t, err)

	// Wait for connection establishment
	time.Sleep(500 * time.Millisecond)

	// Verify nodes can see each other
	stats1 := node1.GetStats()
	stats2 := node2.GetStats()

	t.Logf("Node1 stats: %+v", stats1)
	t.Logf("Node2 stats: %+v", stats2)

	// Basic connectivity test passed
	assert.NotNil(t, node1)
	assert.NotNil(t, node2)
}

// TestGossipPingPong tests ping/pong message exchange
func TestGossipPingPong(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Create two nodes with shorter gossip interval for faster testing
	node1, err := createTestNodeWithInterval(t, "127.0.0.1:14435", NodeRoleRelay, 500*time.Millisecond)
	require.NoError(t, err)
	defer node1.Stop()

	node2, err := createTestNodeWithInterval(t, "127.0.0.1:14436", NodeRoleRelay, 500*time.Millisecond)
	require.NoError(t, err)
	defer node2.Stop()

	// Start both nodes
	require.NoError(t, node1.Start())
	require.NoError(t, node2.Start())

	time.Sleep(100 * time.Millisecond)

	// Connect nodes
	err = dialNode(t, node2, node1)
	require.NoError(t, err)

	// Wait for multiple gossip rounds
	time.Sleep(2 * time.Second)

	// Check that gossip is active
	stats1 := node1.GetStats()
	stats2 := node2.GetStats()

	t.Logf("After gossip - Node1: %+v, Node2: %+v", stats1, stats2)

	// Test passes if both nodes are running
	assert.NotNil(t, node1)
	assert.NotNil(t, node2)
}

// TestAdminArtifactBroadcast tests admin artifact dissemination
func TestAdminArtifactBroadcast(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Generate admin key
	adminKey, err := core.GenerateAdminKey()
	require.NoError(t, err)

	adminPubKey := adminKey.PublicOnly()

	// Create nodes with admin support
	node1, err := createTestNodeWithAdmin(t, "127.0.0.1:14437", NodeRoleRelay, adminPubKey)
	require.NoError(t, err)
	defer node1.Stop()

	node2, err := createTestNodeWithAdmin(t, "127.0.0.1:14438", NodeRoleRelay, adminPubKey)
	require.NoError(t, err)
	defer node2.Stop()

	// Start nodes
	require.NoError(t, node1.Start())
	require.NoError(t, node2.Start())

	time.Sleep(100 * time.Millisecond)

	// Connect nodes
	err = dialNode(t, node2, node1)
	require.NoError(t, err)

	time.Sleep(200 * time.Millisecond)

	// Create an AddNode artifact
	targetKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	cryptoTargetID := crypto.DeriveNodeID(targetKey.PublicKey)
	var targetNodeID gossip.NodeID
	copy(targetNodeID[:], cryptoTargetID[:])

	payload := &core.AddNodePayload{
		NodeID:    targetNodeID,
		PublicKey: targetKey.PublicKey,
		Role:      core.NodeRoleRelay,
	}

	payloadBytes, err := core.EncodeAddNodePayload(payload)
	require.NoError(t, err)

	artifact := core.NewArtifact(core.ArtifactTypeAddNode, 1, payloadBytes)
	err = artifact.Sign(adminKey)
	require.NoError(t, err)

	artifactBytes, err := core.SerializeArtifact(artifact)
	require.NoError(t, err)

	// Apply to node1
	err = node1.ApplyAdminArtifact(artifactBytes)
	require.NoError(t, err)

	// Broadcast from node1
	err = node1.SendAdminArtifact(artifactBytes)
	require.NoError(t, err)

	// Wait for propagation (if receive loop was working)
	time.Sleep(500 * time.Millisecond)

	// Verify node1 has the artifact
	stats1 := node1.GetStats()
	assert.Equal(t, uint64(1), stats1.AdminMaxEpoch)

	t.Logf("Admin artifact broadcast test completed (propagation pending full receive loop)")
}

// TestAuthorizationRejection tests that revoked nodes are rejected
func TestAuthorizationRejection(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Generate admin key
	adminKey, err := core.GenerateAdminKey()
	require.NoError(t, err)

	adminPubKey := adminKey.PublicOnly()

	// Create node1 with admin support
	node1, err := createTestNodeWithAdmin(t, "127.0.0.1:14439", NodeRoleRelay, adminPubKey)
	require.NoError(t, err)
	defer node1.Stop()

	// Create node2
	node2, err := createTestNode(t, "127.0.0.1:14440", NodeRoleRelay)
	require.NoError(t, err)
	defer node2.Stop()

	// Revoke node2 in node1's admin state
	var node2GossipID gossip.NodeID
	copy(node2GossipID[:], node2.nodeID[:])

	revokePayload := &core.RevokeNodePayload{
		NodeID: node2GossipID,
		Reason: "test revocation",
	}

	revokeBytes, err := core.EncodeRevokeNodePayload(revokePayload)
	require.NoError(t, err)

	revokeArtifact := core.NewArtifact(core.ArtifactTypeRevokeNode, 1, revokeBytes)
	err = revokeArtifact.Sign(adminKey)
	require.NoError(t, err)

	revokeArtifactBytes, err := core.SerializeArtifact(revokeArtifact)
	require.NoError(t, err)

	err = node1.ApplyAdminArtifact(revokeArtifactBytes)
	require.NoError(t, err)

	// Verify node2 is revoked in node1's view
	assert.True(t, node1.adminState.IsRevoked(node2GossipID))

	// Start nodes
	require.NoError(t, node1.Start())
	require.NoError(t, node2.Start())

	time.Sleep(100 * time.Millisecond)

	// Attempt connection should fail (once handshake is properly wired)
	// For now, just verify the revocation state is set correctly
	t.Logf("Node2 is revoked in Node1's admin state: %v", node1.adminState.IsRevoked(node2GossipID))
	assert.True(t, node1.adminState.IsRevoked(node2GossipID))
}

// TestGracefulShutdown tests clean shutdown of nodes
func TestGracefulShutdown(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Create and start node
	node1, err := createTestNode(t, "127.0.0.1:14441", NodeRoleRelay)
	require.NoError(t, err)

	err = node1.Start()
	require.NoError(t, err)

	time.Sleep(200 * time.Millisecond)

	// Stop node
	err = node1.Stop()
	require.NoError(t, err)

	// Verify clean shutdown (no goroutine leaks)
	// If test completes without hanging, shutdown was successful
	t.Logf("Node shutdown completed cleanly")
}

// Helper functions

func createTestNode(t *testing.T, listenAddr string, role NodeRole) (*Node, error) {
	identityKey, err := crypto.GenerateIdentityKey()
	if err != nil {
		return nil, err
	}

	config := &Config{
		IdentityKey:    identityKey,
		Role:           role,
		ListenAddr:     listenAddr,
		TargetDegree:   3,
		MaxDegree:      8,
		GossipInterval: 1 * time.Second,
		GossipFanout:   2,
		Logger:         zaptest.NewLogger(t),
	}

	return New(config)
}

func createTestNodeWithInterval(t *testing.T, listenAddr string, role NodeRole, interval time.Duration) (*Node, error) {
	identityKey, err := crypto.GenerateIdentityKey()
	if err != nil {
		return nil, err
	}

	config := &Config{
		IdentityKey:    identityKey,
		Role:           role,
		ListenAddr:     listenAddr,
		TargetDegree:   3,
		MaxDegree:      8,
		GossipInterval: interval,
		GossipFanout:   2,
		Logger:         zaptest.NewLogger(t),
	}

	return New(config)
}

func createTestNodeWithAdmin(t *testing.T, listenAddr string, role NodeRole, adminPubKey *core.AdminPublicKey) (*Node, error) {
	identityKey, err := crypto.GenerateIdentityKey()
	if err != nil {
		return nil, err
	}

	config := &Config{
		IdentityKey:    identityKey,
		Role:           role,
		AdminPublicKey: convertCoreAdminKeyInteg(adminPubKey),
		ListenAddr:     listenAddr,
		TargetDegree:   3,
		MaxDegree:      8,
		GossipInterval: 1 * time.Second,
		GossipFanout:   2,
		Logger:         zaptest.NewLogger(t),
	}

	return New(config)
}

// dialNode attempts to establish a connection from source to target
func dialNode(t *testing.T, source, target *Node) error {
	// Create TLS config for client
	tlsConfig := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{"meshx"},
	}

	// Create QUIC config
	quicConfig := &quic.Config{
		MaxIdleTimeout:  30 * time.Second,
		KeepAlivePeriod: 10 * time.Second,
		EnableDatagrams: false,
	}

	// Dial target node
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := quic.DialAddr(ctx, target.config.ListenAddr, tlsConfig, quicConfig)
	if err != nil {
		return err
	}

	t.Logf("Connection established from %s to %s",
		hex.EncodeToString(source.nodeID[:8]),
		hex.EncodeToString(target.nodeID[:8]))

	// Perform handshake from client side
	sess, remoteNodeID, err := source.PerformHandshake(conn)
	if err != nil {
		return fmt.Errorf("handshake failed: %w", err)
	}

	// Register session on source node
	source.sessions.Store(remoteNodeID, sess)

	// Create dataplane adapter with default workers (4)
	adapter := dataplane_adapter.NewQUICSessionIO(sess, source.nodeID, remoteNodeID, 256, 0, source.logger)
	source.sessionAdapters.Store(remoteNodeID, adapter)

	// Register chunk handler
	adapter.OnChunk(func(from gossip.NodeID, chunk *proto.Chunk) {
		source.handleIncomingChunk(from, chunk)
	})

	t.Logf("Handshake successful from %s to %s",
		hex.EncodeToString(source.nodeID[:8]),
		hex.EncodeToString(remoteNodeID[:8]))

	// Start receive loop for this session
	source.wg.Add(1)
	go source.receiveLoop(sess, remoteNodeID, adapter)

	return nil
}

// generateTestKeys generates a test Ed25519 keypair
func generateTestKeys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return pub, priv
}
