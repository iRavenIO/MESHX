package membership

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPingMessageSerialization(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}

	ping := &PingMessage{
		Type:        MsgTypePing,
		SeqNo:       12345,
		Incarnation: 67890,
		NodeID:      nodeID,
	}

	// Serialize
	buf := ping.Serialize()
	assert.Equal(t, 1+8+8+32, len(buf))

	// Deserialize
	decoded, err := DeserializePingMessage(buf)
	require.NoError(t, err)

	assert.Equal(t, ping.Type, decoded.Type)
	assert.Equal(t, ping.SeqNo, decoded.SeqNo)
	assert.Equal(t, ping.Incarnation, decoded.Incarnation)
	assert.Equal(t, ping.NodeID, decoded.NodeID)
}

func TestAckMessageSerialization(t *testing.T) {
	nodeID := crypto.NodeID{4, 5, 6}

	ack := &AckMessage{
		Type:        MsgTypeAck,
		SeqNo:       54321,
		Incarnation: 98765,
		NodeID:      nodeID,
	}

	// Serialize
	buf := ack.Serialize()
	assert.Equal(t, 1+8+8+32, len(buf))

	// Deserialize
	decoded, err := DeserializeAckMessage(buf)
	require.NoError(t, err)

	assert.Equal(t, ack.Type, decoded.Type)
	assert.Equal(t, ack.SeqNo, decoded.SeqNo)
	assert.Equal(t, ack.Incarnation, decoded.Incarnation)
	assert.Equal(t, ack.NodeID, decoded.NodeID)
}

func TestPingReqMessageSerialization(t *testing.T) {
	source := crypto.NodeID{1, 1, 1}
	target := crypto.NodeID{2, 2, 2}

	pingReq := &PingReqMessage{
		Type:        MsgTypePingReq,
		SeqNo:       11111,
		Incarnation: 22222,
		Source:      source,
		Target:      target,
	}

	// Serialize
	buf := pingReq.Serialize()
	assert.Equal(t, 1+8+8+32+32, len(buf))

	// Deserialize
	decoded, err := DeserializePingReqMessage(buf)
	require.NoError(t, err)

	assert.Equal(t, pingReq.Type, decoded.Type)
	assert.Equal(t, pingReq.SeqNo, decoded.SeqNo)
	assert.Equal(t, pingReq.Incarnation, decoded.Incarnation)
	assert.Equal(t, pingReq.Source, decoded.Source)
	assert.Equal(t, pingReq.Target, decoded.Target)
}

func TestAliveMessageSerialization(t *testing.T) {
	nodeID := crypto.NodeID{7, 8, 9}
	now := time.Now().Unix()

	alive := &AliveMessage{
		Type:        MsgTypeAlive,
		Incarnation: 33333,
		NodeID:      nodeID,
		Timestamp:   now,
	}

	// Serialize
	buf := alive.Serialize()
	assert.Equal(t, 1+8+32+8, len(buf))

	// Deserialize
	decoded, err := DeserializeAliveMessage(buf)
	require.NoError(t, err)

	assert.Equal(t, alive.Type, decoded.Type)
	assert.Equal(t, alive.Incarnation, decoded.Incarnation)
	assert.Equal(t, alive.NodeID, decoded.NodeID)
	assert.Equal(t, alive.Timestamp, decoded.Timestamp)
}

func TestSuspectMessageSerialization(t *testing.T) {
	nodeID := crypto.NodeID{10, 11, 12}
	from := crypto.NodeID{13, 14, 15}
	now := time.Now().Unix()

	suspect := &SuspectMessage{
		Type:        MsgTypeSuspect,
		Incarnation: 44444,
		NodeID:      nodeID,
		From:        from,
		Timestamp:   now,
	}

	// Serialize
	buf := suspect.Serialize()
	assert.Equal(t, 1+8+32+32+8, len(buf))

	// Deserialize
	decoded, err := DeserializeSuspectMessage(buf)
	require.NoError(t, err)

	assert.Equal(t, suspect.Type, decoded.Type)
	assert.Equal(t, suspect.Incarnation, decoded.Incarnation)
	assert.Equal(t, suspect.NodeID, decoded.NodeID)
	assert.Equal(t, suspect.From, decoded.From)
	assert.Equal(t, suspect.Timestamp, decoded.Timestamp)
}

func TestFailedMessageSerialization(t *testing.T) {
	nodeID := crypto.NodeID{16, 17, 18}
	from := crypto.NodeID{19, 20, 21}
	now := time.Now().Unix()

	failed := &FailedMessage{
		Type:        MsgTypeFailed,
		Incarnation: 55555,
		NodeID:      nodeID,
		From:        from,
		Timestamp:   now,
	}

	// Serialize
	buf := failed.Serialize()
	assert.Equal(t, 1+8+32+32+8, len(buf))

	// Deserialize
	decoded, err := DeserializeFailedMessage(buf)
	require.NoError(t, err)

	assert.Equal(t, failed.Type, decoded.Type)
	assert.Equal(t, failed.Incarnation, decoded.Incarnation)
	assert.Equal(t, failed.NodeID, decoded.NodeID)
	assert.Equal(t, failed.From, decoded.From)
	assert.Equal(t, failed.Timestamp, decoded.Timestamp)
}

func TestDeserializeSWIMMessage(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}

	tests := []struct {
		name     string
		message  interface{}
		expected byte
	}{
		{
			name: "ping",
			message: &PingMessage{
				Type:        MsgTypePing,
				SeqNo:       1,
				Incarnation: 2,
				NodeID:      nodeID,
			},
			expected: MsgTypePing,
		},
		{
			name: "ack",
			message: &AckMessage{
				Type:        MsgTypeAck,
				SeqNo:       1,
				Incarnation: 2,
				NodeID:      nodeID,
			},
			expected: MsgTypeAck,
		},
		{
			name: "alive",
			message: &AliveMessage{
				Type:        MsgTypeAlive,
				Incarnation: 2,
				NodeID:      nodeID,
				Timestamp:   time.Now().Unix(),
			},
			expected: MsgTypeAlive,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf []byte

			switch msg := tt.message.(type) {
			case *PingMessage:
				buf = msg.Serialize()
			case *AckMessage:
				buf = msg.Serialize()
			case *AliveMessage:
				buf = msg.Serialize()
			}

			decoded, err := DeserializeSWIMMessage(buf)
			require.NoError(t, err)
			assert.NotNil(t, decoded)
		})
	}
}

func TestInvalidMessageDeserialization(t *testing.T) {
	// Too short
	_, err := DeserializePingMessage([]byte{MsgTypePing})
	assert.Error(t, err)
	assert.Equal(t, ErrMessageTooShort, err)

	// Wrong type
	buf := make([]byte, 1+8+8+32)
	buf[0] = MsgTypeAck // Wrong type for ping
	_, err = DeserializePingMessage(buf)
	assert.Error(t, err)
	assert.Equal(t, ErrInvalidMessageType, err)

	// Unknown type
	buf[0] = 0xFF
	_, err = DeserializeSWIMMessage(buf)
	assert.Error(t, err)
	assert.Equal(t, ErrInvalidMessageType, err)
}

func TestSWIMMessageEnvelope(t *testing.T) {
	envelope := &SWIMMessageEnvelope{
		Messages: [][]byte{},
		TTL:      10,
		SentAt:   time.Now(),
	}

	// Add messages
	ping := &PingMessage{
		Type:        MsgTypePing,
		SeqNo:       1,
		Incarnation: 1,
		NodeID:      crypto.NodeID{1, 1, 1},
	}
	envelope.AddMessage(ping.Serialize())

	ack := &AckMessage{
		Type:        MsgTypeAck,
		SeqNo:       1,
		Incarnation: 1,
		NodeID:      crypto.NodeID{2, 2, 2},
	}
	envelope.AddMessage(ack.Serialize())

	assert.Equal(t, 2, len(envelope.Messages))
	assert.Greater(t, envelope.Size(), 0)
}

func TestSWIMMessageEnvelopeLimit(t *testing.T) {
	envelope := &SWIMMessageEnvelope{
		Messages: [][]byte{},
		TTL:      10,
		SentAt:   time.Now(),
	}

	// Try to add 15 messages (should only store 10)
	for i := 0; i < 15; i++ {
		ping := &PingMessage{
			Type:        MsgTypePing,
			SeqNo:       uint64(i),
			Incarnation: 1,
			NodeID:      crypto.NodeID{byte(i), byte(i), byte(i)},
		}
		envelope.AddMessage(ping.Serialize())
	}

	// Should be limited to 10
	assert.Equal(t, 10, len(envelope.Messages))
}

func TestMessageSizes(t *testing.T) {
	// Verify expected message sizes
	ping := &PingMessage{Type: MsgTypePing}
	assert.Equal(t, 49, len(ping.Serialize())) // 1+8+8+32

	ack := &AckMessage{Type: MsgTypeAck}
	assert.Equal(t, 49, len(ack.Serialize())) // 1+8+8+32

	pingReq := &PingReqMessage{Type: MsgTypePingReq}
	assert.Equal(t, 81, len(pingReq.Serialize())) // 1+8+8+32+32

	alive := &AliveMessage{Type: MsgTypeAlive}
	assert.Equal(t, 49, len(alive.Serialize())) // 1+8+32+8

	suspect := &SuspectMessage{Type: MsgTypeSuspect}
	assert.Equal(t, 81, len(suspect.Serialize())) // 1+8+32+32+8

	failed := &FailedMessage{Type: MsgTypeFailed}
	assert.Equal(t, 81, len(failed.Serialize())) // 1+8+32+32+8
}
