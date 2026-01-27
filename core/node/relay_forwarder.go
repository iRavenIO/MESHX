package node

import (
	"encoding/hex"
	"sync"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"go.uber.org/zap"
)

// RelayForwarderManager manages relay forwarding for this node
type RelayForwarderManager struct {
	forwarder *dataplane.RelayForwarder

	// Session routing: NextHopToken -> SessionIO
	nextHopRouting sync.Map

	logger *zap.Logger
}

// NewRelayForwarderManager creates a new relay forwarder manager
func NewRelayForwarderManager(nodeID gossip.NodeID, hopKey [32]byte, maxFlows int, logger *zap.Logger) (*RelayForwarderManager, error) {
	// Convert gossip.NodeID to dataplane.NodeID
	var dpNodeID dataplane.NodeID
	copy(dpNodeID[:], nodeID[:])

	forwarder, err := dataplane.NewRelayForwarder(dpNodeID, hopKey, maxFlows)
	if err != nil {
		return nil, err
	}

	return &RelayForwarderManager{
		forwarder: forwarder,
		logger:    logger,
	}, nil
}

// ProcessChunk processes and forwards a chunk through the relay
func (rfm *RelayForwarderManager) ProcessChunk(from gossip.NodeID, chunk *proto.Chunk) error {
	// Forward chunk through dataplane forwarder
	shouldForward, nextHopToken, err := rfm.forwarder.ForwardChunk(chunk)
	if err != nil {
		rfm.logger.Debug("Failed to forward chunk",
			zap.Error(err),
			zap.String("from", hex.EncodeToString(from[:8])))
		return err
	}

	if !shouldForward {
		// Drop chunk (TTL expired, rate limit, etc.)
		return nil
	}

	// Look up next-hop session
	nextHopKey := string(nextHopToken)
	sessionIOVal, ok := rfm.nextHopRouting.Load(nextHopKey)
	if !ok {
		rfm.logger.Debug("No route for next-hop token",
			zap.String("token", hex.EncodeToString(nextHopToken[:8])))
		// TODO: In production, implement route discovery or return error to sender
		return nil
	}

	sessionIO, ok := sessionIOVal.(dataplane_adapter.SessionIO)
	if !ok {
		rfm.logger.Error("Invalid sessionIO type")
		return nil
	}

	// Send forwarded chunk to next hop
	if err := sessionIO.SendChunk(nil, chunk); err != nil {
		rfm.logger.Debug("Failed to send chunk to next hop",
			zap.Error(err))
		return err
	}

	return nil
}

// RegisterNextHop registers a session for a next-hop token
func (rfm *RelayForwarderManager) RegisterNextHop(token []byte, sessionIO dataplane_adapter.SessionIO) {
	key := string(token)
	rfm.nextHopRouting.Store(key, sessionIO)
}

// UnregisterNextHop removes a next-hop registration
func (rfm *RelayForwarderManager) UnregisterNextHop(token []byte) {
	key := string(token)
	rfm.nextHopRouting.Delete(key)
}

// GetStats returns forwarder statistics
func (rfm *RelayForwarderManager) GetStats() dataplane.RelayStats {
	return rfm.forwarder.GetStats()
}
