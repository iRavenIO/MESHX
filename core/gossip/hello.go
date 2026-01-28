package gossip

import (
	"crypto/ed25519"
	"encoding/binary"
	"fmt"
)

const (
	HelloMagic   = uint32(0x4D455348) // "MESH" in hex
	HelloVersion = uint8(1)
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

	// Role (length-prefixed)
	roleLen := int(data[offset])
	offset++
	if offset+roleLen > len(data) {
		return nil, fmt.Errorf("invalid role length")
	}
	h.Role = string(data[offset : offset+roleLen])
	offset += roleLen

	// Timestamp
	if offset+8 > len(data) {
		return nil, fmt.Errorf("missing timestamp")
	}
	h.Timestamp = int64(binary.BigEndian.Uint64(data[offset : offset+8]))
	offset += 8

	// Signature (remaining bytes, expected to be 64 bytes)
	if offset < len(data) {
		h.Signature = make([]byte, len(data)-offset)
		copy(h.Signature, data[offset:])
	}

	return h, nil
}
