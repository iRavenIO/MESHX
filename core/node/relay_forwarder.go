package node

import (
	"encoding/hex"
	"sync"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"go.uber.org/zap"
	protobuf "google.golang.org/protobuf/proto"
)

// RelayForwarderManager manages relay forwarding for this node
type RelayForwarderManager struct {
	forwarder *dataplane.RelayForwarder
	hopCrypto *dataplane.HopCrypto // For extracting flow ID from downlink chunks

	// Session routing: NextHopToken -> SessionIO
	nextHopRouting sync.Map

	// Flow return routing (Phase 5.5)
	flowRoutes *RelayFlowRoutes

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

	// Create hop crypto for flow ID extraction
	hopCrypto, err := dataplane.NewHopCrypto(hopKey)
	if err != nil {
		return nil, err
	}

	return &RelayForwarderManager{
		forwarder: forwarder,
		hopCrypto: hopCrypto,
		logger:    logger,
	}, nil
}

// SetFlowRoutes sets the flow routing table (Phase 5.5)
func (rfm *RelayForwarderManager) SetFlowRoutes(routes *RelayFlowRoutes) {
	rfm.flowRoutes = routes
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

	// Phase 5.5: Check if this is a downlink chunk (Exit → Client)
	// by checking if the sender is the exit node for this flow
	var targetSessionIO dataplane_adapter.SessionIO
	if rfm.flowRoutes != nil {
		// Decrypt hop header to extract flow ID
		hopHeaderBytes, err := rfm.hopCrypto.DecryptHopHeader(chunk.HopHeaderCiphertext)
		if err == nil {
			var hopHeader proto.HopHeader
			if err := protobuf.Unmarshal(hopHeaderBytes, &hopHeader); err == nil {
				// Extract flow ID (full 16 bytes for Phase 5.5 MVP)
				var flowID dataplane.FlowID
				copy(flowID[:], hopHeader.LocalFlowId)

				// Check if we have a return route for this flow
				if owner, exists := rfm.flowRoutes.LookupOwner(flowID); exists {
					// Check if sender is the exit node (downlink) or client (uplink)
					// If sender == exit node, it's downlink (Exit → Client)
					// If sender == client node, it's uplink (Client → Exit)
					if from == owner.ExitNodeID {
						// This is a downlink chunk - route to client using flow mapping
						rfm.logger.Debug("Routing downlink chunk via flow mapping",
							zap.String("flow_id", hex.EncodeToString(flowID[:8])),
							zap.String("from_exit", hex.EncodeToString(from[:8])),
							zap.String("to_client", hex.EncodeToString(owner.ClientNodeID[:8])))

						// Look up client session
						clientKey := string(owner.ClientNodeID[:16])
						if sessionIOVal, ok := rfm.nextHopRouting.Load(clientKey); ok {
							if sessIO, ok := sessionIOVal.(dataplane_adapter.SessionIO); ok {
								targetSessionIO = sessIO
								// Touch the mapping to update LastSeen
								rfm.flowRoutes.Touch(flowID)
							}
						} else {
							rfm.logger.Debug("No session for flow owner (client disconnected?)",
								zap.String("client", hex.EncodeToString(owner.ClientNodeID[:8])))
							return nil
						}
					}
					// else: sender is client (uplink), fall through to use NextHopToken
				}
			}
		}
	}

	// If no flow route found, use NextHopToken (uplink path: Client → Exit)
	if targetSessionIO == nil {
		nextHopKey := string(nextHopToken)
		sessionIOVal, ok := rfm.nextHopRouting.Load(nextHopKey)
		if !ok {
			rfm.logger.Debug("No route for next-hop token",
				zap.String("token", hex.EncodeToString(nextHopToken[:8])))
			// TODO: In production, implement route discovery or return error to sender
			return nil
		}

		sessIO, typeOk := sessionIOVal.(dataplane_adapter.SessionIO)
		if !typeOk {
			rfm.logger.Error("Invalid sessionIO type")
			return nil
		}
		targetSessionIO = sessIO
	}

	// Send forwarded chunk to target
	if err := targetSessionIO.SendChunk(nil, chunk); err != nil {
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
