package gossip

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ===========================
// Fanout Manager Tests
// ===========================

func TestNewFanoutManager(t *testing.T) {
	fm := NewFanoutManager(3)

	require.NotNil(t, fm)
	assert.Equal(t, 3, fm.GetFanout())
}

func TestFanoutManager_SelectPeers(t *testing.T) {
	fm := NewFanoutManager(3)

	// Create 10 peers
	allPeers := make([]NodeID, 10)
	for i := 0; i < 10; i++ {
		rand.Read(allPeers[i][:])
	}

	// Exclude 2 peers
	exclude := make(map[NodeID]bool)
	exclude[allPeers[0]] = true
	exclude[allPeers[1]] = true

	// Select peers
	selected := fm.SelectPeers(allPeers, exclude)

	// Should select 3 peers (fanout = 3)
	assert.Equal(t, 3, len(selected))

	// Selected peers should not be in exclude list
	for _, peer := range selected {
		assert.False(t, exclude[peer], "Selected peer should not be excluded")
	}
}

func TestFanoutManager_SelectPeers_AllExcluded(t *testing.T) {
	fm := NewFanoutManager(3)

	// Create 3 peers
	allPeers := make([]NodeID, 3)
	for i := 0; i < 3; i++ {
		rand.Read(allPeers[i][:])
	}

	// Exclude all peers
	exclude := make(map[NodeID]bool)
	for _, peer := range allPeers {
		exclude[peer] = true
	}

	// Select peers
	selected := fm.SelectPeers(allPeers, exclude)

	// Should return empty list
	assert.Nil(t, selected)
}

func TestFanoutManager_SelectPeers_FewerThanFanout(t *testing.T) {
	fm := NewFanoutManager(5)

	// Create 3 peers (fewer than fanout)
	allPeers := make([]NodeID, 3)
	for i := 0; i < 3; i++ {
		rand.Read(allPeers[i][:])
	}

	exclude := make(map[NodeID]bool)

	// Select peers
	selected := fm.SelectPeers(allPeers, exclude)

	// Should return all 3 peers
	assert.Equal(t, 3, len(selected))
}

func TestFanoutManager_ShouldGossip(t *testing.T) {
	fm := NewFanoutManager(3)

	// First check: should gossip (new period)
	assert.True(t, fm.ShouldGossip())

	// Subsequent checks in same period: should gossip (under rate limit)
	for i := 0; i < 50; i++ {
		assert.True(t, fm.ShouldGossip())
	}

	// After many messages: should hit rate limit
	for i := 0; i < 60; i++ {
		fm.ShouldGossip()
	}

	// Should be rate limited now
	result := fm.ShouldGossip()
	assert.False(t, result, "Should be rate limited after 100+ messages")
}

func TestFanoutManager_SetFanout(t *testing.T) {
	fm := NewFanoutManager(3)

	// Update fanout
	fm.SetFanout(5)
	assert.Equal(t, 5, fm.GetFanout())

	// Try to set fanout > MaxFanout (should be clamped)
	fm.SetFanout(20)
	assert.Equal(t, MaxFanout, fm.GetFanout())

	// Try to set fanout <= 0 (should use default)
	fm.SetFanout(0)
	assert.Equal(t, DefaultFanout, fm.GetFanout())
}

func TestFanoutManager_SelectTargetsWithPriority(t *testing.T) {
	fm := NewFanoutManager(3)

	// Create targets with different priorities
	targets := []GossipTarget{
		{NodeID: NodeID{1}, Priority: 10},  // High priority
		{NodeID: NodeID{2}, Priority: 5},   // Medium priority
		{NodeID: NodeID{3}, Priority: 1},   // Low priority
		{NodeID: NodeID{4}, Priority: 8},   // High priority
		{NodeID: NodeID{5}, Priority: 3},   // Low priority
	}

	exclude := make(map[NodeID]bool)

	// Select peers with priority
	selected := fm.SelectTargetsWithPriority(targets, exclude)

	// Should select 3 peers (fanout = 3)
	assert.Equal(t, 3, len(selected))

	// First selected should be highest priority (NodeID{1}, priority 10)
	assert.Equal(t, NodeID{1}, selected[0])

	// Second should be NodeID{4} (priority 8)
	assert.Equal(t, NodeID{4}, selected[1])

	// Third should be NodeID{2} (priority 5)
	assert.Equal(t, NodeID{2}, selected[2])
}

func TestFanoutManager_SelectTargetsWithPriority_WithExclusions(t *testing.T) {
	fm := NewFanoutManager(2)

	targets := []GossipTarget{
		{NodeID: NodeID{1}, Priority: 10},
		{NodeID: NodeID{2}, Priority: 8},
		{NodeID: NodeID{3}, Priority: 5},
	}

	// Exclude highest priority target
	exclude := make(map[NodeID]bool)
	exclude[NodeID{1}] = true

	selected := fm.SelectTargetsWithPriority(targets, exclude)

	// Should select 2 peers (excluding NodeID{1})
	assert.Equal(t, 2, len(selected))
	assert.Equal(t, NodeID{2}, selected[0])
	assert.Equal(t, NodeID{3}, selected[1])
}

func TestFanoutManager_GetStats(t *testing.T) {
	fm := NewFanoutManager(3)

	// Trigger some gossip
	fm.ShouldGossip()
	fm.ShouldGossip()

	stats := fm.GetStats()

	assert.Equal(t, 3, stats.Fanout)
	assert.Equal(t, DefaultGossipPeriod, stats.GossipPeriod)
	assert.Equal(t, 2, stats.MsgCount)
	assert.NotZero(t, stats.LastGossip)
}

func TestFanoutManager_Randomness(t *testing.T) {
	fm := NewFanoutManager(2)

	// Create 10 peers
	allPeers := make([]NodeID, 10)
	for i := 0; i < 10; i++ {
		rand.Read(allPeers[i][:])
	}

	exclude := make(map[NodeID]bool)

	// Select peers multiple times
	selections := make(map[NodeID]int)
	for i := 0; i < 100; i++ {
		selected := fm.SelectPeers(allPeers, exclude)
		for _, peer := range selected {
			selections[peer]++
		}
	}

	// All peers should be selected at least once (randomness test)
	// With 100 iterations and fanout=2, each peer should be selected ~20 times
	// Allow wide margin for randomness
	for _, peer := range allPeers {
		count := selections[peer]
		assert.Greater(t, count, 5, "Peer should be selected multiple times (randomness)")
		assert.Less(t, count, 50, "Peer should not dominate selections")
	}
}

func BenchmarkFanoutManager_SelectPeers(b *testing.B) {
	fm := NewFanoutManager(3)

	// Create 100 peers
	allPeers := make([]NodeID, 100)
	for i := 0; i < 100; i++ {
		rand.Read(allPeers[i][:])
	}

	exclude := make(map[NodeID]bool)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fm.SelectPeers(allPeers, exclude)
	}
}

func BenchmarkFanoutManager_SelectTargetsWithPriority(b *testing.B) {
	fm := NewFanoutManager(3)

	// Create 100 targets with random priorities
	targets := make([]GossipTarget, 100)
	for i := 0; i < 100; i++ {
		rand.Read(targets[i].NodeID[:])
		targets[i].Priority = i % 20 // Priority 0-19
	}

	exclude := make(map[NodeID]bool)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fm.SelectTargetsWithPriority(targets, exclude)
	}
}
