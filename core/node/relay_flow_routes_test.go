package node

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
)

func TestRelayFlowRoutes_RegisterAndLookup(t *testing.T) {
	logger := zaptest.NewLogger(t)
	rfr := NewRelayFlowRoutes(logger)
	defer rfr.Stop()

	// Create test IDs
	flowID := dataplane.FlowID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	clientID := gossip.NodeID{0x11, 0x22, 0x33, 0x44}
	exitID := gossip.NodeID{0x55, 0x66, 0x77, 0x88}

	// Register flow owner
	rfr.RegisterFlowOwner(flowID, clientID, clientID, exitID)

	// Lookup should succeed
	owner, exists := rfr.LookupOwner(flowID)
	require.True(t, exists)
	assert.Equal(t, clientID, owner.ClientNodeID)
	assert.Equal(t, clientID, owner.ClientSessionPeerID)
	assert.Equal(t, exitID, owner.ExitNodeID)

	// Stats should show 1 mapping
	stats := rfr.GetStats()
	assert.Equal(t, 1, stats.TotalMappings)
}

func TestRelayFlowRoutes_NonExistent(t *testing.T) {
	logger := zaptest.NewLogger(t)
	rfr := NewRelayFlowRoutes(logger)
	defer rfr.Stop()

	flowID := dataplane.FlowID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}

	// Lookup non-existent flow
	_, exists := rfr.LookupOwner(flowID)
	assert.False(t, exists)
}

func TestRelayFlowRoutes_Touch(t *testing.T) {
	logger := zaptest.NewLogger(t)
	rfr := NewRelayFlowRoutes(logger)
	defer rfr.Stop()

	flowID := dataplane.FlowID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	clientID := gossip.NodeID{0x11, 0x22, 0x33, 0x44}
	exitID := gossip.NodeID{0x55, 0x66, 0x77, 0x88}

	// Register flow owner
	rfr.RegisterFlowOwner(flowID, clientID, clientID, exitID)

	// Get initial LastSeen
	owner1, _ := rfr.LookupOwner(flowID)
	initialTime := owner1.LastSeen

	// Wait a bit
	time.Sleep(10 * time.Millisecond)

	// Touch the mapping
	rfr.Touch(flowID)

	// LastSeen should be updated
	owner2, _ := rfr.LookupOwner(flowID)
	assert.True(t, owner2.LastSeen.After(initialTime))
}

func TestRelayFlowRoutes_Delete(t *testing.T) {
	logger := zaptest.NewLogger(t)
	rfr := NewRelayFlowRoutes(logger)
	defer rfr.Stop()

	flowID := dataplane.FlowID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	clientID := gossip.NodeID{0x11, 0x22, 0x33, 0x44}
	exitID := gossip.NodeID{0x55, 0x66, 0x77, 0x88}

	// Register and verify
	rfr.RegisterFlowOwner(flowID, clientID, clientID, exitID)
	_, exists := rfr.LookupOwner(flowID)
	require.True(t, exists)

	// Delete
	rfr.Delete(flowID)

	// Should not exist anymore
	_, exists = rfr.LookupOwner(flowID)
	assert.False(t, exists)

	// Stats should show 0 mappings
	stats := rfr.GetStats()
	assert.Equal(t, 0, stats.TotalMappings)
}

func TestRelayFlowRoutes_GarbageCollection(t *testing.T) {
	logger := zaptest.NewLogger(t)

	// Create routes with very short TTL for testing
	rfr := &RelayFlowRoutes{
		routes:     make(map[dataplane.FlowID]*FlowOwner),
		maxEntries: MaxFlowMappings,
		ttl:        50 * time.Millisecond, // Short TTL for testing
		logger:     logger,
		stopGC:     make(chan struct{}),
	}

	// Start GC loop
	rfr.wg.Add(1)
	go rfr.gcLoop()
	defer rfr.Stop()

	flowID1 := dataplane.FlowID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	flowID2 := dataplane.FlowID{16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}
	clientID := gossip.NodeID{0x11, 0x22, 0x33, 0x44}
	exitID := gossip.NodeID{0x55, 0x66, 0x77, 0x88}

	// Register two flows
	rfr.RegisterFlowOwner(flowID1, clientID, clientID, exitID)
	rfr.RegisterFlowOwner(flowID2, clientID, clientID, exitID)

	// Both should exist
	_, exists := rfr.LookupOwner(flowID1)
	assert.True(t, exists)
	_, exists = rfr.LookupOwner(flowID2)
	assert.True(t, exists)

	stats := rfr.GetStats()
	assert.Equal(t, 2, stats.TotalMappings)

	// Wait for TTL to expire and GC to run
	time.Sleep(100 * time.Millisecond)

	// Manually trigger GC
	rfr.collectGarbage()

	// Both should be gone
	_, exists = rfr.LookupOwner(flowID1)
	assert.False(t, exists)
	_, exists = rfr.LookupOwner(flowID2)
	assert.False(t, exists)

	stats = rfr.GetStats()
	assert.Equal(t, 0, stats.TotalMappings)
}

func TestRelayFlowRoutes_MaxEntriesEviction(t *testing.T) {
	logger := zaptest.NewLogger(t)

	// Create routes with small max size for testing
	rfr := &RelayFlowRoutes{
		routes:     make(map[dataplane.FlowID]*FlowOwner),
		maxEntries: 3, // Small max for testing
		ttl:        FlowMappingTTL,
		logger:     logger,
		stopGC:     make(chan struct{}),
	}

	// Start GC loop
	rfr.wg.Add(1)
	go rfr.gcLoop()
	defer rfr.Stop()

	clientID := gossip.NodeID{0x11, 0x22, 0x33, 0x44}
	exitID := gossip.NodeID{0x55, 0x66, 0x77, 0x88}

	// Register max entries
	flowID1 := dataplane.FlowID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	flowID2 := dataplane.FlowID{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	flowID3 := dataplane.FlowID{3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}

	rfr.RegisterFlowOwner(flowID1, clientID, clientID, exitID)
	time.Sleep(1 * time.Millisecond) // Ensure different timestamps
	rfr.RegisterFlowOwner(flowID2, clientID, clientID, exitID)
	time.Sleep(1 * time.Millisecond)
	rfr.RegisterFlowOwner(flowID3, clientID, clientID, exitID)

	stats := rfr.GetStats()
	assert.Equal(t, 3, stats.TotalMappings)

	// Register one more - should evict oldest (flowID1)
	flowID4 := dataplane.FlowID{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	rfr.RegisterFlowOwner(flowID4, clientID, clientID, exitID)

	stats = rfr.GetStats()
	assert.Equal(t, 3, stats.TotalMappings)

	// flowID1 should be evicted, others should exist
	_, exists := rfr.LookupOwner(flowID1)
	assert.False(t, exists, "oldest flow should be evicted")
	_, exists = rfr.LookupOwner(flowID2)
	assert.True(t, exists)
	_, exists = rfr.LookupOwner(flowID3)
	assert.True(t, exists)
	_, exists = rfr.LookupOwner(flowID4)
	assert.True(t, exists, "newest flow should exist")
}

func TestRelayFlowRoutes_Concurrent(t *testing.T) {
	logger := zaptest.NewLogger(t)
	rfr := NewRelayFlowRoutes(logger)
	defer rfr.Stop()

	clientID := gossip.NodeID{0x11, 0x22, 0x33, 0x44}
	exitID := gossip.NodeID{0x55, 0x66, 0x77, 0x88}

	// Run concurrent operations
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func(idx int) {
			flowID := dataplane.FlowID{byte(idx), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}

			// Register
			rfr.RegisterFlowOwner(flowID, clientID, clientID, exitID)

			// Lookup
			_, _ = rfr.LookupOwner(flowID)

			// Touch
			rfr.Touch(flowID)

			// Delete
			rfr.Delete(flowID)

			done <- true
		}(i)
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	// Should not panic or deadlock
	t.Log("Concurrent operations completed without deadlock")
}

func TestRelayFlowRoutes_IdempotentRegister(t *testing.T) {
	logger := zaptest.NewLogger(t)
	rfr := NewRelayFlowRoutes(logger)
	defer rfr.Stop()

	flowID := dataplane.FlowID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	clientID := gossip.NodeID{0x11, 0x22, 0x33, 0x44}
	exitID := gossip.NodeID{0x55, 0x66, 0x77, 0x88}

	// Register same flow multiple times
	rfr.RegisterFlowOwner(flowID, clientID, clientID, exitID)
	rfr.RegisterFlowOwner(flowID, clientID, clientID, exitID)
	rfr.RegisterFlowOwner(flowID, clientID, clientID, exitID)

	// Should only have one mapping
	stats := rfr.GetStats()
	assert.Equal(t, 1, stats.TotalMappings)
}
