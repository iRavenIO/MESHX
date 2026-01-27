package node

import (
	"encoding/hex"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"go.uber.org/zap"
)

const (
	// Maximum number of flow mappings to keep in memory
	MaxFlowMappings = 2048

	// TTL for flow mappings (2 minutes of inactivity)
	FlowMappingTTL = 2 * time.Minute

	// How often to run garbage collection on stale mappings
	FlowMappingGCInterval = 30 * time.Second
)

// FlowOwner represents the client owner of a flow
type FlowOwner struct {
	// Client node ID (for 3-node topology: the actual client)
	ClientNodeID gossip.NodeID

	// Client session peer ID (same as ClientNodeID in 3-node topology)
	ClientSessionPeerID gossip.NodeID

	// Last time this mapping was accessed (for TTL eviction)
	LastSeen time.Time

	// Exit node ID (optional, for validation)
	ExitNodeID gossip.NodeID
}

// RelayFlowRoutes manages flow-to-client mappings for relay nodes
// This allows relays to route downlink chunks from exit back to the originating client
type RelayFlowRoutes struct {
	mu     sync.RWMutex
	routes map[dataplane.FlowID]*FlowOwner

	maxEntries int
	ttl        time.Duration

	logger *zap.Logger

	// GC control
	stopGC chan struct{}
	wg     sync.WaitGroup
}

// NewRelayFlowRoutes creates a new relay flow routing table
func NewRelayFlowRoutes(logger *zap.Logger) *RelayFlowRoutes {
	rfr := &RelayFlowRoutes{
		routes:     make(map[dataplane.FlowID]*FlowOwner),
		maxEntries: MaxFlowMappings,
		ttl:        FlowMappingTTL,
		logger:     logger,
		stopGC:     make(chan struct{}),
	}

	// Start garbage collection loop
	rfr.wg.Add(1)
	go rfr.gcLoop()

	return rfr
}

// RegisterFlowOwner registers a flow-to-client mapping
// Called when relay forwards FlowSetup from client to exit
func (rfr *RelayFlowRoutes) RegisterFlowOwner(flowID dataplane.FlowID, clientNodeID, clientSessionPeerID gossip.NodeID, exitNodeID gossip.NodeID) {
	rfr.mu.Lock()
	defer rfr.mu.Unlock()

	// Check if we need to evict oldest entry (bounded resource management)
	if len(rfr.routes) >= rfr.maxEntries {
		rfr.evictOldestLocked()
	}

	// Register or update mapping
	owner := &FlowOwner{
		ClientNodeID:        clientNodeID,
		ClientSessionPeerID: clientSessionPeerID,
		LastSeen:            time.Now(),
		ExitNodeID:          exitNodeID,
	}

	rfr.routes[flowID] = owner

	rfr.logger.Debug("Registered flow owner",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])),
		zap.String("client", hex.EncodeToString(clientNodeID[:8])),
		zap.String("exit", hex.EncodeToString(exitNodeID[:8])))
}

// LookupOwner looks up the client owner of a flow
// Returns (owner, true) if found, (nil, false) if not found
func (rfr *RelayFlowRoutes) LookupOwner(flowID dataplane.FlowID) (*FlowOwner, bool) {
	rfr.mu.RLock()
	defer rfr.mu.RUnlock()

	owner, exists := rfr.routes[flowID]
	if !exists {
		return nil, false
	}

	return owner, true
}

// Touch updates the LastSeen timestamp for a flow mapping
// Called when a chunk is successfully forwarded
func (rfr *RelayFlowRoutes) Touch(flowID dataplane.FlowID) {
	rfr.mu.Lock()
	defer rfr.mu.Unlock()

	if owner, exists := rfr.routes[flowID]; exists {
		owner.LastSeen = time.Now()
	}
}

// Delete removes a flow mapping
// Called when a flow is explicitly closed
func (rfr *RelayFlowRoutes) Delete(flowID dataplane.FlowID) {
	rfr.mu.Lock()
	defer rfr.mu.Unlock()

	delete(rfr.routes, flowID)

	rfr.logger.Debug("Deleted flow owner mapping",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])))
}

// Stop stops the garbage collection loop
func (rfr *RelayFlowRoutes) Stop() {
	close(rfr.stopGC)
	rfr.wg.Wait()
}

// gcLoop runs garbage collection on stale flow mappings
func (rfr *RelayFlowRoutes) gcLoop() {
	defer rfr.wg.Done()

	ticker := time.NewTicker(FlowMappingGCInterval)
	defer ticker.Stop()

	for {
		select {
		case <-rfr.stopGC:
			return
		case <-ticker.C:
			rfr.collectGarbage()
		}
	}
}

// collectGarbage removes stale flow mappings based on TTL
func (rfr *RelayFlowRoutes) collectGarbage() {
	rfr.mu.Lock()
	defer rfr.mu.Unlock()

	now := time.Now()
	toDelete := make([]dataplane.FlowID, 0)

	// Find stale entries
	for flowID, owner := range rfr.routes {
		if now.Sub(owner.LastSeen) > rfr.ttl {
			toDelete = append(toDelete, flowID)
		}
	}

	// Delete stale entries
	for _, flowID := range toDelete {
		delete(rfr.routes, flowID)
	}

	if len(toDelete) > 0 {
		rfr.logger.Debug("Garbage collected stale flow mappings",
			zap.Int("count", len(toDelete)),
			zap.Int("remaining", len(rfr.routes)))
	}
}

// evictOldestLocked evicts the oldest flow mapping (must hold lock)
func (rfr *RelayFlowRoutes) evictOldestLocked() {
	if len(rfr.routes) == 0 {
		return
	}

	var oldestFlowID dataplane.FlowID
	var oldestTime time.Time
	first := true

	// Find oldest entry
	for flowID, owner := range rfr.routes {
		if first || owner.LastSeen.Before(oldestTime) {
			oldestFlowID = flowID
			oldestTime = owner.LastSeen
			first = false
		}
	}

	// Delete oldest
	delete(rfr.routes, oldestFlowID)

	rfr.logger.Debug("Evicted oldest flow mapping (max entries reached)",
		zap.String("flow_id", hex.EncodeToString(oldestFlowID[:8])),
		zap.Int("remaining", len(rfr.routes)))
}

// GetStats returns statistics about the flow routing table
func (rfr *RelayFlowRoutes) GetStats() FlowRouteStats {
	rfr.mu.RLock()
	defer rfr.mu.RUnlock()

	return FlowRouteStats{
		TotalMappings: len(rfr.routes),
		MaxEntries:    rfr.maxEntries,
	}
}

// FlowRouteStats holds statistics for the flow routing table
type FlowRouteStats struct {
	TotalMappings int
	MaxEntries    int
}
