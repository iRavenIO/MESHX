package dataplane

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/multipath"
	"github.com/iRavenIO/MESHX/internal/transport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestConnectionManagerGenerateCandidates(t *testing.T) {
	// Setup
	logger := zap.NewNop()
	pathCache := multipath.NewEnhancedPathCache()

	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	handshakeManager := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)
	cm := NewConnectionManager(handshakeManager, pathCache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Test 1: No cached paths (should generate default candidate)
	candidates := cm.generateCandidates(exitNode)
	assert.Len(t, candidates, 1, "Should generate default candidate when no paths cached")
	assert.Equal(t, transport.TransportQUIC, candidates[0].Transport)

	// Test 2: With cached paths
	path1 := &multipath.Path{
		ID:       multipath.PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
		Hops:     []crypto.NodeID{{4, 5, 6}},
	}
	path2 := &multipath.Path{
		ID:       multipath.PathID{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
		Hops:     []crypto.NodeID{{7, 8, 9}},
	}

	pathCache.AddPathWithMetrics(path1, 50*time.Millisecond, true)
	pathCache.AddPathWithMetrics(path2, 80*time.Millisecond, true)

	candidates = cm.generateCandidates(exitNode)
	assert.Greater(t, len(candidates), 1, "Should generate multiple candidates from cached paths")

	// Test 3: Verify candidate priorities
	// Primary path should have priority 1 (QUIC 0-RTT)
	assert.Equal(t, 1, candidates[0].Priority, "Primary candidate should have priority 1")
	assert.Equal(t, transport.TransportQUIC, candidates[0].Transport)
	assert.True(t, candidates[0].ZeroRTT)

	// Verify TCP fallbacks exist (lower priority)
	tcpCandidates := 0
	for _, c := range candidates {
		if c.Transport == transport.TransportTCP {
			tcpCandidates++
			assert.GreaterOrEqual(t, c.Priority, 10, "TCP fallback should have priority ≥10")
		}
	}
	assert.Greater(t, tcpCandidates, 0, "Should include TCP fallback candidates")
}

func TestConnectionManagerTransportPreference(t *testing.T) {
	// Setup
	logger := zap.NewNop()
	pathCache := multipath.NewEnhancedPathCache()

	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	handshakeManager := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)
	cm := NewConnectionManager(handshakeManager, pathCache, logger)

	// Test 1: Set preference
	cm.SetTransportPreference(PreferQUIC)
	// No error should occur

	cm.SetTransportPreference(OnlyTCP)
	// No error should occur

	// Test 2: Adapt based on failures
	recentFailures := []transport.TransportType{
		transport.TransportQUIC,
		transport.TransportQUIC,
		transport.TransportQUIC,
	}

	cm.AdaptTransportPreference(recentFailures)
	// Should switch to TCP-only (verified by logs in real implementation)
}

func TestConnectionManagerMetrics(t *testing.T) {
	// Setup
	logger := zap.NewNop()
	pathCache := multipath.NewEnhancedPathCache()

	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	handshakeManager := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)
	cm := NewConnectionManager(handshakeManager, pathCache, logger)

	// Record some metrics
	cm.recordMetrics(true, 100*time.Millisecond)
	cm.recordMetrics(true, 150*time.Millisecond)
	cm.recordMetrics(false, 0)

	// Get stats
	stats := cm.GetConnectionStats()

	assert.Equal(t, 3, stats["connect_attempts"])
	assert.Equal(t, 2, stats["connect_successes"])
	assert.Equal(t, 1, stats["connect_failures"])
	assert.InDelta(t, 0.666, stats["success_rate"], 0.01)
	assert.Greater(t, stats["avg_connect_time_ms"].(int64), int64(0))
}

func TestConnectionManagerConnectionTracking(t *testing.T) {
	// Setup
	logger := zap.NewNop()
	pathCache := multipath.NewEnhancedPathCache()

	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	handshakeManager := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)
	cm := NewConnectionManager(handshakeManager, pathCache, logger)

	exitNode1 := crypto.NodeID{1, 2, 3}

	// Create mock connections (in real implementation: actual net.Conn)
	// For now, use nil as placeholder

	// Test 1: GetConnection when none exists
	_, exists := cm.GetConnection(exitNode1)
	assert.False(t, exists)

	// Note: We can't test storeConnection/GetConnection with real net.Conn
	// without actual network setup. In integration tests, this would be tested.

	// Test 2: CloseAll
	cm.CloseAll()
	stats := cm.GetConnectionStats()
	assert.Equal(t, 0, stats["active_connections"])
}

func TestConnectionMetricsStructure(t *testing.T) {
	// Test ConnectionMetrics structure
	metrics := &ConnectionMetrics{
		ConnectTime:   100 * time.Millisecond,
		TransportUsed: transport.TransportQUIC,
		Endpoint:      "127.0.0.1:8080",
		ZeroRTT:       true,
		HandshakeMetrics: &HandshakeMetrics{
			TTFB:              50 * time.Millisecond,
			HandshakeDuration: 80 * time.Millisecond,
			ZeroRTT:           true,
			Success:           true,
		},
		CandidatesTriedCount: 3,
	}

	assert.NotNil(t, metrics)
	assert.Equal(t, transport.TransportQUIC, metrics.TransportUsed)
	assert.True(t, metrics.ZeroRTT)
	assert.True(t, metrics.HandshakeMetrics.Success)
	assert.Equal(t, 3, metrics.CandidatesTriedCount)
}

func TestTransportPreferenceTypes(t *testing.T) {
	// Test enum values
	assert.Equal(t, TransportPreference(0), PreferQUIC)
	assert.Equal(t, TransportPreference(1), PreferTCP)
	assert.Equal(t, TransportPreference(2), OnlyQUIC)
	assert.Equal(t, TransportPreference(3), OnlyTCP)
}

func TestConnectionManagerCandidatePriorityOrdering(t *testing.T) {
	// Setup
	logger := zap.NewNop()
	pathCache := multipath.NewEnhancedPathCache()

	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	handshakeManager := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)
	cm := NewConnectionManager(handshakeManager, pathCache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Add multiple paths with different RTTs
	path1 := &multipath.Path{
		ID:       multipath.PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}
	path2 := &multipath.Path{
		ID:       multipath.PathID{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}
	path3 := &multipath.Path{
		ID:       multipath.PathID{3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}

	// Path 1: best (lowest RTT)
	pathCache.AddPathWithMetrics(path1, 10*time.Millisecond, true)
	// Path 2: medium RTT
	pathCache.AddPathWithMetrics(path2, 50*time.Millisecond, true)
	// Path 3: worst RTT
	pathCache.AddPathWithMetrics(path3, 100*time.Millisecond, true)

	candidates := cm.generateCandidates(exitNode)

	// Verify priority ordering
	quicCandidates := make([]*transport.DialCandidate, 0)
	for _, c := range candidates {
		if c.Transport == transport.TransportQUIC {
			quicCandidates = append(quicCandidates, c)
		}
	}

	// Should have at least 3 QUIC candidates (one per path)
	assert.GreaterOrEqual(t, len(quicCandidates), 3)

	// Primary should have priority 1, secondary priority 2, tertiary priority 3
	priorityMap := make(map[int]int)
	for _, c := range quicCandidates {
		priorityMap[c.Priority]++
	}

	assert.Contains(t, priorityMap, 1, "Should have priority 1 candidate")
	assert.Contains(t, priorityMap, 2, "Should have priority 2 candidate")
	assert.Contains(t, priorityMap, 3, "Should have priority 3 candidate")
}

func TestConnectionManagerAverageConnectTimeEWMA(t *testing.T) {
	// Setup
	logger := zap.NewNop()
	pathCache := multipath.NewEnhancedPathCache()

	clientIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	clientNode := crypto.DeriveNodeID(clientIdentity.PublicKey)

	flowManager := NewFlowManager(clientNode, FlowRoleClient, 100)
	handshakeManager := NewHandshakeManager(flowManager, clientNode, clientIdentity, logger)
	cm := NewConnectionManager(handshakeManager, pathCache, logger)

	// Record metrics with known durations
	cm.recordMetrics(true, 100*time.Millisecond)
	stats1 := cm.GetConnectionStats()
	assert.Equal(t, int64(100), stats1["avg_connect_time_ms"])

	// Second measurement: EWMA should apply (α=0.125)
	cm.recordMetrics(true, 200*time.Millisecond)
	stats2 := cm.GetConnectionStats()

	// EWMA: new_avg = 100*(1-0.125) + 200*0.125 = 87.5 + 25 = 112.5ms
	assert.InDelta(t, 112.5, float64(stats2["avg_connect_time_ms"].(int64)), 1.0)
}
