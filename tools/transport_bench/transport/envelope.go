package transport

import (
	"time"
)

// MessageKind identifies the type of message being sent.
type MessageKind int

const (
	KindControl MessageKind = iota // Control messages (FlowSetup, ACK, etc.)
	KindData                        // Data chunks
)

// String returns string representation of MessageKind.
func (mk MessageKind) String() string {
	switch mk {
	case KindControl:
		return "Control"
	case KindData:
		return "Data"
	default:
		return "Unknown"
	}
}

// Envelope represents a message being transmitted through the network.
// This is the unit that NetSim processes (delays, drops, etc.).
type Envelope struct {
	FromNode  string      // Source node ID
	ToNode    string      // Destination node ID
	Payload   []byte      // Message payload
	Kind      MessageKind // Message type
	Size      int         // Size in bytes
	SentAt    time.Time   // When sent (virtual time)
	DeliverAt time.Time   // When to deliver (virtual time + delay)
}

// NewEnvelope creates a new envelope.
func NewEnvelope(from, to string, payload []byte, kind MessageKind) *Envelope {
	return &Envelope{
		FromNode: from,
		ToNode:   to,
		Payload:  payload,
		Kind:     kind,
		Size:     len(payload),
		SentAt:   time.Now(),
	}
}

// MessageType identifies specific message types for the dataplane.
type MessageType byte

const (
	MsgTypeFlowSetup MessageType = iota
	MsgTypeFlowSetupAck
	MsgTypeChunk
	MsgTypeAck
	MsgTypePathSwitch
	MsgTypeFlowClose
)

// Message represents a decoded message payload.
type Message struct {
	Type    MessageType
	FlowID  [16]byte
	Seq     uint64
	Payload []byte
	Extra   map[string]interface{} // For extensibility
}
