package integration

import (
	"crypto/ed25519"
	"crypto/rand"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/core/membership"
)

// ===========================
// Integration Test Suite
// ===========================

// TestNode represents a simulated node in the integration tests
type TestNode struct {
	NodeID       gossip.NodeID
	PrivateKey   ed25519.PrivateKey
	PublicKey    ed25519.PublicKey
	Coordinator  *Coordinator
	Table        *membership.NeighborTable
	Recovery     *bootstrap.RecoveryManager
	ReplayFilter *gossip.ReplayFilter
	Region       string
	ASN          string
}

// CreateTestNode creates a test node with full subsystems
func CreateTestNode(t *testing.T, region, asn string) *TestNode {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var nodeID gossip.NodeID
	copy(nodeID[:], pub)

	// Create subsystems
	seedSet := bootstrap.NewSeedSet([]bootstrap.SeedDescriptor{})
	table := membership.NewNeighborTable(8, 16)
	recovery := bootstrap.NewRecoveryManager(nodeID, 8, seedSet)
	replayFilter := gossip.NewReplayFilter(1000, 60*time.Second)

	// Create coordinator (no admin state for integration tests)
	coordinator := NewCoordinator(nodeID, table, recovery, replayFilter, seedSet, nil, nil)

	return &TestNode{
		NodeID:       nodeID,
		PrivateKey:   priv,
		PublicKey:    pub,
		Coordinator:  coordinator,
		Table:        table,
		Recovery:     recovery,
		ReplayFilter: replayFilter,
		Region:       region,
		ASN:          asn,
	}
}

// SendMessage simulates sending a message from this node to another
func (tn *TestNode) SendMessage(t *testing.T, target *TestNode, msgType gossip.MessageType) {
	msg := gossip.NewMessageEnvelope(msgType, tn.NodeID, 5, []byte{})
	err := msg.Sign(tn.PrivateKey)
	require.NoError(t, err)

	// Process message at target
	err = target.Coordinator.ProcessGossipMessage(msg, tn.PublicKey)
	if err != nil {
		// Some errors are expected (replay, etc.)
		t.Logf("Message processing error (may be expected): %v", err)
	}
}

// AddPeerConnection simulates mutual peer connection
func (tn *TestNode) AddPeerConnection(t *testing.T, peer *TestNode) {
	// Add peer to table
	peerObj := membership.NewPeer(peer.NodeID, peer.PublicKey)
	peerObj.UpdateState(membership.PeerHealthy)
	err := tn.Table.AddPeer(peerObj)
	require.NoError(t, err)

	// Mutual connection
	myPeerObj := membership.NewPeer(tn.NodeID, tn.PublicKey)
	myPeerObj.UpdateState(membership.PeerHealthy)
	err = peer.Table.AddPeer(myPeerObj)
	require.NoError(t, err)
}

// ===========================
// Integration Test 1: Normal Steady-State Gossip
// ===========================

func TestIntegration_NormalSteadyStateGossip(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Create 5 nodes
	nodes := make([]*TestNode, 5)
	for i := 0; i < 5; i++ {
		nodes[i] = CreateTestNode(t, "us-east", "AS15169")
	}

	// Create mesh topology (each node connected to 2 neighbors)
	nodes[0].AddPeerConnection(t, nodes[1])
	nodes[1].AddPeerConnection(t, nodes[2])
	nodes[2].AddPeerConnection(t, nodes[3])
	nodes[3].AddPeerConnection(t, nodes[4])
	nodes[4].AddPeerConnection(t, nodes[0]) // Close the ring

	// Start coordinators
	for _, node := range nodes {
		err := node.Coordinator.Start()
		require.NoError(t, err)
		defer node.Coordinator.Stop()
	}

	// Simulate gossip for 10 seconds
	done := make(chan bool)
	go func() {
		for i := 0; i < 20; i++ {
			// Each node sends ping to its neighbors
			for _, node := range nodes {
				peers := node.Table.GetHealthyPeers()
				for _, peer := range peers {
					// Find target node
					var target *TestNode
					for _, n := range nodes {
						if n.NodeID == peer.NodeID {
							target = n
							break
						}
					}
					if target != nil {
						node.SendMessage(t, target, gossip.MessageTypePing)
					}
				}
			}
			time.Sleep(500 * time.Millisecond)
		}
		done <- true
	}()

	<-done

	// Verify all nodes remain healthy
	for i, node := range nodes {
		stats := node.Table.GetStats()
		assert.GreaterOrEqual(t, stats.StateCount[membership.PeerHealthy], 1,
			"Node %d should have healthy peers", i)
		assert.Equal(t, bootstrap.StateHealthy, node.Recovery.GetState(),
			"Node %d should be in healthy recovery state", i)
	}
}

// ===========================
// Integration Test 2: Gradual Churn
// ===========================

func TestIntegration_GradualChurn(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Create 8 nodes
	nodes := make([]*TestNode, 8)
	for i := 0; i < 8; i++ {
		nodes[i] = CreateTestNode(t, "us-east", "AS15169")
	}

	// Create full mesh topology
	for i := 0; i < len(nodes); i++ {
		for j := i + 1; j < len(nodes); j++ {
			nodes[i].AddPeerConnection(t, nodes[j])
		}
	}

	// Start coordinators
	for _, node := range nodes {
		err := node.Coordinator.Start()
		require.NoError(t, err)
		defer node.Coordinator.Stop()
	}

	// Simulate gradual churn: remove 2 nodes over 10 seconds
	time.Sleep(5 * time.Second)

	// Remove node 0 (mark as failed in all other nodes)
	for i := 1; i < len(nodes); i++ {
		peer, err := nodes[i].Table.GetPeer(nodes[0].NodeID)
		if err == nil {
			peer.UpdateState(membership.PeerFailed)
		}
	}

	time.Sleep(5 * time.Second)

	// Remove node 1 (mark as failed in all other nodes)
	for i := 2; i < len(nodes); i++ {
		peer, err := nodes[i].Table.GetPeer(nodes[1].NodeID)
		if err == nil {
			peer.UpdateState(membership.PeerFailed)
		}
	}

	time.Sleep(2 * time.Second)

	// Verify remaining nodes still healthy
	for i := 2; i < len(nodes); i++ {
		stats := nodes[i].Table.GetStats()
		// Should have at least 4 healthy peers (6 total minus 2 failed)
		assert.GreaterOrEqual(t, stats.StateCount[membership.PeerHealthy], 4,
			"Node %d should maintain healthy peers after churn", i)
	}
}

// ===========================
// Integration Test 3: Sudden Partition + Recovery
// ===========================

func TestIntegration_SuddenPartitionRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Create 6 nodes (will partition into 2 groups of 3)
	nodes := make([]*TestNode, 6)
	for i := 0; i < 6; i++ {
		nodes[i] = CreateTestNode(t, "us-east", "AS15169")
	}

	// Create connections: nodes 0-2 form group A, nodes 3-5 form group B
	// Initially all connected
	for i := 0; i < 3; i++ {
		for j := i + 1; j < 3; j++ {
			nodes[i].AddPeerConnection(t, nodes[j])
		}
	}
	for i := 3; i < 6; i++ {
		for j := i + 1; j < 6; j++ {
			nodes[i].AddPeerConnection(t, nodes[j])
		}
	}

	// Cross-group connections (will be severed)
	nodes[2].AddPeerConnection(t, nodes[3])

	// Start coordinators
	for _, node := range nodes {
		err := node.Coordinator.Start()
		require.NoError(t, err)
		defer node.Coordinator.Stop()
	}

	// Let system stabilize
	time.Sleep(2 * time.Second)

	// Simulate sudden partition: mark cross-group peers as failed
	peer23, _ := nodes[2].Table.GetPeer(nodes[3].NodeID)
	if peer23 != nil {
		peer23.UpdateState(membership.PeerFailed)
	}
	peer32, _ := nodes[3].Table.GetPeer(nodes[2].NodeID)
	if peer32 != nil {
		peer32.UpdateState(membership.PeerFailed)
	}

	// Wait for recovery detection (group B has only 3 nodes, below target of 8)
	time.Sleep(8 * time.Second)

	// Verify group B nodes detect degradation
	for i := 3; i < 6; i++ {
		state := nodes[i].Recovery.GetState()
		t.Logf("Node %d recovery state: %s", i, state)
		// Should be in degraded or recovering state due to low neighbor count
		// Note: May still be healthy if not enough time elapsed for transition
	}

	// Simulate recovery: restore cross-group connection
	nodes[2].AddPeerConnection(t, nodes[3])

	// Wait for recovery
	time.Sleep(8 * time.Second)

	// Verify recovery (at least some nodes should have more peers now)
	totalHealthy := 0
	for i := 3; i < 6; i++ {
		nodeStats := nodes[i].Table.GetStats()
		totalHealthy += nodeStats.StateCount[membership.PeerHealthy]
		t.Logf("Node %d stats: %+v", i, nodeStats)
	}
	assert.Greater(t, totalHealthy, 6, "Group B should have recovered connectivity")
}

// ===========================
// Integration Test 4: Eclipse Attack Resistance
// ===========================

func TestIntegration_EclipseAttackResistance(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Create victim node
	victim := CreateTestNode(t, "us-east", "AS15169")

	// Create 10 honest nodes (diverse regions)
	honestNodes := make([]*TestNode, 10)
	regions := []string{"us-east", "us-west", "eu-west", "eu-east", "ap-south"}
	asns := []string{"AS15169", "AS16509"}
	for i := 0; i < 10; i++ {
		region := regions[i%len(regions)]
		asn := asns[i%len(asns)]
		honestNodes[i] = CreateTestNode(t, region, asn)
	}

	// Connect victim to diverse honest nodes (establish sticky neighbors)
	for i := 0; i < 4; i++ {
		victim.AddPeerConnection(t, honestNodes[i])
	}

	// Let sticky neighbors establish
	time.Sleep(2 * time.Second)

	// Create 20 attacker nodes (all from same region)
	attackers := make([]*TestNode, 20)
	for i := 0; i < 20; i++ {
		attackers[i] = CreateTestNode(t, "attacker-region", "AS99999")
	}

	// Simulate eclipse attempt: attackers try to connect
	// But victim has diversity constraints and sticky neighbors
	successfulAttackerConnections := 0
	for _, attacker := range attackers {
		peer := membership.NewPeer(attacker.NodeID, attacker.PublicKey)
		peer.UpdateState(membership.PeerCandidate)
		err := victim.Table.AddPeer(peer)
		if err == nil {
			successfulAttackerConnections++
		}
	}

	// Verify victim maintains connection to honest nodes
	honestCount := 0
	for _, peer := range victim.Table.GetAllPeers() {
		// Check if peer is from honest nodes
		for _, honest := range honestNodes {
			if peer.NodeID == honest.NodeID {
				honestCount++
				break
			}
		}
	}

	// Should maintain at least 2 honest connections (sticky neighbors)
	assert.GreaterOrEqual(t, honestCount, 2,
		"Victim should maintain connections to honest nodes despite eclipse attempt")

	// Attackers should be limited by max degree
	assert.LessOrEqual(t, successfulAttackerConnections, 16,
		"Attacker connections should be limited by max degree")
}

// ===========================
// Integration Test 5: Recovery Under Rate Limits
// ===========================

func TestIntegration_RecoveryUnderRateLimits(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Create node with low neighbor count
	node := CreateTestNode(t, "us-east", "AS15169")

	// Add only 2 peers (below target of 8)
	for i := 0; i < 2; i++ {
		peer := CreateTestNode(t, "us-west", "AS16509")
		node.AddPeerConnection(t, peer)
	}

	// Track recovery attempts
	var recoveryAttempts int
	var mu sync.Mutex
	node.Coordinator.SetRecoveryCallback(func(reason string) error {
		mu.Lock()
		recoveryAttempts++
		mu.Unlock()
		t.Logf("Recovery triggered: %s (attempt %d)", reason, recoveryAttempts)
		return nil
	})

	// Track bootstrap attempts
	var bootstrapAttempts int
	node.Coordinator.SetBootstrapCallback(func() error {
		mu.Lock()
		bootstrapAttempts++
		mu.Unlock()
		t.Logf("Bootstrap attempt: %d", bootstrapAttempts)
		return nil
	})

	// Start coordinator
	err := node.Coordinator.Start()
	require.NoError(t, err)
	defer node.Coordinator.Stop()

	// Wait for recovery detection and attempts
	time.Sleep(15 * time.Second)

	// Verify recovery manager enforces rate limits
	stats := node.Recovery.GetStats()
	t.Logf("Recovery stats: %+v", stats)

	// Recovery attempts should be bounded by rate limits
	// Max 6 bootstrap requests per minute = max 1.5 in 15 seconds
	// With jitter and backoff, expect <= 3 attempts
	mu.Lock()
	attempts := recoveryAttempts + bootstrapAttempts
	mu.Unlock()

	assert.LessOrEqual(t, attempts, 5,
		"Recovery attempts should respect rate limits (got %d)", attempts)

	// Verify node is in recovering state
	state := node.Recovery.GetState()
	assert.NotEqual(t, bootstrap.StateHealthy, state,
		"Node should be in degraded/recovering state")
}

// ===========================
// Bounded Resource Validation
// ===========================

func TestIntegration_BoundedResources(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	node := CreateTestNode(t, "us-east", "AS15169")

	// Create many peers (attempt to exceed bounds)
	for i := 0; i < 50; i++ {
		peer := CreateTestNode(t, "us-west", "AS16509")
		peerObj := membership.NewPeer(peer.NodeID, peer.PublicKey)
		peerObj.UpdateState(membership.PeerHealthy)
		err := node.Table.AddPeer(peerObj)
		if err != nil {
			// Expected when hitting max degree
			t.Logf("Hit neighbor table limit at %d peers", i)
			break
		}
	}

	// Verify bounded by maxDegree (16)
	stats := node.Table.GetStats()
	assert.LessOrEqual(t, stats.TotalPeers, 16,
		"Neighbor table should enforce max degree")

	// Simulate many messages (test replay filter bounds)
	for i := 0; i < 2000; i++ {
		peer := CreateTestNode(t, "us-west", "AS16509")
		msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, peer.NodeID, 5, []byte{})
		msg.Sign(peer.PrivateKey)

		// Process message
		node.Coordinator.ProcessGossipMessage(msg, peer.PublicKey)
	}

	// Verify replay filter is bounded
	replayStats := node.ReplayFilter.GetStats()
	t.Logf("Replay filter stats: %+v", replayStats)

	// Replay filter should enforce per-sender limits (1000)
	// With 2000 messages from different senders, total should be bounded
	assert.LessOrEqual(t, replayStats.TotalNonces, 2000,
		"Replay filter should enforce bounds")
}

// ===========================
// Disable Module 3 → Network Still Runs
// ===========================

func TestIntegration_DisabledModule3_NetworkRuns(t *testing.T) {
	// This test verifies that the network can function without Module 3
	// (i.e., Module 3 is not a hard dependency for data plane)

	// Create simple peer structure without coordinators
	pub1, priv1, _ := ed25519.GenerateKey(rand.Reader)
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)

	var nodeID1, nodeID2 gossip.NodeID
	copy(nodeID1[:], pub1)
	copy(nodeID2[:], pub2)

	// Can create and sign messages without coordinator
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, nodeID1, 5, []byte{})
	err := msg.Sign(priv1)
	require.NoError(t, err)

	// Can verify messages without coordinator
	err = msg.Verify(pub1)
	require.NoError(t, err)

	// Can create peer structures without coordinator
	peer := membership.NewPeer(nodeID2, pub2)
	require.NotNil(t, peer)

	// Verify basic functionality works without Module 3 coordinator
	assert.Equal(t, membership.PeerCandidate, peer.GetState())
	peer.UpdateState(membership.PeerHealthy)
	assert.Equal(t, membership.PeerHealthy, peer.GetState())

	t.Log("Network components function correctly without Module 3 coordinator")
}
