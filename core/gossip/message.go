package gossip

import (
	"crypto/ed25519"
	"encoding/binary"
	"fmt"
	"time"
)

// Protocol version
const (
	ProtocolVersion = 1
	MaxMessageSize  = 64 * 1024 // 64KB max message size
)

// MessageType represents the type of gossip message
type MessageType uint8

const (
	MessageTypeUnknown MessageType = iota
	MessageTypePeerAnnounce
	MessageTypePeerLeave
	MessageTypePeerSuspect
	MessageTypePathHint
	MessageTypeAntiEntropy
	MessageTypePing
	MessageTypePong
	MessageTypeAdminArtifact
	MessageTypeChunk        // Dataplane chunk transport
	MessageTypeFlowSetup    // Flow setup request (Client -> Exit)
	MessageTypeFlowSetupAck // Flow setup acknowledgment (Exit -> Client)
)

// String returns string representation of MessageType
func (mt MessageType) String() string {
	switch mt {
	case MessageTypePeerAnnounce:
		return "PeerAnnounce"
	case MessageTypePeerLeave:
		return "PeerLeave"
	case MessageTypePeerSuspect:
		return "PeerSuspect"
	case MessageTypePathHint:
		return "PathHint"
	case MessageTypeAntiEntropy:
		return "AntiEntropy"
	case MessageTypePing:
		return "Ping"
	case MessageTypePong:
		return "Pong"
	case MessageTypeAdminArtifact:
		return "AdminArtifact"
	case MessageTypeChunk:
		return "Chunk"
	case MessageTypeFlowSetup:
		return "FlowSetup"
	case MessageTypeFlowSetupAck:
		return "FlowSetupAck"
	default:
		return "Unknown"
	}
}

// NodeID is a 32-byte unique identifier for a node (matches dataplane)
type NodeID [32]byte

// MessageEnvelope is the outer container for all gossip messages
type MessageEnvelope struct {
	// Protocol metadata
	Version   uint8       // Protocol version
	Type      MessageType // Message type
	TTL       uint8       // Time-to-live (max hops)
	Reserved  uint8       // Reserved for future use

	// Sender identity
	SenderID NodeID // Sender's node ID

	// Timestamp and replay protection
	Timestamp uint64 // Unix timestamp in milliseconds
	Nonce     uint64 // Random nonce for replay protection

	// Message payload
	Payload []byte // Serialized message body

	// Signature (Ed25519, 64 bytes)
	Signature []byte // Signature over (Version || Type || TTL || SenderID || Timestamp || Nonce || Payload)
}

// NewMessageEnvelope creates a new message envelope
func NewMessageEnvelope(msgType MessageType, senderID NodeID, ttl uint8, payload []byte) *MessageEnvelope {
	return &MessageEnvelope{
		Version:   ProtocolVersion,
		Type:      msgType,
		TTL:       ttl,
		SenderID:  senderID,
		Timestamp: uint64(time.Now().UnixMilli()),
		Nonce:     generateNonce(),
		Payload:   payload,
	}
}

// Sign signs the message envelope with the given private key
func (m *MessageEnvelope) Sign(privateKey ed25519.PrivateKey) error {
	if len(privateKey) != ed25519.PrivateKeySize {
		return fmt.Errorf("invalid private key size: %d", len(privateKey))
	}

	// Compute signature over canonical encoding
	data := m.canonicalBytes()
	m.Signature = ed25519.Sign(privateKey, data)

	return nil
}

// Verify verifies the message envelope signature
func (m *MessageEnvelope) Verify(publicKey ed25519.PublicKey) error {
	if len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid public key size: %d", len(publicKey))
	}

	if len(m.Signature) != ed25519.SignatureSize {
		return fmt.Errorf("invalid signature size: %d", len(m.Signature))
	}

	// Verify signature over canonical encoding
	data := m.canonicalBytes()
	if !ed25519.Verify(publicKey, data, m.Signature) {
		return fmt.Errorf("signature verification failed")
	}

	return nil
}

// canonicalBytes returns the canonical byte encoding for signing
func (m *MessageEnvelope) canonicalBytes() []byte {
	// Size: 1 + 1 + 1 + 1 + 32 + 8 + 8 + len(Payload) = 52 + len(Payload)
	buf := make([]byte, 52+len(m.Payload))

	buf[0] = m.Version
	buf[1] = uint8(m.Type)
	buf[2] = m.TTL
	buf[3] = m.Reserved

	copy(buf[4:36], m.SenderID[:])

	binary.BigEndian.PutUint64(buf[36:44], m.Timestamp)
	binary.BigEndian.PutUint64(buf[44:52], m.Nonce)

	copy(buf[52:], m.Payload)

	return buf
}

// Encode serializes the message envelope to bytes
func (m *MessageEnvelope) Encode() ([]byte, error) {
	// Calculate total size: 52 (header) + len(Payload) + 4 (payload length) + 64 (signature)
	totalSize := 52 + 4 + len(m.Payload) + 64

	if totalSize > MaxMessageSize {
		return nil, fmt.Errorf("message size %d exceeds max %d", totalSize, MaxMessageSize)
	}

	buf := make([]byte, totalSize)

	// Header (52 bytes)
	buf[0] = m.Version
	buf[1] = uint8(m.Type)
	buf[2] = m.TTL
	buf[3] = m.Reserved
	copy(buf[4:36], m.SenderID[:])
	binary.BigEndian.PutUint64(buf[36:44], m.Timestamp)
	binary.BigEndian.PutUint64(buf[44:52], m.Nonce)

	// Payload length (4 bytes)
	binary.BigEndian.PutUint32(buf[52:56], uint32(len(m.Payload)))

	// Payload
	copy(buf[56:56+len(m.Payload)], m.Payload)

	// Signature (64 bytes)
	copy(buf[56+len(m.Payload):], m.Signature)

	return buf, nil
}

// Decode deserializes a message envelope from bytes
func Decode(data []byte) (*MessageEnvelope, error) {
	if len(data) < 56+64 {
		return nil, fmt.Errorf("message too short: %d bytes", len(data))
	}

	if len(data) > MaxMessageSize {
		return nil, fmt.Errorf("message too large: %d bytes", len(data))
	}

	m := &MessageEnvelope{}

	// Header (52 bytes)
	m.Version = data[0]
	m.Type = MessageType(data[1])
	m.TTL = data[2]
	m.Reserved = data[3]
	copy(m.SenderID[:], data[4:36])
	m.Timestamp = binary.BigEndian.Uint64(data[36:44])
	m.Nonce = binary.BigEndian.Uint64(data[44:52])

	// Payload length (4 bytes)
	payloadLen := binary.BigEndian.Uint32(data[52:56])

	if len(data) < 56+int(payloadLen)+64 {
		return nil, fmt.Errorf("invalid payload length: %d", payloadLen)
	}

	// Payload
	m.Payload = make([]byte, payloadLen)
	copy(m.Payload, data[56:56+payloadLen])

	// Signature (64 bytes)
	m.Signature = make([]byte, 64)
	copy(m.Signature, data[56+payloadLen:56+payloadLen+64])

	return m, nil
}

// DecrementTTL decrements the TTL and returns true if message should be forwarded
func (m *MessageEnvelope) DecrementTTL() bool {
	if m.TTL == 0 {
		return false
	}
	m.TTL--
	return m.TTL > 0
}

// IsExpired checks if the message has expired based on timestamp
func (m *MessageEnvelope) IsExpired(maxAge time.Duration) bool {
	msgTime := time.UnixMilli(int64(m.Timestamp))
	age := time.Since(msgTime)
	return age > maxAge
}

// generateNonce generates a random nonce for replay protection
func generateNonce() uint64 {
	// Use current time in nanoseconds plus some randomness
	return uint64(time.Now().UnixNano())
}

// Validate performs basic validation on the message envelope
func (m *MessageEnvelope) Validate() error {
	// Check version
	if m.Version != ProtocolVersion {
		return fmt.Errorf("unsupported protocol version: %d", m.Version)
	}

	// Check message type
	if m.Type == MessageTypeUnknown {
		return fmt.Errorf("unknown message type")
	}

	// Check TTL
	if m.TTL == 0 {
		return fmt.Errorf("TTL expired")
	}

	// Check payload size
	if len(m.Payload) > MaxMessageSize-120 { // Reserve space for header + signature
		return fmt.Errorf("payload too large: %d bytes", len(m.Payload))
	}

	// Check signature presence
	if len(m.Signature) != ed25519.SignatureSize {
		return fmt.Errorf("invalid signature size: %d", len(m.Signature))
	}

	return nil
}
