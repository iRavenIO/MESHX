package node

import (
	"encoding/hex"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/membership"
	"github.com/iRavenIO/MESHX/internal/transport"
	"go.uber.org/zap"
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
// Note: Full implementation requires proper QUIC stream handling
// This is a simplified version that will be completed with integration tests
func (n *Node) receiveLoop(sess *transport.Session, remoteNodeID gossip.NodeID) {
	defer func() {
		sess.Close()
		n.sessions.Delete(remoteNodeID)
		n.logger.Info("Receive loop stopped",
			zap.String("remote", hex.EncodeToString(remoteNodeID[:8])))
	}()

	n.logger.Info("Receive loop started (simplified for now)",
		zap.String("remote", hex.EncodeToString(remoteNodeID[:8])))

	// The receive loop will be fully implemented when we wire proper
	// QUIC connection handling in the integration tests
	// For now, just keep the session alive until context is done

	for {
		select {
		case <-n.ctx.Done():
			return
		case <-sess.CloseChan():
			return
		case <-time.After(30 * time.Second):
			// Keep-alive check
			if sess.IsClosed() {
				return
			}
		}
	}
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
