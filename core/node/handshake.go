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
	HelloMagic       = uint32(0x4D455348) // "MESH" in hex
	HelloVersion     = uint8(1)
)

// HelloMessage is exchanged during handshake to prove identity
type HelloMessage struct {
	Magic     uint32 // 0x4D455348 ("MESH")
	Version   uint8  // Protocol version
	NodeID    [32]byte
	PublicKey ed25519.PublicKey // 32 bytes
	Role      string             // "client", "relay", "exit"
	Timestamp int64              // Unix timestamp
	Signature []byte             // Ed25519 signature over (Magic|Version|NodeID|Role|Timestamp)
}

// SerializeHello serializes a HelloMessage for signing/transmission
func SerializeHello(h *HelloMessage) []byte {
	buf := make([]byte, 0, 256)

	// Magic (4 bytes)
	magicBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(magicBytes, h.Magic)
	buf = append(buf, magicBytes...)

	// Version (1 byte)
	buf = append(buf, h.Version)

	// NodeID (32 bytes)
	buf = append(buf, h.NodeID[:]...)

	// PublicKey (32 bytes)
	buf = append(buf, h.PublicKey...)

	// Role (length-prefixed string)
	roleBytes := []byte(h.Role)
	buf = append(buf, byte(len(roleBytes)))
	buf = append(buf, roleBytes...)

	// Timestamp (8 bytes)
	tsBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(tsBytes, uint64(h.Timestamp))
	buf = append(buf, tsBytes...)

	// Signature (64 bytes) - only included if present
	if len(h.Signature) > 0 {
		buf = append(buf, h.Signature...)
	}

	return buf
}

// DeserializeHello deserializes a HelloMessage
func DeserializeHello(data []byte) (*HelloMessage, error) {
	if len(data) < 78 { // 4+1+32+32+1+0+8 minimum
		return nil, fmt.Errorf("hello message too short")
	}

	h := &HelloMessage{}
	offset := 0

	// Magic
	h.Magic = binary.BigEndian.Uint32(data[offset : offset+4])
	offset += 4

	if h.Magic != HelloMagic {
		return nil, fmt.Errorf("invalid magic: %x", h.Magic)
	}

	// Version
	h.Version = data[offset]
	offset++

	// NodeID
	copy(h.NodeID[:], data[offset:offset+32])
	offset += 32

	// PublicKey
	h.PublicKey = make(ed25519.PublicKey, 32)
	copy(h.PublicKey, data[offset:offset+32])
	offset += 32

	// Role
	roleLen := int(data[offset])
	offset++
	if offset+roleLen > len(data) {
		return nil, fmt.Errorf("invalid role length")
	}
	h.Role = string(data[offset : offset+roleLen])
	offset += roleLen

	// Timestamp
	h.Timestamp = int64(binary.BigEndian.Uint64(data[offset : offset+8]))
	offset += 8

	// Signature (remaining bytes)
	if len(data) > offset {
		h.Signature = data[offset:]
	}

	return h, nil
}

// PerformHandshake performs the node identity handshake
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

	// Open stream and send
	stream, err := conn.OpenStreamSync(context.Background())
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
	// Accept a stream
	stream, err := conn.AcceptStream(context.Background())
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
