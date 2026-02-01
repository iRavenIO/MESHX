package node

import (
	"encoding/hex"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/membership"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"github.com/quic-go/quic-go"
	"go.uber.org/zap"
	protobuf "google.golang.org/protobuf/proto"
)

// startGossip initializes gossip-related components
func (n *Node) startGossip() {
	// Start gossip send loop
	n.wg.Add(1)
	go n.gossipSendLoop()

	n.logger.Info("Gossip subsystem started")
}

// gossipSendLoop periodically sends gossip messages to neighbors
func (n *Node) gossipSendLoop() {
	defer n.wg.Done()

	ticker := time.NewTicker(n.config.GossipInterval)
	defer ticker.Stop()

	n.logger.Info("Gossip send loop started")

	for {
		select {
		case <-n.ctx.Done():
			n.logger.Info("Gossip send loop stopping")
			return
		case <-ticker.C:
			n.sendGossipRound()
		}
	}
}

// sendGossipRound sends gossip messages to neighbors
func (n *Node) sendGossipRound() {
	// Get healthy neighbors
	peers := n.neighborTable.GetHealthyPeers()
	if len(peers) == 0 {
		n.logger.Debug("No healthy peers for gossip")
		return
	}

	// Send ping messages to neighbors for liveness detection
	n.sendPingMessages(peers)

	// TODO: Send admin anti-entropy digests
	// TODO: Fan out pending admin artifacts (P0)
	// TODO: Send membership updates (P1)
	// TODO: Send path hints (P2)
}

// sendPingMessages sends ping messages to peers for liveness detection
func (n *Node) sendPingMessages(peers []*membership.Peer) {
	for _, peer := range peers {
		// Check if we have a session for this peer
		sessionVal, exists := n.sessions.Load(peer.NodeID)
		if !exists {
			continue
		}

		sess, ok := sessionVal.(*transport.Session)
		if !ok || sess.IsClosed() {
			continue
		}

		// Create ping message
		msg := gossip.NewMessageEnvelope(gossip.MessageTypePing, n.nodeID, 5, []byte{})
		if err := msg.Sign(n.config.IdentityKey.PrivateKey); err != nil {
			n.logger.Error("Failed to sign ping message", zap.Error(err))
			continue
		}

		// Encode message
		msgBytes, err := msg.Encode()
		if err != nil {
			n.logger.Error("Failed to encode ping message", zap.Error(err))
			continue
		}

		// Send over session
		if err := sess.SendMessage(msgBytes); err != nil {
			n.logger.Debug("Failed to send ping",
				zap.String("peer", hex.EncodeToString(peer.NodeID[:])),
				zap.Error(err))
			continue
		}

		n.logger.Debug("Sent ping",
			zap.String("peer", hex.EncodeToString(peer.NodeID[:8])))
	}
}

// receiveLoop receives and processes messages from a session
func (n *Node) receiveLoop(sess *transport.Session, remoteNodeID gossip.NodeID, adapter *dataplane_adapter.QUICSessionIO) {
	defer func() {
		// Close adapter first
		if adapter != nil {
			adapter.Close()
		}
		sess.Close()
		n.sessions.Delete(remoteNodeID)
		n.sessionAdapters.Delete(remoteNodeID)
		n.logger.Info("Receive loop stopped",
			zap.String("remote", hex.EncodeToString(remoteNodeID[:8])))
	}()

	n.logger.Info("Receive loop started",
		zap.String("remote", hex.EncodeToString(remoteNodeID[:8])))

	conn := sess.GetConnection()

	for {
		// Check if context is done
		select {
		case <-n.ctx.Done():
			return
		case <-sess.CloseChan():
			return
		default:
		}

		// Accept next stream
		stream, err := conn.AcceptStream(n.ctx)
		if err != nil {
			if n.ctx.Err() != nil {
				// Context cancelled, shutting down
				return
			}
			n.logger.Debug("Failed to accept stream", zap.Error(err))
			continue
		}

		// Handle stream in goroutine with WaitGroup tracking (Phase 5.6 Sprint 1)
		n.wg.Add(1)
		go n.handleStream(sess, remoteNodeID, stream)
	}
}

// handleStream processes a single QUIC stream
func (n *Node) handleStream(sess *transport.Session, remoteNodeID gossip.NodeID, stream interface{}) {
	defer n.wg.Done() // Phase 5.6 Sprint 1: Track goroutine lifecycle

	// Type assert to quic.Stream
	qstream, ok := stream.(quic.Stream)
	if !ok {
		n.logger.Error("Failed to type assert stream to quic.Stream")
		return
	}
	defer qstream.Close()

	// Receive message
	msgBytes, err := sess.ReceiveMessage(qstream)
	if err != nil {
		n.logger.Debug("Failed to receive message", zap.Error(err))
		return
	}

	// Phase 5.6 Sprint 4: Assert session exists in debug mode
	if n.config.DebugMode {
		_, sessionExists := n.sessions.Load(remoteNodeID)
		n.assertInvariant(sessionExists, "Received message from untracked session",
			zap.String("remote_node", hex.EncodeToString(remoteNodeID[:8])))
	}

	// Update session last activity (Phase 5.6 Sprint 2)
	now := time.Now()
	n.sessionLastActivity.Store(remoteNodeID, &now)

	// Decode message envelope
	envelope, err := gossip.Decode(msgBytes)
	if err != nil {
		n.logger.Debug("Failed to decode message", zap.Error(err))
		return
	}

	// Verify signature (we use the remoteNodeID to get the public key from session)
	// For now, we skip signature verification since we already verified identity in handshake
	// Full implementation would store peer public keys and verify here
	// TODO: Add signature verification with peer public key

	// Process message based on type
	n.processMessage(sess, remoteNodeID, envelope)
}

// processMessage routes and processes a message based on its type
func (n *Node) processMessage(sess *transport.Session, remoteNodeID gossip.NodeID, envelope *gossip.MessageEnvelope) {
	switch envelope.Type {
	case gossip.MessageTypePing:
		n.handlePing(sess, remoteNodeID, envelope)
	case gossip.MessageTypePong:
		n.handlePong(sess, remoteNodeID, envelope)
	case gossip.MessageTypeAdminArtifact:
		n.handleAdminArtifact(sess, remoteNodeID, envelope)
	case gossip.MessageTypeChunk:
		n.handleChunk(sess, remoteNodeID, envelope)
	case gossip.MessageTypeFlowSetup:
		n.handleFlowSetup(sess, remoteNodeID, envelope)
	case gossip.MessageTypeFlowSetupAck:
		n.handleFlowSetupAck(sess, remoteNodeID, envelope)
	default:
		n.logger.Debug("Unknown message type",
			zap.Uint8("type", uint8(envelope.Type)))
	}
}

// handlePing handles a ping message by responding with pong
func (n *Node) handlePing(sess *transport.Session, remoteNodeID gossip.NodeID, envelope *gossip.MessageEnvelope) {
	n.logger.Debug("Received ping",
		zap.String("from", hex.EncodeToString(remoteNodeID[:8])))

	// Create pong response
	pong := gossip.NewMessageEnvelope(gossip.MessageTypePong, n.nodeID, 5, []byte{})
	if err := pong.Sign(n.config.IdentityKey.PrivateKey); err != nil {
		n.logger.Error("Failed to sign pong", zap.Error(err))
		return
	}

	// Encode and send
	pongBytes, err := pong.Encode()
	if err != nil {
		n.logger.Error("Failed to encode pong", zap.Error(err))
		return
	}

	if err := sess.SendMessage(pongBytes); err != nil {
		n.logger.Debug("Failed to send pong", zap.Error(err))
		return
	}

	n.logger.Debug("Sent pong",
		zap.String("to", hex.EncodeToString(remoteNodeID[:8])))
}

// handlePong handles a pong response
func (n *Node) handlePong(sess *transport.Session, remoteNodeID gossip.NodeID, envelope *gossip.MessageEnvelope) {
	n.logger.Debug("Received pong",
		zap.String("from", hex.EncodeToString(remoteNodeID[:8])))

	// Update liveness in neighbor table
	// (neighbor table integration will be added when we wire full membership)
}

// handleAdminArtifact handles admin artifact messages
func (n *Node) handleAdminArtifact(sess *transport.Session, remoteNodeID gossip.NodeID, envelope *gossip.MessageEnvelope) {
	if n.adminState == nil {
		return
	}

	// Decode admin artifact message
	adminMsg, err := gossip.DecodeAdminArtifactMessage(envelope.Payload)
	if err != nil {
		n.logger.Error("Failed to decode admin artifact message", zap.Error(err))
		return
	}

	n.logger.Debug("Received admin artifact",
		zap.String("from", hex.EncodeToString(remoteNodeID[:8])),
		zap.Int("artifacts", len(adminMsg.Artifacts)))

	// Apply each artifact
	for _, artifactBytes := range adminMsg.Artifacts {
		if err := n.ApplyAdminArtifact(artifactBytes); err != nil {
			n.logger.Debug("Failed to apply artifact", zap.Error(err))
			continue
		}
	}
}

// handleChunk handles dataplane chunk messages
func (n *Node) handleChunk(sess *transport.Session, remoteNodeID gossip.NodeID, envelope *gossip.MessageEnvelope) {
	// Deserialize chunk from payload
	var chunk proto.Chunk
	if err := protobuf.Unmarshal(envelope.Payload, &chunk); err != nil {
		n.logger.Debug("Failed to unmarshal chunk", zap.Error(err))
		return
	}

	// Look up session adapter
	adapterRaw, ok := n.sessionAdapters.Load(remoteNodeID)
	if !ok {
		n.logger.Debug("No adapter for session",
			zap.String("remote", hex.EncodeToString(remoteNodeID[:8])))
		return
	}

	adapter, ok := adapterRaw.(*dataplane_adapter.QUICSessionIO)
	if !ok {
		n.logger.Error("Invalid adapter type")
		return
	}

	// Forward to adapter's chunk handler
	adapter.HandleIncomingChunk(&chunk)
}

// handleFlowSetup handles flow setup requests (Phase 5.5)
func (n *Node) handleFlowSetup(sess *transport.Session, remoteNodeID gossip.NodeID, envelope *gossip.MessageEnvelope) {
	// Relay nodes forward FlowSetup to exit node
	if n.config.Role == NodeRoleRelay {
		// Deserialize to get exit node ID
		var flowSetup proto.FlowSetup
		if err := protobuf.Unmarshal(envelope.Payload, &flowSetup); err != nil {
			n.logger.Debug("Failed to unmarshal FlowSetup for forwarding", zap.Error(err))
			return
		}

		// Extract exit node ID and flow ID
		var exitNodeID gossip.NodeID
		copy(exitNodeID[:], flowSetup.ExitNodeId)

		var flowID dataplane.FlowID
		copy(flowID[:], flowSetup.FlowId)

		n.logger.Debug("Forwarding FlowSetup to exit",
			zap.String("exit_node", hex.EncodeToString(exitNodeID[:8])),
			zap.String("from_client", hex.EncodeToString(remoteNodeID[:8])),
			zap.String("flow_id", hex.EncodeToString(flowID[:8])))

		// Look up session to exit node
		sessRaw, ok := n.sessions.Load(exitNodeID)
		if !ok {
			// Phase 5.8: Auto-select any available exit node if specified one not found
			n.logger.Debug("Specified exit not found, auto-selecting available exit",
				zap.String("requested_exit", hex.EncodeToString(exitNodeID[:8])))

			// Find any connected exit node
			var foundExit bool
			n.sessions.Range(func(key, value interface{}) bool {
				sess := value.(*transport.Session)
				if sess.GetRole() == "exit" {
					sessRaw = sess
					exitNodeID = key.(gossip.NodeID)
					foundExit = true
					n.logger.Info("Auto-selected exit node",
						zap.String("exit", hex.EncodeToString(exitNodeID[:8])))
					return false // stop iteration
				}
				return true // continue
			})

			if !foundExit {
				n.logger.Warn("No exit nodes available for FlowSetup forwarding")
				return
			}
		}

		exitSession := sessRaw.(*transport.Session)

		// Forward the envelope to exit
		envBytes, err := envelope.Encode()
		if err != nil {
			n.logger.Error("Failed to encode FlowSetup for forwarding", zap.Error(err))
			return
		}

		if err := exitSession.SendMessage(envBytes); err != nil {
			n.logger.Debug("Failed to forward FlowSetup to exit", zap.Error(err))
			return
		}

		// Register flow-to-client mapping for return routing (Phase 5.5)
		if n.relayFlowRoutes != nil {
			n.relayFlowRoutes.RegisterFlowOwner(flowID, remoteNodeID, remoteNodeID, exitNodeID)
			n.logger.Debug("Registered flow return route",
				zap.String("flow_id", hex.EncodeToString(flowID[:8])),
				zap.String("client", hex.EncodeToString(remoteNodeID[:8])))
		}

		return
	}

	// Only exit nodes process FlowSetup
	if n.config.Role != NodeRoleExit {
		n.logger.Debug("Received FlowSetup on non-exit/non-relay node, ignoring")
		return
	}

	// Deserialize FlowSetup
	var flowSetup proto.FlowSetup
	if err := protobuf.Unmarshal(envelope.Payload, &flowSetup); err != nil {
		n.logger.Debug("Failed to unmarshal FlowSetup", zap.Error(err))
		return
	}

	n.logger.Info("Received FlowSetup",
		zap.String("from", hex.EncodeToString(remoteNodeID[:8])),
		zap.String("flow_id", hex.EncodeToString(flowSetup.FlowId[:8])))

	// Look up session adapter
	adapterRaw, ok := n.sessionAdapters.Load(remoteNodeID)
	if !ok {
		n.logger.Debug("No adapter for FlowSetup sender")
		return
	}

	adapter, ok := adapterRaw.(dataplane_adapter.SessionIO)
	if !ok {
		n.logger.Error("Invalid adapter type")
		return
	}

	// Process flow setup via exit handler
	if n.exitHandler != nil {
		ack, err := n.exitHandler.ProcessFlowSetup(&flowSetup, remoteNodeID, adapter)
		if err != nil {
			n.logger.Debug("Failed to process FlowSetup", zap.Error(err))
			return
		}

		// Send FlowSetupAck back to client
		ackBytes, err := protobuf.Marshal(ack)
		if err != nil {
			n.logger.Error("Failed to marshal FlowSetupAck", zap.Error(err))
			return
		}

		// Create message envelope
		ackEnvelope := gossip.NewMessageEnvelope(gossip.MessageTypeFlowSetupAck, n.nodeID, 5, ackBytes)
		if err := ackEnvelope.Sign(n.config.IdentityKey.PrivateKey); err != nil {
			n.logger.Error("Failed to sign FlowSetupAck", zap.Error(err))
			return
		}

		// Encode and send
		envBytes, err := ackEnvelope.Encode()
		if err != nil {
			n.logger.Error("Failed to encode FlowSetupAck envelope", zap.Error(err))
			return
		}

		if err := sess.SendMessage(envBytes); err != nil {
			n.logger.Debug("Failed to send FlowSetupAck", zap.Error(err))
			return
		}

		n.logger.Info("Sent FlowSetupAck",
			zap.String("to", hex.EncodeToString(remoteNodeID[:8])),
			zap.String("flow_id", hex.EncodeToString(flowSetup.FlowId[:8])))
	}
}

// handleFlowSetupAck handles flow setup acknowledgments (Phase 5.5)
func (n *Node) handleFlowSetupAck(sess *transport.Session, remoteNodeID gossip.NodeID, envelope *gossip.MessageEnvelope) {
	// Only clients handle FlowSetupAck
	if n.config.Role != NodeRoleClient {
		n.logger.Debug("Received FlowSetupAck on non-client node, ignoring")
		return
	}

	// Deserialize FlowSetupAck
	var flowSetupAck proto.FlowSetupAck
	if err := protobuf.Unmarshal(envelope.Payload, &flowSetupAck); err != nil {
		n.logger.Debug("Failed to unmarshal FlowSetupAck", zap.Error(err))
		return
	}

	n.logger.Info("Received FlowSetupAck",
		zap.String("from", hex.EncodeToString(remoteNodeID[:8])),
		zap.String("flow_id", hex.EncodeToString(flowSetupAck.FlowId[:8])))

	// TODO: Forward to client SDK flow handler
	// This will be wired when we integrate the client SDK more tightly
}

// SendAdminArtifact sends an admin artifact to all neighbors (P0 priority)
func (n *Node) SendAdminArtifact(artifactBytes []byte) error {
	// Create admin artifact message
	adminMsg := &gossip.AdminArtifactMessage{
		Artifacts: [][]byte{artifactBytes},
	}

	msgBytes, err := gossip.EncodeAdminArtifactMessage(adminMsg)
	if err != nil {
		return fmt.Errorf("failed to encode admin artifact: %w", err)
	}

	// Create message envelope
	envelope := gossip.NewMessageEnvelope(gossip.MessageTypeAdminArtifact, n.nodeID, 5, msgBytes)
	if err := envelope.Sign(n.config.IdentityKey.PrivateKey); err != nil {
		return fmt.Errorf("failed to sign message: %w", err)
	}

	envBytes, err := envelope.Encode()
	if err != nil {
		return fmt.Errorf("failed to encode envelope: %w", err)
	}

	// Send to all healthy neighbors (P0 priority - urgent)
	peers := n.neighborTable.GetHealthyPeers()
	successCount := 0

	for _, peer := range peers {
		sessionVal, exists := n.sessions.Load(peer.NodeID)
		if !exists {
			continue
		}

		sess, ok := sessionVal.(*transport.Session)
		if !ok || sess.IsClosed() {
			continue
		}

		if err := sess.SendMessage(envBytes); err != nil {
			n.logger.Debug("Failed to send admin artifact",
				zap.String("peer", hex.EncodeToString(peer.NodeID[:8])),
				zap.Error(err))
			continue
		}

		successCount++
	}

	n.logger.Info("Sent admin artifact",
		zap.Int("peers", len(peers)),
		zap.Int("success", successCount))

	return nil
}
