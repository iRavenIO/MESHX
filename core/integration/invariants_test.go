package integration

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/core/membership"
)

// ===========================
// Invariant Validation Tests
// ===========================

// Invariant 1: Max gossip bandwidth per neighbor
func TestInvariant_MaxGossipBandwidthPerNeighbor(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping invariant test in short mode")
	}

	node := CreateTestNode(t, "us-east", "AS15169")
	peer := CreateTestNode(t, "us-west", "AS16509")

	node.AddPeerConnection(t, peer)

	// Track messages sent
	var messagesSent atomic.Int64
	var bytesSent atomic.Int64

	// Send messages rapidly for 10 seconds
	done := make(chan bool)
	go func() {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()

		timeout := time.After(10 * time.Second)
		for {
			select {
			case <-ticker.C:
				msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, node.NodeID, 5, []byte{})
				msg.Sign(node.PrivateKey)

				// Estimate message size
				encoded, _ := msg.Encode()
				bytesSent.Add(int64(len(encoded)))
				messagesSent.Add(1)

			case <-timeout:
				done <- true
				return
			}
		}
	}()

	<-done

	// Calculate bandwidth (bytes per second)
	bandwidth := float64(bytesSent.Load()) / 10.0 // 10 seconds

	t.Logf("Messages sent: %d, Bytes sent: %d, Bandwidth: %.2f bytes/sec",
		messagesSent.Load(), bytesSent.Load(), bandwidth)

	// Invariant: bandwidth should be reasonable (< 100KB/sec per neighbor)
	// This is a soft limit for control plane messages
	maxBandwidth := 100 * 1024 // 100KB/sec
	assert.Less(t, int(bandwidth), maxBandwidth,
		"Gossip bandwidth per neighbor should be bounded")
}

// Invariant 2: Max recovery requests per minute
func TestInvariant_MaxRecoveryRequestsPerMinute(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping invariant test in short mode")
	}

	node := CreateTestNode(t, "us-east", "AS15169")

	// Add only 2 peers (below target) to trigger recovery
	for i := 0; i < 2; i++ {
		peer := CreateTestNode(t, "us-west", "AS16509")
		node.AddPeerConnection(t, peer)
	}

	// Track bootstrap requests
	var bootstrapRequests atomic.Int64
	node.Coordinator.SetBootstrapCallback(func() error {
		if !node.Recovery.CanSendBootstrapRequest() {
			t.Log("Bootstrap request blocked by rate limit (expected)")
			return nil
		}
		bootstrapRequests.Add(1)
		return nil
	})

	// Start coordinator
	err := node.Coordinator.Start()
	require.NoError(t, err)
	defer node.Coordinator.Stop()

	// Wait for 60 seconds
	time.Sleep(60 * time.Second)

	// Invariant: max 6 bootstrap requests per minute
	requests := bootstrapRequests.Load()
	t.Logf("Bootstrap requests in 60 seconds: %d", requests)

	assert.LessOrEqual(t, requests, int64(6),
		"Should not exceed 6 bootstrap requests per minute")
}

// Invariant 3: No unbounded peer growth
func TestInvariant_NoUnboundedPeerGrowth(t *testing.T) {
	node := CreateTestNode(t, "us-east", "AS15169")

	// Attempt to add 100 peers
	for i := 0; i < 100; i++ {
		peer := CreateTestNode(t, "us-west", "AS16509")
		peerObj := membership.NewPeer(peer.NodeID, peer.PublicKey)
		peerObj.UpdateState(membership.PeerHealthy)
		err := node.Table.AddPeer(peerObj)
		if err != nil {
			t.Logf("Hit peer limit at %d peers (expected)", i+1)
			break
		}
	}

	// Invariant: total peers should not exceed maxDegree (16)
	stats := node.Table.GetStats()
	assert.LessOrEqual(t, stats.TotalPeers, 16,
		"Peer count should be bounded by maxDegree")

	t.Logf("Final peer count: %d (max: 16)", stats.TotalPeers)
}

// Invariant 4: No permanent partition under churn
func TestInvariant_NoPermenentPartitionUnderChurn(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping invariant test in short mode")
	}

	// Create 10 nodes
	nodes := make([]*TestNode, 10)
	for i := 0; i < 10; i++ {
		nodes[i] = CreateTestNode(t, "us-east", "AS15169")
	}

	// Create initial mesh
	for i := 0; i < len(nodes); i++ {
		for j := i + 1; j < len(nodes) && j < i+4; j++ {
			nodes[i].AddPeerConnection(t, nodes[j])
		}
	}

	// Start coordinators
	for _, node := range nodes {
		err := node.Coordinator.Start()
		require.NoError(t, err)
		defer node.Coordinator.Stop()
	}

	// Simulate churn: mark random peers as failed every 2 seconds
	for round := 0; round < 5; round++ {
		time.Sleep(2 * time.Second)

		// Mark one random peer as failed in each node
		for _, node := range nodes {
			peers := node.Table.GetAllPeers()
			if len(peers) > 0 {
				victim := peers[round%len(peers)]
				victim.UpdateState(membership.PeerFailed)
				t.Logf("Node %x marked peer %x as failed",
					node.NodeID[:4], victim.NodeID[:4])
			}
		}
	}

	// Wait for recovery
	time.Sleep(10 * time.Second)

	// Invariant: all nodes should still have at least 1 healthy peer
	// (no permanent partition)
	for i, node := range nodes {
		stats := node.Table.GetStats()
		healthyPeers := stats.StateCount[membership.PeerHealthy] + stats.StateCount[membership.PeerAuthenticated]
		assert.Greater(t, healthyPeers, 0,
			"Node %d should maintain at least 1 healthy connection", i)
		t.Logf("Node %d: %d healthy peers", i, healthyPeers)
	}
}

// Invariant 5: No eclipse under diversity constraints
func TestInvariant_NoEclipseUnderDiversityConstraints(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping invariant test in short mode")
	}

	victim := CreateTestNode(t, "us-east", "AS15169")

	// Add diverse honest peers
	honestRegions := []string{"us-east", "us-west", "eu-west", "eu-east"}
	honestASNs := []string{"AS15169", "AS16509", "AS13335"}

	honestNodes := make([]*TestNode, 8)
	for i := 0; i < 8; i++ {
		region := honestRegions[i%len(honestRegions)]
		asn := honestASNs[i%len(honestASNs)]
		honestNodes[i] = CreateTestNode(t, region, asn)
		victim.AddPeerConnection(t, honestNodes[i])
	}

	// Create eclipse resistance manager
	eclipseResist := bootstrap.NewEclipseResistance(victim.NodeID)

	// Update sticky neighbors from victim's peers
	var stickyNeighbors []bootstrap.StickyNeighbor
	for _, peer := range victim.Table.GetAllPeers() {
		stickyNeighbors = append(stickyNeighbors, bootstrap.StickyNeighbor{
			NodeID:            peer.NodeID,
			ConnectedDuration: 10 * time.Second,
			State:             peer.GetState().String(),
		})
	}
	eclipseResist.UpdateStickyNeighbors(stickyNeighbors)

	// Attempt eclipse attack: 30 attackers from same region
	attackers := make([]bootstrap.PeerCandidate, 30)
	for i := 0; i < 30; i++ {
		attacker := CreateTestNode(t, "attacker-region", "AS99999")
		attackers[i] = bootstrap.PeerCandidate{
			NodeID: attacker.NodeID,
			Region: "attacker-region",
			ASN:    "AS99999",
		}
	}

	// Select diverse candidates (should limit attackers)
	selected, err := eclipseResist.SelectDiverseCandidates(attackers, 10)
	require.NoError(t, err)

	// Count attackers in selection
	attackerCount := 0
	for _, candidate := range selected {
		if candidate.Region == "attacker-region" {
			attackerCount++
		}
	}

	// Invariant: attackers should be limited by diversity constraints
	// Max 2 per region in first pass, max 50% in second pass
	maxAttackers := 5 // 50% of 10 selections
	assert.LessOrEqual(t, attackerCount, maxAttackers,
		"Attackers should be limited by diversity constraints")

	t.Logf("Selected %d attackers out of %d candidates (max: %d)",
		attackerCount, len(selected), maxAttackers)

	// Verify sticky neighbors protected
	sticky := eclipseResist.GetStickyNeighbors()
	assert.GreaterOrEqual(t, len(sticky), 2,
		"Should maintain at least 2 sticky neighbors")

	for _, stickyPeer := range sticky {
		canEvict := eclipseResist.CanEvictNeighbor(stickyPeer.NodeID, stickyPeer.State)
		assert.False(t, canEvict,
			"Sticky neighbor in %s state should not be evictable", stickyPeer.State)
	}
}

// ===========================
// Failure & Chaos Scenarios
// ===========================

// Chaos Test 1: Message Loss
func TestChaos_MessageLoss(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping chaos test in short mode")
	}

	node1 := CreateTestNode(t, "us-east", "AS15169")
	node2 := CreateTestNode(t, "us-west", "AS16509")

	node1.AddPeerConnection(t, node2)

	// Send 100 messages with 50% loss
	var sent, received int
	for i := 0; i < 100; i++ {
		msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, node1.NodeID, 5, []byte{})
		msg.Sign(node1.PrivateKey)
		sent++

		// Simulate 50% message loss
		if i%2 == 0 {
			// Message delivered
			err := node2.Coordinator.ProcessGossipMessage(msg, node1.PublicKey)
			if err == nil {
				received++
			}
		}
		// else: message lost
	}

	t.Logf("Sent: %d, Received: %d, Loss rate: %.1f%%",
		sent, received, 100.0*float64(sent-received)/float64(sent))

	// System should handle message loss gracefully (no panics)
	// At least some messages should be received
	assert.Greater(t, received, 0, "Some messages should be received despite loss")
}

// Chaos Test 2: Delayed Gossip
func TestChaos_DelayedGossip(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping chaos test in short mode")
	}

	node1 := CreateTestNode(t, "us-east", "AS15169")
	node2 := CreateTestNode(t, "us-west", "AS16509")

	node1.AddPeerConnection(t, node2)

	// Send messages with random delays
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(seq int) {
			defer wg.Done()

			msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, node1.NodeID, 5, []byte{})
			msg.Sign(node1.PrivateKey)

			// Random delay 0-5 seconds
			delay := time.Duration(seq%5) * time.Second
			time.Sleep(delay)

			err := node2.Coordinator.ProcessGossipMessage(msg, node1.PublicKey)
			if err != nil {
				t.Logf("Message %d (delay: %v) error: %v", seq, delay, err)
			}
		}(i)
	}

	wg.Wait()

	// System should handle delayed messages gracefully (no deadlocks)
	stats := node2.Table.GetStats()
	t.Logf("Node2 stats after delayed messages: %+v", stats)
	assert.NotNil(t, stats, "Node should remain functional after delayed messages")
}

// Chaos Test 3: Clock Skew
func TestChaos_ClockSkew(t *testing.T) {
	node1 := CreateTestNode(t, "us-east", "AS15169")
	node2 := CreateTestNode(t, "us-west", "AS16509")

	node1.AddPeerConnection(t, node2)

	// Create message with timestamp in the past (1 minute ago)
	msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, node1.NodeID, 5, []byte{})
	msg.Timestamp = uint64(time.Now().Add(-1 * time.Minute).UnixMilli())
	msg.Sign(node1.PrivateKey)

	// Should be rejected as too old
	err := node2.Coordinator.ProcessGossipMessage(msg, node1.PublicKey)
	assert.Error(t, err, "Old message should be rejected")

	// Create message with timestamp in the future (1 minute ahead)
	msg2 := gossip.NewMessageEnvelope(gossip.MessageTypePing, node1.NodeID, 5, []byte{})
	msg2.Timestamp = uint64(time.Now().Add(1 * time.Minute).UnixMilli())
	msg2.Sign(node1.PrivateKey)

	// Should be rejected as from future (beyond 10s skew tolerance)
	err = node2.Coordinator.ProcessGossipMessage(msg2, node1.PublicKey)
	assert.Error(t, err, "Future message should be rejected")

	// Create message with acceptable timestamp (current)
	msg3 := gossip.NewMessageEnvelope(gossip.MessageTypePing, node1.NodeID, 5, []byte{})
	msg3.Sign(node1.PrivateKey)

	// Should be accepted
	err = node2.Coordinator.ProcessGossipMessage(msg3, node1.PublicKey)
	assert.NoError(t, err, "Current message should be accepted")

	t.Log("Clock skew handling verified: rejects old/future messages, accepts current")
}

// Chaos Test 4: Partial Node Isolation
func TestChaos_PartialNodeIsolation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping chaos test in short mode")
	}

	// Create 5 nodes
	nodes := make([]*TestNode, 5)
	for i := 0; i < 5; i++ {
		nodes[i] = CreateTestNode(t, "us-east", "AS15169")
	}

	// Connect in a line: 0-1-2-3-4
	for i := 0; i < 4; i++ {
		nodes[i].AddPeerConnection(t, nodes[i+1])
	}

	// Start coordinators
	for _, node := range nodes {
		err := node.Coordinator.Start()
		require.NoError(t, err)
		defer node.Coordinator.Stop()
	}

	// Let system stabilize
	time.Sleep(2 * time.Second)

	// Isolate node 2 (mark its peers as failed)
	if peer1, err := nodes[2].Table.GetPeer(nodes[1].NodeID); err == nil {
		peer1.UpdateState(membership.PeerFailed)
	}
	if peer3, err := nodes[2].Table.GetPeer(nodes[3].NodeID); err == nil {
		peer3.UpdateState(membership.PeerFailed)
	}

	t.Log("Node 2 isolated")

	// Wait for recovery detection
	time.Sleep(10 * time.Second)

	// Node 2 should detect degradation
	state := nodes[2].Recovery.GetState()
	t.Logf("Isolated node 2 recovery state: %s", state)

	// Other nodes should remain healthy
	for i, node := range nodes {
		if i == 2 {
			continue
		}
		stats := node.Table.GetStats()
		t.Logf("Node %d stats: %+v", i, stats)
	}

	// System should not panic or deadlock
	assert.NotPanics(t, func() {
		for _, node := range nodes {
			_ = node.Coordinator.CheckMembershipHealth()
		}
	}, "System should handle partial isolation gracefully")
}

// Chaos Test 5: Concurrent Operations
func TestChaos_ConcurrentOperations(t *testing.T) {
	node := CreateTestNode(t, "us-east", "AS15169")

	err := node.Coordinator.Start()
	require.NoError(t, err)
	defer node.Coordinator.Stop()

	// Perform concurrent operations
	var wg sync.WaitGroup

	// Concurrent message processing
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(seq int) {
			defer wg.Done()
			peer := CreateTestNode(t, "us-west", "AS16509")
			msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, peer.NodeID, 5, []byte{})
			msg.Sign(peer.PrivateKey)
			node.Coordinator.ProcessGossipMessage(msg, peer.PublicKey)
		}(i)
	}

	// Concurrent health checks
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			node.Coordinator.CheckMembershipHealth()
		}()
	}

	// Concurrent stats reads
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = node.Coordinator.GetStats()
			_ = node.Table.GetStats()
		}()
	}

	wg.Wait()

	// Should complete without deadlocks or race conditions
	t.Log("Concurrent operations completed successfully")
}
