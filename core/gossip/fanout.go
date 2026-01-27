package gossip

import (
	"math/rand"
	"sync"
	"time"
)

// Fanout limits for gossip dissemination
const (
	DefaultFanout       = 3              // Number of peers to forward each message to
	MaxFanout           = 10             // Maximum fanout to prevent storms
	DefaultGossipPeriod = 1 * time.Second // How often to gossip
)

// FanoutManager manages bounded gossip dissemination to prevent storms
type FanoutManager struct {
	// Configuration
	fanout       int           // Number of peers to gossip to
	gossipPeriod time.Duration // Gossip interval

	// Rate limiting
	lastGossip time.Time
	msgCount   int // Messages sent in current period
	p0Count    int // P0 messages sent (separate tracking)

	// Peer selection randomness
	rng *rand.Rand

	mu sync.Mutex
}

// NewFanoutManager creates a new fanout manager
func NewFanoutManager(fanout int) *FanoutManager {
	if fanout <= 0 || fanout > MaxFanout {
		fanout = DefaultFanout
	}

	return &FanoutManager{
		fanout:       fanout,
		gossipPeriod: DefaultGossipPeriod,
		lastGossip:   time.Now(),
		rng:          rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// SelectPeers selects a random subset of peers for gossip dissemination
// Returns up to fanout peers, excluding the sender and already-seen peers
func (fm *FanoutManager) SelectPeers(allPeers []NodeID, exclude map[NodeID]bool) []NodeID {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	// Filter out excluded peers
	candidates := make([]NodeID, 0, len(allPeers))
	for _, peer := range allPeers {
		if !exclude[peer] {
			candidates = append(candidates, peer)
		}
	}

	// No candidates
	if len(candidates) == 0 {
		return nil
	}

	// If we have fewer candidates than fanout, return all
	if len(candidates) <= fm.fanout {
		return candidates
	}

	// Shuffle and select fanout peers
	fm.rng.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})

	return candidates[:fm.fanout]
}

// ShouldGossip checks if we should gossip based on rate limiting
func (fm *FanoutManager) ShouldGossip() bool {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	now := time.Now()

	// Check if we're in a new gossip period
	if now.Sub(fm.lastGossip) >= fm.gossipPeriod {
		fm.lastGossip = now
		fm.msgCount = 0
		fm.p0Count = 0 // Reset P0 count as well
		return true
	}

	// Check if we've exceeded rate limit in current period
	if fm.msgCount >= 100 { // Max 100 messages per period
		return false
	}

	fm.msgCount++
	return true
}

// ShouldGossipP0 checks if we should gossip a P0 (high-priority) message
// P0 messages bypass normal rate limits but are still tracked for bandwidth caps
func (fm *FanoutManager) ShouldGossipP0() bool {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	// P0 messages always allowed (bypass normal rate limits)
	// But tracked separately for monitoring and global bandwidth enforcement
	fm.p0Count++
	return true
}

// RecordGossip records that a gossip message was sent
func (fm *FanoutManager) RecordGossip() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.msgCount++
}

// GetFanout returns the configured fanout
func (fm *FanoutManager) GetFanout() int {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	return fm.fanout
}

// SetFanout updates the fanout (bounded to MaxFanout)
func (fm *FanoutManager) SetFanout(fanout int) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if fanout <= 0 {
		fanout = DefaultFanout
	}
	if fanout > MaxFanout {
		fanout = MaxFanout
	}

	fm.fanout = fanout
}

// GossipTarget represents a peer to gossip to
type GossipTarget struct {
	NodeID   NodeID
	Priority int // Higher priority = gossip first
}

// SelectTargetsWithPriority selects peers with priority-based selection
// Useful for ensuring critical messages reach key nodes first
func (fm *FanoutManager) SelectTargetsWithPriority(targets []GossipTarget, exclude map[NodeID]bool) []NodeID {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	// Filter and sort by priority
	candidates := make([]GossipTarget, 0, len(targets))
	for _, target := range targets {
		if !exclude[target.NodeID] {
			candidates = append(candidates, target)
		}
	}

	if len(candidates) == 0 {
		return nil
	}

	// Sort by priority (descending)
	for i := 0; i < len(candidates)-1; i++ {
		for j := i + 1; j < len(candidates); j++ {
			if candidates[i].Priority < candidates[j].Priority {
				candidates[i], candidates[j] = candidates[j], candidates[i]
			}
		}
	}

	// Select up to fanout, prioritizing high-priority targets
	selectCount := fm.fanout
	if selectCount > len(candidates) {
		selectCount = len(candidates)
	}

	selected := make([]NodeID, selectCount)
	for i := 0; i < selectCount; i++ {
		selected[i] = candidates[i].NodeID
	}

	return selected
}

// GetStats returns fanout manager statistics
func (fm *FanoutManager) GetStats() FanoutStats {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	return FanoutStats{
		Fanout:       fm.fanout,
		GossipPeriod: fm.gossipPeriod,
		MsgCount:     fm.msgCount,
		P0Count:      fm.p0Count,
		LastGossip:   fm.lastGossip,
	}
}

// FanoutStats holds fanout manager statistics
type FanoutStats struct {
	Fanout       int
	GossipPeriod time.Duration
	MsgCount     int
	P0Count      int // P0 (high-priority) messages sent
	LastGossip   time.Time
}
