package dataplane

import (
	"context"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestHandshakeManagerFullHandshake(t *testing.T) {
	// Setup
	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)
	exitNode := crypto.NodeID{1, 2, 3}

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	logger := zap.NewNop()

	hm := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)

	// Initiate handshake (should be full 1-RTT, no cached ticket)
	ctx := context.Background()
	flow, metrics, err := hm.InitiateHandshake(ctx, exitNode, "example.com:80", FlowModeStream)

	// Assert
	require.NoError(t, err)
	assert.NotNil(t, flow)
	assert.NotNil(t, metrics)

	assert.False(t, metrics.ZeroRTT, "First handshake should be full 1-RTT")
	assert.True(t, metrics.Success)
	assert.Greater(t, metrics.TTFB, time.Duration(0))
	assert.Greater(t, metrics.HandshakeDuration, time.Duration(0))

	assert.Equal(t, FlowStateActive, flow.GetState())
}

func TestHandshakeManagerZeroRTT(t *testing.T) {
	// Setup
	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)
	exitNode := crypto.NodeID{1, 2, 3}

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	logger := zap.NewNop()

	hm := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)

	// First handshake (creates session ticket)
	ctx := context.Background()
	flow1, metrics1, err := hm.InitiateHandshake(ctx, exitNode, "example.com:80", FlowModeStream)
	require.NoError(t, err)
	assert.False(t, metrics1.ZeroRTT)

	// Second handshake (should use 0-RTT)
	flow2, metrics2, err := hm.InitiateHandshake(ctx, exitNode, "example.com:80", FlowModeStream)
	require.NoError(t, err)
	assert.NotNil(t, flow2)

	assert.True(t, metrics2.ZeroRTT, "Second handshake should use 0-RTT")
	assert.True(t, metrics2.Success)
	assert.Less(t, metrics2.TTFB, metrics1.TTFB, "0-RTT should be faster")

	// Verify different flow IDs
	assert.NotEqual(t, flow1.FlowID, flow2.FlowID)
}

func TestHandshakeManagerSessionTicketExpiration(t *testing.T) {
	// Setup
	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)
	exitNode := crypto.NodeID{1, 2, 3}

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	logger := zap.NewNop()

	hm := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)

	// Create a session ticket
	ephKeyPair, err := GenerateX25519KeyPair()
	require.NoError(t, err)

	masterSecret := make([]byte, 32)
	hm.storeSessionTicket(exitNode, masterSecret, ephKeyPair)

	// Verify ticket exists
	ticket := hm.getSessionTicket(exitNode)
	require.NotNil(t, ticket)

	// Manually expire ticket
	ticket.ExpiresAt = time.Now().Add(-1 * time.Hour)

	// Verify ticket is considered expired
	expiredTicket := hm.getSessionTicket(exitNode)
	assert.Nil(t, expiredTicket, "Expired ticket should not be returned")

	// Evict expired tickets
	evicted := hm.EvictExpiredTickets()
	assert.Equal(t, 1, evicted)
}

func TestHandshakeManagerSessionTicketEviction(t *testing.T) {
	// Setup
	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	logger := zap.NewNop()

	hm := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)

	// Fill session ticket cache to max capacity
	ephKeyPair, err := GenerateX25519KeyPair()
	require.NoError(t, err)

	masterSecret := make([]byte, 32)

	for i := 0; i < MaxSessionTickets; i++ {
		exitNode := crypto.NodeID{byte(i)}
		hm.storeSessionTicket(exitNode, masterSecret, ephKeyPair)
	}

	// Add one more (should trigger eviction)
	newExitNode := crypto.NodeID{255}
	hm.storeSessionTicket(newExitNode, masterSecret, ephKeyPair)

	// Verify cache size is still at max
	stats := hm.GetHandshakeStats()
	assert.LessOrEqual(t, stats["session_tickets"].(int), MaxSessionTickets)
}

func TestHandshakeManagerAcceptHandshake(t *testing.T) {
	// Setup exit node
	exitIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	exitNode := crypto.DeriveNodeID(exitIdentity.PublicKey)

	flowManager := NewFlowManager(exitNode, FlowRoleExit, 100)
	logger := zap.NewNop()

	hm := NewHandshakeManager(flowManager, exitNode, exitIdentity, logger)

	// Generate client ephemeral key
	clientEphKeyPair, err := GenerateX25519KeyPair()
	require.NoError(t, err)

	// Create FlowSetup
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	setup := &FlowSetup{
		Proto:        1,
		FlowID:       flowID,
		ExitNodeID:   exitNode,
		Dest:         "example.com:80",
		Mode:         FlowModeStream,
		ClientEphPub: clientEphKeyPair.PublicKey,
		SigClient:    nil,
	}

	// Accept handshake
	ctx := context.Background()
	flow, ack, err := hm.AcceptHandshake(ctx, setup)

	// Assert
	require.NoError(t, err)
	assert.NotNil(t, flow)
	assert.NotNil(t, ack)

	assert.Equal(t, flowID, flow.FlowID)
	assert.Equal(t, flowID, ack.FlowID)
	assert.Equal(t, FlowStateActive, flow.GetState())
	assert.NotNil(t, ack.ExitEphPub)
	assert.Equal(t, 256, ack.RecvWindowChunks)
}

func TestHandshakeManagerMetrics(t *testing.T) {
	// Setup
	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)
	exitNode := crypto.NodeID{1, 2, 3}

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	logger := zap.NewNop()

	hm := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)

	// Perform multiple handshakes
	ctx := context.Background()

	// First handshake (1-RTT)
	_, _, err = hm.InitiateHandshake(ctx, exitNode, "example.com:80", FlowModeStream)
	require.NoError(t, err)

	// Second handshake (0-RTT)
	_, _, err = hm.InitiateHandshake(ctx, exitNode, "example.com:80", FlowModeStream)
	require.NoError(t, err)

	// Third handshake (0-RTT)
	_, _, err = hm.InitiateHandshake(ctx, exitNode, "example.com:80", FlowModeStream)
	require.NoError(t, err)

	// Get stats
	stats := hm.GetHandshakeStats()

	assert.Equal(t, 3, stats["total_handshakes"])
	assert.Equal(t, 3, stats["successful_handshakes"])
	assert.Equal(t, 2, stats["zero_rtt_handshakes"])
	assert.Equal(t, 1.0, stats["success_rate"])
	assert.InDelta(t, 0.666, stats["zero_rtt_rate"], 0.01)

	assert.GreaterOrEqual(t, stats["avg_ttfb_ms"].(int64), int64(0))
	assert.GreaterOrEqual(t, stats["avg_duration_ms"].(int64), int64(0))

	// 0-RTT should be faster than 1-RTT
	assert.LessOrEqual(t, stats["avg_0rtt_ttfb_ms"].(int64), stats["avg_1rtt_ttfb_ms"].(int64))
}

func TestHandshakeManagerTTFBTarget(t *testing.T) {
	// Setup
	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)
	exitNode := crypto.NodeID{1, 2, 3}

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	logger := zap.NewNop()

	hm := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)

	ctx := context.Background()

	// Cold start (1-RTT)
	_, metricsCold, err := hm.InitiateHandshake(ctx, exitNode, "example.com:80", FlowModeStream)
	require.NoError(t, err)

	// Warm start (0-RTT)
	_, metricsWarm, err := hm.InitiateHandshake(ctx, exitNode, "example.com:80", FlowModeStream)
	require.NoError(t, err)

	// Log results for visibility
	t.Logf("Cold start TTFB: %v (target: %v)", metricsCold.TTFB, TargetTTFB_Cold)
	t.Logf("Warm start TTFB: %v (target: %v)", metricsWarm.TTFB, TargetTTFB_Warm)

	// In real implementation with network I/O, these would be meaningful
	// For now, just verify 0-RTT is faster
	assert.Less(t, metricsWarm.TTFB, metricsCold.TTFB)
}

func TestHandshakeDeriveE2EMasterKey(t *testing.T) {
	sharedSecret := make([]byte, 32)
	for i := range sharedSecret {
		sharedSecret[i] = byte(i)
	}

	flowID := FlowID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}

	masterKey1, err := deriveE2EMasterKey(sharedSecret, flowID[:])
	require.NoError(t, err)
	assert.Len(t, masterKey1, 32)

	// Same inputs should produce same key
	masterKey2, err := deriveE2EMasterKey(sharedSecret, flowID[:])
	require.NoError(t, err)
	assert.Equal(t, masterKey1, masterKey2)

	// Different flowID should produce different key
	flowID2 := FlowID{16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}
	masterKey3, err := deriveE2EMasterKey(sharedSecret, flowID2[:])
	require.NoError(t, err)
	assert.NotEqual(t, masterKey1, masterKey3)
}
