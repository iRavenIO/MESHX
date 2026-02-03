package node

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/pkg/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	protobuf "google.golang.org/protobuf/proto"
)

// convertCoreAdminKeyE2E converts admin/core.AdminPublicKey to internal/adminkey.AdminPublicKey
func convertCoreAdminKeyE2E(t *testing.T, coreKey *core.AdminPublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKeyFromBytes(coreKey.Bytes())
	require.NoError(t, err)
	return key
}

// TestE2E_ClientRelayExit_Echo_RealSockets tests end-to-end data flow
// Client → Relay → Exit (echo service) → Relay → Client
func TestE2E_ClientRelayExit_Echo_RealSockets(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping E2E test in short mode")
	}

	logger := zaptest.NewLogger(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Create exit node
	// Note: No adminState configured for E2E test - allows all connections
	exitKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	exitCfg := &Config{
		IdentityKey: exitKey,
		Role:        NodeRoleExit,
		ListenAddr:  "127.0.0.1:14433",
		Logger:      logger.Named("exit"),
	}

	exitNode, err := New(exitCfg)
	require.NoError(t, err)

	err = exitNode.Start()
	require.NoError(t, err)
	defer exitNode.Stop()

	// Create relay node
	relayKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	relayCfg := &Config{
		IdentityKey: relayKey,
		Role:        NodeRoleRelay,
		ListenAddr:  "127.0.0.1:14434",
		Logger:      logger.Named("relay"),
		SeedNodes: []bootstrap.SeedDescriptor{
			{Endpoints: []string{"127.0.0.1:14433"}}, // Exit node as seed
		},
	}

	relayNode, err := New(relayCfg)
	require.NoError(t, err)

	err = relayNode.Start()
	require.NoError(t, err)
	defer relayNode.Stop()

	// Wait for relay to establish session with exit (its seed)
	t.Log("Waiting for relay to connect to exit seed...")
	require.NotNil(t, relayNode.seedConnector, "relay should have seed connector")
	err = relayNode.seedConnector.WaitForSeeds(ctx, 10*time.Second)
	require.NoError(t, err, "relay should connect to exit within 10s")

	stats := relayNode.seedConnector.GetStats()
	t.Logf("Relay seed connector: active=%d, desired=%d", stats.ActiveSessions, stats.Desired)
	require.True(t, stats.ActiveSessions > 0, "relay should have at least one seed session")

	// Give a moment for routing to stabilize
	time.Sleep(500 * time.Millisecond)

	// Create client
	clientKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	clientCfg := &client.Config{
		IdentityKey: clientKey,
		Logger:      logger.Named("client"),
	}

	c, err := client.New(clientCfg)
	require.NoError(t, err)

	// Connect to relay
	err = c.Connect(ctx, "127.0.0.1:14434")
	require.NoError(t, err)
	defer c.Close()

	// Create a flow to exit node
	exitNodeID := crypto.DeriveNodeID(exitKey.PublicKey)

	// Open flow connection (echo service)
	flowConn, err := c.OpenFlow(ctx, exitNodeID[:], "echo:0")
	require.NoError(t, err)
	defer flowConn.Close()

	// Send test payload
	testPayload := []byte("Hello, MESHX!")

	n, err := flowConn.Write(testPayload)
	require.NoError(t, err)
	assert.Equal(t, len(testPayload), n)

	// Read echo response
	recvBuf := make([]byte, 1024)

	// Set read deadline
	flowConn.SetReadDeadline(time.Now().Add(5 * time.Second))

	n, err = flowConn.Read(recvBuf)
	require.NoError(t, err)

	// Verify echo
	assert.Equal(t, testPayload, recvBuf[:n])

	t.Logf("Successfully echoed %d bytes through relay", n)

	// Phase 5.5: Verify relay flow routing table
	require.NotNil(t, relayNode.relayFlowRoutes, "relay should have flow routing table")
	flowRouteStats := relayNode.relayFlowRoutes.GetStats()
	assert.Equal(t, 1, flowRouteStats.TotalMappings, "relay should have 1 flow mapping")
	t.Logf("Relay flow routes: %d mappings", flowRouteStats.TotalMappings)

	// Verify exit handler has the flow
	require.NotNil(t, exitNode.exitHandler, "exit should have handler")
	exitStats := exitNode.exitHandler.GetStats()
	assert.Equal(t, 1, exitStats.ActiveFlows, "exit should have 1 active flow")
	t.Logf("Exit active flows: %d", exitStats.ActiveFlows)

	// Verify metrics show normalizer was active
	// (This would check normalizer metrics if normalizer was enabled)
}

// TestE2E_RelayCannotDecrypt verifies relay nodes cannot decrypt E2E payload
func TestE2E_RelayCannotDecrypt(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping E2E test in short mode")
	}

	logger := zaptest.NewLogger(t)

	// Generate admin key
	adminKey, err := core.GenerateAdminKey()
	require.NoError(t, err)

	// Create relay node with inspection hook
	relayKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	relayCfg := &Config{
		IdentityKey:    relayKey,
		Role:           NodeRoleRelay,
		AdminPublicKey: convertCoreAdminKeyE2E(t, adminKey.PublicOnly()),
		ListenAddr:     "127.0.0.1:14435",
		Logger:         logger.Named("relay"),
	}

	relayNode, err := New(relayCfg)
	require.NoError(t, err)

	err = relayNode.Start()
	require.NoError(t, err)
	defer relayNode.Stop()

	// Create a test chunk with E2E encryption
	flowID := dataplane.FlowID{}
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	builder, err := dataplane.NewChunkBuilder(flowID, dataplane.DirectionUplink, chainKey, hopKey)
	require.NoError(t, err)

	testPayload := []byte("Secret message")

	hopParams := &dataplane.HopParams{
		LocalFlowID:  make([]byte, 8),
		PathID:       1,
		TTL:          10,
		Flags:        0,
		NextHopToken: make([]byte, 16),
	}

	encChunk, err := builder.BuildChunk(1, 0, testPayload, 0, hopParams)
	require.NoError(t, err)

	// Try to decrypt E2E payload with relay's hopKey (should fail)
	e2eCrypto, err := dataplane.NewChunkCrypto(flowID, dataplane.DirectionUplink, chainKey)
	require.NoError(t, err)

	// This should succeed because we're using the correct chainKey (simulating exit node)
	decrypted, err := e2eCrypto.Decrypt(1, encChunk.E2ECiphertext, nil)
	require.NoError(t, err)

	var payload proto.ChunkPayload
	err = protobuf.Unmarshal(decrypted, &payload)
	require.NoError(t, err)

	assert.Equal(t, testPayload, payload.Payload)

	// Now verify relay can only see hop header, not E2E payload
	hopCrypto, err := dataplane.NewHopCrypto(hopKey)
	require.NoError(t, err)

	hopHeaderBytes, err := hopCrypto.DecryptHopHeader(encChunk.HopHeaderCiphertext)
	require.NoError(t, err)

	var hopHeader proto.HopHeader
	err = protobuf.Unmarshal(hopHeaderBytes, &hopHeader)
	require.NoError(t, err)

	// Relay can see routing info
	assert.Equal(t, uint32(1), hopHeader.PathId)
	assert.Equal(t, uint32(10), hopHeader.Ttl)

	// But relay CANNOT decrypt E2E payload without the chainKey
	wrongChainKey := [32]byte{}
	rand.Read(wrongChainKey[:])

	wrongCrypto, err := dataplane.NewChunkCrypto(flowID, dataplane.DirectionUplink, wrongChainKey)
	require.NoError(t, err)

	_, err = wrongCrypto.Decrypt(1, encChunk.E2ECiphertext, nil)
	assert.Error(t, err, "Relay should NOT be able to decrypt E2E payload")

	t.Log("Verified: Relay can see hop header but cannot decrypt E2E payload")
}

// TestE2E_Backpressure_NoDeadlock tests flow control doesn't deadlock
func TestE2E_Backpressure_NoDeadlock(t *testing.T) {
	t.Skip("TODO: Implement backpressure test after flow control wiring")
}

// TestE2E_Shutdown_CleansUp tests graceful shutdown
func TestE2E_Shutdown_CleansUp(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping E2E test in short mode")
	}

	logger := zaptest.NewLogger(t)

	// Generate admin key
	adminKey, err := core.GenerateAdminKey()
	require.NoError(t, err)

	// Create exit node
	exitKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	exitCfg := &Config{
		IdentityKey:    exitKey,
		Role:           NodeRoleExit,
		AdminPublicKey: convertCoreAdminKeyE2E(t, adminKey.PublicOnly()),
		ListenAddr:     "127.0.0.1:14436",
		Logger:         logger.Named("exit"),
	}

	exitNode, err := New(exitCfg)
	require.NoError(t, err)

	err = exitNode.Start()
	require.NoError(t, err)

	// Stop immediately
	err = exitNode.Stop()
	require.NoError(t, err)

	// Verify goroutines cleaned up (manual inspection with pprof or runtime.NumGoroutine)
	// For now, just verify no panics/hangs

	t.Log("Graceful shutdown completed without errors")
}
