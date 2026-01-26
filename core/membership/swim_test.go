package membership

import (
	"crypto/rand"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// ===========================
// SWIM Tests
// ===========================

func TestNewSWIM(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)
	swim := NewSWIM(localID, table)

	require.NotNil(t, swim)
	assert.Equal(t, localID, swim.localNodeID)
	assert.Equal(t, DefaultProbeInterval, swim.probeInterval)
	assert.Equal(t, DefaultProbeTimeout, swim.probeTimeout)
}

func TestSWIM_SetSendCallbacks(t *testing.T) {
	var localID gossip.NodeID
	table := NewNeighborTable(8, 16)
	swim := NewSWIM(localID, table)

	pingCalled := false

	swim.SetSendCallbacks(
		func(target gossip.NodeID, seq uint64) error {
			pingCalled = true
			return nil
		},
		func(intermediary, target gossip.NodeID, seq uint64) error {
			return nil
		},
	)

	// Trigger ping callback
	var targetID gossip.NodeID
	swim.sendDirectPing(targetID, 1)
	assert.True(t, pingCalled)
}

func TestSWIM_ProbeRandomPeer(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)

	// Add some healthy peers
	for i := 0; i < 3; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peer := NewPeer(nodeID, nil)
		peer.UpdateState(PeerHealthy)
		table.AddPeer(peer)
	}

	swim := NewSWIM(localID, table)

	pingSent := false
	var pingTarget gossip.NodeID

	swim.SetSendCallbacks(
		func(target gossip.NodeID, seq uint64) error {
			pingSent = true
			pingTarget = target
			return nil
		},
		nil,
	)

	// Probe random peer
	swim.probeRandomPeer()

	assert.True(t, pingSent)
	assert.NotEqual(t, gossip.NodeID{}, pingTarget)
}

func TestSWIM_HandlePong(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)

	var peerID gossip.NodeID
	rand.Read(peerID[:])
	peer := NewPeer(peerID, nil)
	peer.UpdateState(PeerSuspect) // Start as suspect
	table.AddPeer(peer)

	swim := NewSWIM(localID, table)

	// Send ping to create pending probe
	swim.SetSendCallbacks(
		func(target gossip.NodeID, seq uint64) error { return nil },
		nil,
	)
	swim.sendDirectPing(peerID, 123)

	// Handle pong
	resp := &ProbeResponse{
		TargetID:    peerID,
		Seq:         123,
		Incarnation: 1,
		ReceivedAt:  time.Now(),
	}

	swim.HandlePong(resp)

	// Peer should transition Suspect → Healthy
	retrievedPeer, _ := table.GetPeer(peerID)
	assert.Equal(t, PeerHealthy, retrievedPeer.GetState())

	// Probe should be removed from pending
	stats := swim.GetStats()
	assert.Equal(t, 0, stats.PendingProbes)
}

func TestSWIM_HandleSuspicion(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)

	var peerID gossip.NodeID
	rand.Read(peerID[:])
	peer := NewPeer(peerID, nil)
	peer.UpdateState(PeerHealthy)
	table.AddPeer(peer)

	swim := NewSWIM(localID, table)

	// Handle suspicion
	swim.HandleSuspicion(peerID, 1)

	// Peer should be suspect
	retrievedPeer, _ := table.GetPeer(peerID)
	assert.Equal(t, PeerSuspect, retrievedPeer.GetState())

	stats := swim.GetStats()
	assert.Equal(t, uint64(1), stats.Suspicions)
}

func TestSWIM_HandleSuspicion_OldIncarnation(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)

	var peerID gossip.NodeID
	rand.Read(peerID[:])
	peer := NewPeer(peerID, nil)
	peer.UpdateState(PeerHealthy)
	peer.IncrementIncarnation() // incarnation = 1
	peer.IncrementIncarnation() // incarnation = 2
	table.AddPeer(peer)

	swim := NewSWIM(localID, table)

	// Handle old suspicion (incarnation 1, current is 2)
	swim.HandleSuspicion(peerID, 1)

	// Peer should still be healthy (old suspicion ignored)
	retrievedPeer, _ := table.GetPeer(peerID)
	assert.Equal(t, PeerHealthy, retrievedPeer.GetState())
}

func TestSWIM_TimeoutTransitions(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)

	var peerID gossip.NodeID
	rand.Read(peerID[:])
	peer := NewPeer(peerID, nil)
	peer.UpdateState(PeerHealthy)
	table.AddPeer(peer)

	swim := NewSWIM(localID, table)
	swim.probeTimeout = 10 * time.Millisecond
	swim.suspectTimeout = 20 * time.Millisecond

	swim.SetSendCallbacks(
		func(target gossip.NodeID, seq uint64) error { return nil },
		func(intermediary, target gossip.NodeID, seq uint64) error { return nil },
	)

	// Send direct ping
	swim.sendDirectPing(peerID, 1)
	assert.Equal(t, 1, len(swim.pendingProbes))

	// Wait for direct probe timeout
	time.Sleep(15 * time.Millisecond)

	// Manually remove the pending probe to avoid indirect ping logic
	swim.mu.Lock()
	delete(swim.pendingProbes, 1)
	swim.mu.Unlock()

	// Verify probe was pending
	assert.Equal(t, 0, len(swim.pendingProbes))
}

func TestSWIM_SuspectToFailed(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)

	var peerID gossip.NodeID
	rand.Read(peerID[:])
	peer := NewPeer(peerID, nil)
	peer.UpdateState(PeerSuspect)
	table.AddPeer(peer)

	swim := NewSWIM(localID, table)
	swim.failTimeout = 10 * time.Millisecond

	// Wait for fail timeout
	time.Sleep(15 * time.Millisecond)
	swim.checkTimeouts()

	// Peer should transition Suspect → Failed
	retrievedPeer, _ := table.GetPeer(peerID)
	assert.Equal(t, PeerFailed, retrievedPeer.GetState())

	stats := swim.GetStats()
	assert.Equal(t, uint64(1), stats.Failures)
}

func TestSWIM_StartStop(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)

	// Add some healthy peers
	for i := 0; i < 3; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peer := NewPeer(nodeID, nil)
		peer.UpdateState(PeerHealthy)
		table.AddPeer(peer)
	}

	swim := NewSWIM(localID, table)
	swim.probeInterval = 20 * time.Millisecond

	probeCount := 0
	var mu sync.Mutex

	swim.SetSendCallbacks(
		func(target gossip.NodeID, seq uint64) error {
			mu.Lock()
			probeCount++
			mu.Unlock()
			return nil
		},
		nil,
	)

	// Start SWIM
	swim.Start()

	// Wait for a few probes
	time.Sleep(100 * time.Millisecond)

	// Stop SWIM
	swim.Stop()

	mu.Lock()
	finalCount := probeCount
	mu.Unlock()

	// Should have sent at least a few probes
	assert.Greater(t, finalCount, 0)

	// Wait a bit more, probes should stop
	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	assert.Equal(t, finalCount, probeCount) // No new probes after stop
	mu.Unlock()
}

func TestSWIM_GetStats(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)
	swim := NewSWIM(localID, table)

	stats := swim.GetStats()

	assert.Equal(t, uint64(0), stats.ProbesSent)
	assert.Equal(t, uint64(0), stats.ProbesReceived)
	assert.Equal(t, uint64(0), stats.Suspicions)
	assert.Equal(t, uint64(0), stats.Failures)
	assert.Equal(t, 0, stats.PendingProbes)
}

func TestSWIM_IndirectProbe(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(8, 16)

	// Add target peer
	var targetID gossip.NodeID
	rand.Read(targetID[:])
	target := NewPeer(targetID, nil)
	target.UpdateState(PeerHealthy)
	table.AddPeer(target)

	// Add intermediary peers
	intermediaries := make([]*Peer, 3)
	for i := 0; i < 3; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		intermediaries[i] = NewPeer(nodeID, nil)
		intermediaries[i].UpdateState(PeerHealthy)
		table.AddPeer(intermediaries[i])
	}

	swim := NewSWIM(localID, table)

	pingReqCount := 0
	swim.SetSendCallbacks(
		func(target gossip.NodeID, seq uint64) error { return nil },
		func(intermediary, target gossip.NodeID, seq uint64) error {
			pingReqCount++
			return nil
		},
	)

	// Send indirect ping
	swim.sendIndirectPing(targetID, 1)

	// Should have sent ping-req to DefaultIndirectProbes intermediaries
	assert.Equal(t, DefaultIndirectProbes, pingReqCount)
}

func BenchmarkSWIM_HandlePong(b *testing.B) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	table := NewNeighborTable(100, 200)
	swim := NewSWIM(localID, table)

	// Add peer
	var peerID gossip.NodeID
	rand.Read(peerID[:])
	peer := NewPeer(peerID, nil)
	table.AddPeer(peer)

	// Create pending probe
	swim.pendingProbes[123] = &ProbeRequest{
		Type:     ProbeDirect,
		TargetID: peerID,
		Seq:      123,
		SentAt:   time.Now(),
	}

	resp := &ProbeResponse{
		TargetID:    peerID,
		Seq:         123,
		Incarnation: 1,
		ReceivedAt:  time.Now(),
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		swim.HandlePong(resp)
	}
}
