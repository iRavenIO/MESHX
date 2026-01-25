package membership

import (
	"encoding/binary"
	"errors"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
)

// SWIM Message Types
const (
	MsgTypePing       byte = 0x01
	MsgTypeAck        byte = 0x02
	MsgTypePingReq    byte = 0x03
	MsgTypeAlive      byte = 0x04
	MsgTypeSuspect    byte = 0x05
	MsgTypeFailed     byte = 0x06
)

var (
	ErrInvalidMessageType = errors.New("invalid message type")
	ErrMessageTooShort    = errors.New("message too short")
)

// PingMessage represents a SWIM ping message
// Wire format: [type:1][seq:8][incarnation:8][nodeID:32]
type PingMessage struct {
	Type        byte          // MsgTypePing
	SeqNo       uint64        // Sequence number for matching ack
	Incarnation uint64        // Sender's incarnation number
	NodeID      crypto.NodeID // Sender's node ID
}

// Serialize serializes a ping message to bytes
func (pm *PingMessage) Serialize() []byte {
	buf := make([]byte, 1+8+8+32)
	offset := 0

	buf[offset] = pm.Type
	offset++

	binary.BigEndian.PutUint64(buf[offset:], pm.SeqNo)
	offset += 8

	binary.BigEndian.PutUint64(buf[offset:], pm.Incarnation)
	offset += 8

	copy(buf[offset:], pm.NodeID[:])

	return buf
}

// DeserializePingMessage deserializes a ping message from bytes
func DeserializePingMessage(buf []byte) (*PingMessage, error) {
	if len(buf) < 1+8+8+32 {
		return nil, ErrMessageTooShort
	}

	if buf[0] != MsgTypePing {
		return nil, ErrInvalidMessageType
	}

	offset := 1

	seqNo := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	incarnation := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	var nodeID crypto.NodeID
	copy(nodeID[:], buf[offset:offset+32])

	return &PingMessage{
		Type:        MsgTypePing,
		SeqNo:       seqNo,
		Incarnation: incarnation,
		NodeID:      nodeID,
	}, nil
}

// AckMessage represents a SWIM ack message
// Wire format: [type:1][seq:8][incarnation:8][nodeID:32]
type AckMessage struct {
	Type        byte          // MsgTypeAck
	SeqNo       uint64        // Sequence number from ping
	Incarnation uint64        // Sender's incarnation number
	NodeID      crypto.NodeID // Sender's node ID
}

// Serialize serializes an ack message to bytes
func (am *AckMessage) Serialize() []byte {
	buf := make([]byte, 1+8+8+32)
	offset := 0

	buf[offset] = am.Type
	offset++

	binary.BigEndian.PutUint64(buf[offset:], am.SeqNo)
	offset += 8

	binary.BigEndian.PutUint64(buf[offset:], am.Incarnation)
	offset += 8

	copy(buf[offset:], am.NodeID[:])

	return buf
}

// DeserializeAckMessage deserializes an ack message from bytes
func DeserializeAckMessage(buf []byte) (*AckMessage, error) {
	if len(buf) < 1+8+8+32 {
		return nil, ErrMessageTooShort
	}

	if buf[0] != MsgTypeAck {
		return nil, ErrInvalidMessageType
	}

	offset := 1

	seqNo := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	incarnation := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	var nodeID crypto.NodeID
	copy(nodeID[:], buf[offset:offset+32])

	return &AckMessage{
		Type:        MsgTypeAck,
		SeqNo:       seqNo,
		Incarnation: incarnation,
		NodeID:      nodeID,
	}, nil
}

// PingReqMessage represents a SWIM ping-req message (indirect ping)
// Wire format: [type:1][seq:8][incarnation:8][source:32][target:32]
type PingReqMessage struct {
	Type        byte          // MsgTypePingReq
	SeqNo       uint64        // Sequence number
	Incarnation uint64        // Source's incarnation number
	Source      crypto.NodeID // Node requesting the ping
	Target      crypto.NodeID // Node to be pinged
}

// Serialize serializes a ping-req message to bytes
func (pr *PingReqMessage) Serialize() []byte {
	buf := make([]byte, 1+8+8+32+32)
	offset := 0

	buf[offset] = pr.Type
	offset++

	binary.BigEndian.PutUint64(buf[offset:], pr.SeqNo)
	offset += 8

	binary.BigEndian.PutUint64(buf[offset:], pr.Incarnation)
	offset += 8

	copy(buf[offset:], pr.Source[:])
	offset += 32

	copy(buf[offset:], pr.Target[:])

	return buf
}

// DeserializePingReqMessage deserializes a ping-req message from bytes
func DeserializePingReqMessage(buf []byte) (*PingReqMessage, error) {
	if len(buf) < 1+8+8+32+32 {
		return nil, ErrMessageTooShort
	}

	if buf[0] != MsgTypePingReq {
		return nil, ErrInvalidMessageType
	}

	offset := 1

	seqNo := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	incarnation := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	var source crypto.NodeID
	copy(source[:], buf[offset:offset+32])
	offset += 32

	var target crypto.NodeID
	copy(target[:], buf[offset:offset+32])

	return &PingReqMessage{
		Type:        MsgTypePingReq,
		SeqNo:       seqNo,
		Incarnation: incarnation,
		Source:      source,
		Target:      target,
	}, nil
}

// AliveMessage represents a SWIM alive announcement
// Wire format: [type:1][incarnation:8][nodeID:32][timestamp:8]
type AliveMessage struct {
	Type        byte          // MsgTypeAlive
	Incarnation uint64        // Node's incarnation number
	NodeID      crypto.NodeID // Node declaring itself alive
	Timestamp   int64         // Unix timestamp
}

// Serialize serializes an alive message to bytes
func (am *AliveMessage) Serialize() []byte {
	buf := make([]byte, 1+8+32+8)
	offset := 0

	buf[offset] = am.Type
	offset++

	binary.BigEndian.PutUint64(buf[offset:], am.Incarnation)
	offset += 8

	copy(buf[offset:], am.NodeID[:])
	offset += 32

	binary.BigEndian.PutUint64(buf[offset:], uint64(am.Timestamp))

	return buf
}

// DeserializeAliveMessage deserializes an alive message from bytes
func DeserializeAliveMessage(buf []byte) (*AliveMessage, error) {
	if len(buf) < 1+8+32+8 {
		return nil, ErrMessageTooShort
	}

	if buf[0] != MsgTypeAlive {
		return nil, ErrInvalidMessageType
	}

	offset := 1

	incarnation := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	var nodeID crypto.NodeID
	copy(nodeID[:], buf[offset:offset+32])
	offset += 32

	timestamp := int64(binary.BigEndian.Uint64(buf[offset:]))

	return &AliveMessage{
		Type:        MsgTypeAlive,
		Incarnation: incarnation,
		NodeID:      nodeID,
		Timestamp:   timestamp,
	}, nil
}

// SuspectMessage represents a SWIM suspect announcement
// Wire format: [type:1][incarnation:8][nodeID:32][from:32][timestamp:8]
type SuspectMessage struct {
	Type        byte          // MsgTypeSuspect
	Incarnation uint64        // Suspected node's incarnation
	NodeID      crypto.NodeID // Node being suspected
	From        crypto.NodeID // Node reporting the suspicion
	Timestamp   int64         // Unix timestamp
}

// Serialize serializes a suspect message to bytes
func (sm *SuspectMessage) Serialize() []byte {
	buf := make([]byte, 1+8+32+32+8)
	offset := 0

	buf[offset] = sm.Type
	offset++

	binary.BigEndian.PutUint64(buf[offset:], sm.Incarnation)
	offset += 8

	copy(buf[offset:], sm.NodeID[:])
	offset += 32

	copy(buf[offset:], sm.From[:])
	offset += 32

	binary.BigEndian.PutUint64(buf[offset:], uint64(sm.Timestamp))

	return buf
}

// DeserializeSuspectMessage deserializes a suspect message from bytes
func DeserializeSuspectMessage(buf []byte) (*SuspectMessage, error) {
	if len(buf) < 1+8+32+32+8 {
		return nil, ErrMessageTooShort
	}

	if buf[0] != MsgTypeSuspect {
		return nil, ErrInvalidMessageType
	}

	offset := 1

	incarnation := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	var nodeID crypto.NodeID
	copy(nodeID[:], buf[offset:offset+32])
	offset += 32

	var from crypto.NodeID
	copy(from[:], buf[offset:offset+32])
	offset += 32

	timestamp := int64(binary.BigEndian.Uint64(buf[offset:]))

	return &SuspectMessage{
		Type:        MsgTypeSuspect,
		Incarnation: incarnation,
		NodeID:      nodeID,
		From:        from,
		Timestamp:   timestamp,
	}, nil
}

// FailedMessage represents a SWIM failed announcement
// Wire format: [type:1][incarnation:8][nodeID:32][from:32][timestamp:8]
type FailedMessage struct {
	Type        byte          // MsgTypeFailed
	Incarnation uint64        // Failed node's incarnation
	NodeID      crypto.NodeID // Node being declared failed
	From        crypto.NodeID // Node reporting the failure
	Timestamp   int64         // Unix timestamp
}

// Serialize serializes a failed message to bytes
func (fm *FailedMessage) Serialize() []byte {
	buf := make([]byte, 1+8+32+32+8)
	offset := 0

	buf[offset] = fm.Type
	offset++

	binary.BigEndian.PutUint64(buf[offset:], fm.Incarnation)
	offset += 8

	copy(buf[offset:], fm.NodeID[:])
	offset += 32

	copy(buf[offset:], fm.From[:])
	offset += 32

	binary.BigEndian.PutUint64(buf[offset:], uint64(fm.Timestamp))

	return buf
}

// DeserializeFailedMessage deserializes a failed message from bytes
func DeserializeFailedMessage(buf []byte) (*FailedMessage, error) {
	if len(buf) < 1+8+32+32+8 {
		return nil, ErrMessageTooShort
	}

	if buf[0] != MsgTypeFailed {
		return nil, ErrInvalidMessageType
	}

	offset := 1

	incarnation := binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	var nodeID crypto.NodeID
	copy(nodeID[:], buf[offset:offset+32])
	offset += 32

	var from crypto.NodeID
	copy(from[:], buf[offset:offset+32])
	offset += 32

	timestamp := int64(binary.BigEndian.Uint64(buf[offset:]))

	return &FailedMessage{
		Type:        MsgTypeFailed,
		Incarnation: incarnation,
		NodeID:      nodeID,
		From:        from,
		Timestamp:   timestamp,
	}, nil
}

// DeserializeSWIMMessage deserializes any SWIM message from bytes
func DeserializeSWIMMessage(buf []byte) (interface{}, error) {
	if len(buf) < 1 {
		return nil, ErrMessageTooShort
	}

	switch buf[0] {
	case MsgTypePing:
		return DeserializePingMessage(buf)
	case MsgTypeAck:
		return DeserializeAckMessage(buf)
	case MsgTypePingReq:
		return DeserializePingReqMessage(buf)
	case MsgTypeAlive:
		return DeserializeAliveMessage(buf)
	case MsgTypeSuspect:
		return DeserializeSuspectMessage(buf)
	case MsgTypeFailed:
		return DeserializeFailedMessage(buf)
	default:
		return nil, ErrInvalidMessageType
	}
}

// SWIMMessageEnvelope wraps a SWIM message for gossip piggybacking
// This allows SWIM messages to be included in other gossip messages
type SWIMMessageEnvelope struct {
	Messages [][]byte  // Serialized SWIM messages
	TTL      uint8     // Hop limit for gossip dissemination
	SentAt   time.Time // Timestamp when first sent
}

// AddMessage adds a SWIM message to the envelope
func (se *SWIMMessageEnvelope) AddMessage(msg []byte) {
	if len(se.Messages) < 10 { // Limit to 10 piggybacked messages
		se.Messages = append(se.Messages, msg)
	}
}

// Size returns the total size of all messages in bytes
func (se *SWIMMessageEnvelope) Size() int {
	total := 0
	for _, msg := range se.Messages {
		total += len(msg)
	}
	return total
}
