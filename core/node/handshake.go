package node

import (
	"context"
	"crypto/ed25519"
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"github.com/quic-go/quic-go"
	"go.uber.org/zap"
)

const (
	HandshakeTimeout = 10 * time.Second
	HelloMagic       = gossip.HelloMagic
	HelloVersion     = gossip.HelloVersion
)

// Type aliases for backward compatibility
type HelloMessage = gossip.HelloMessage

var (
	SerializeHello   = gossip.SerializeHello
	DeserializeHello = gossip.DeserializeHello
)

func (n *Node) PerformHandshake(conn quic.Connection) (*transport.Session, gossip.NodeID, error) {
	// Send our Hello
	if err := n.sendHello(conn); err != nil {
		return nil, gossip.NodeID{}, fmt.Errorf("failed to send hello: %w", err)
	}

	// Receive peer's Hello
	remoteHello, err := n.receiveHello(conn)
	if err != nil {
		return nil, gossip.NodeID{}, fmt.Errorf("failed to receive hello: %w", err)
	}

	// Verify signature
	if !n.verifyHello(remoteHello) {
		return nil, gossip.NodeID{}, fmt.Errorf("invalid hello signature")
	}

	// Check timestamp freshness (within 5 minutes)
	now := time.Now().Unix()
	if abs(now-remoteHello.Timestamp) > 300 {
		return nil, gossip.NodeID{}, fmt.Errorf("hello timestamp too old/future")
	}

	// Convert NodeID
	var remoteGossipID gossip.NodeID
	copy(remoteGossipID[:], remoteHello.NodeID[:])

	// Check authorization (if admin state enabled)
	// Perform authorization checks if adminState is configured
	if n.adminState != nil {
		// Check if revoked
		if n.adminState.IsRevoked(remoteGossipID) {
			n.logger.Warn("Rejected revoked node", zap.String("node_id", fmt.Sprintf("%x", remoteHello.NodeID)))
			return nil, gossip.NodeID{}, fmt.Errorf("node is revoked")
		}

		// Check if authorized
		if !n.adminState.IsAuthorized(remoteGossipID) {
			n.logger.Warn("Rejected unauthorized node", zap.String("node_id", fmt.Sprintf("%x", remoteHello.NodeID)))
			return nil, gossip.NodeID{}, fmt.Errorf("node is not authorized")
		}
	} else {
		// No adminState: allow all connections (test/development mode only)
		// Production deployments MUST configure adminState
		n.logger.Debug("Accepting connection without authorization (no adminState configured)",
			zap.String("node_id", fmt.Sprintf("%x", remoteHello.NodeID)),
			zap.String("role", remoteHello.Role))
	}

	// Convert gossip.NodeID to crypto.NodeID
	var localCryptoID crypto.NodeID
	copy(localCryptoID[:], n.nodeID[:])

	// Create session after successful handshake
	sess := transport.NewSession(conn, localCryptoID, n.logger)
	sess.SetRemoteIdentity(localCryptoID, remoteHello.PublicKey, remoteHello.Role)
	sess.MarkEstablished()

	n.logger.Info("Handshake successful",
		zap.String("remote_node", fmt.Sprintf("%x", remoteHello.NodeID[:8])),
		zap.String("role", remoteHello.Role))

	return sess, remoteGossipID, nil
}

// sendHello sends our Hello message to the peer
func (n *Node) sendHello(conn quic.Connection) error {
	// Build Hello message
	hello := &HelloMessage{
		Magic:     HelloMagic,
		Version:   HelloVersion,
		Timestamp: time.Now().Unix(),
		PublicKey: n.config.IdentityKey.PublicKey,
		Role:      string(n.config.Role),
	}
	copy(hello.NodeID[:], n.nodeID[:])

	// Sign the message (serialize without signature first)
	msgToSign := SerializeHello(hello) // Signature is nil, so it won't be included
	signature := ed25519.Sign(n.config.IdentityKey.PrivateKey, msgToSign)
	hello.Signature = signature

	// Serialize with signature
	helloBytes := SerializeHello(hello)

	// Open stream and send (Phase 5.6 Sprint 2: 10s timeout)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return err
	}
	defer stream.Close()

	// Write message length (4 bytes) followed by message
	length := uint32(len(helloBytes))
	if err := binary.Write(stream, binary.BigEndian, length); err != nil {
		return err
	}

	if _, err := stream.Write(helloBytes); err != nil {
		return err
	}

	return nil
}

// receiveHello receives and deserializes a Hello message from the peer
func (n *Node) receiveHello(conn quic.Connection) (*HelloMessage, error) {
	// Accept a stream (Phase 5.6 Sprint 2: 10s timeout)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := conn.AcceptStream(ctx)
	if err != nil {
		return nil, err
	}
	defer stream.Close()

	// Read message length (4 bytes)
	var length uint32
	if err := binary.Read(stream, binary.BigEndian, &length); err != nil {
		return nil, err
	}

	// Sanity check on message length (max 10MB)
	if length > 10*1024*1024 {
		return nil, fmt.Errorf("message too large: %d", length)
	}

	// Read message
	helloBytes := make([]byte, length)
	if _, err := io.ReadFull(stream, helloBytes); err != nil {
		return nil, err
	}

	// Deserialize
	return DeserializeHello(helloBytes)
}

// verifyHello verifies the signature on a Hello message
func (n *Node) verifyHello(hello *HelloMessage) bool {
	if len(hello.Signature) != ed25519.SignatureSize {
		return false
	}

	// Save signature before nullifying
	sig := hello.Signature

	// Reconstruct message to verify (without signature)
	hello.Signature = nil
	msgToVerify := SerializeHello(hello)

	// Restore signature
	hello.Signature = sig

	// Verify signature
	return ed25519.Verify(hello.PublicKey, msgToVerify, sig)
}

// abs returns absolute value of int64
func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
