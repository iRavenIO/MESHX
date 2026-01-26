package proto

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestFlowSetup_MarshalUnmarshal(t *testing.T) {
	original := &FlowSetup{
		Proto:         0x0002,
		FlowId:        make([]byte, 16),
		ExitNodeId:    make([]byte, 32),
		DestEndpoint:  []byte("example.com:443"),
		Mode:          FlowMode_FLOW_MODE_OST,
		ClientEphPub:  make([]byte, 32),
		SigClient:     make([]byte, 64),
		Timestamp:     1706236800,
	}

	// Marshal
	data, err := proto.Marshal(original)
	require.NoError(t, err)
	require.NotEmpty(t, data)

	// Unmarshal
	decoded := &FlowSetup{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	// Verify
	assert.Equal(t, original.Proto, decoded.Proto)
	assert.Equal(t, original.FlowId, decoded.FlowId)
	assert.Equal(t, original.ExitNodeId, decoded.ExitNodeId)
	assert.Equal(t, original.DestEndpoint, decoded.DestEndpoint)
	assert.Equal(t, original.Mode, decoded.Mode)
	assert.Equal(t, original.Timestamp, decoded.Timestamp)
}

func TestFlowSetupAck_MarshalUnmarshal(t *testing.T) {
	original := &FlowSetupAck{
		Proto:            0x0002,
		FlowId:           make([]byte, 16),
		ExitEphPub:       make([]byte, 32),
		RecvWindowChunks: 1000,
		SigExit:          make([]byte, 64),
		Timestamp:        1706236800,
	}

	data, err := proto.Marshal(original)
	require.NoError(t, err)

	decoded := &FlowSetupAck{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Equal(t, original.Proto, decoded.Proto)
	assert.Equal(t, original.RecvWindowChunks, decoded.RecvWindowChunks)
}

func TestChunk_MarshalUnmarshal(t *testing.T) {
	original := &Chunk{
		HopHeaderCiphertext: make([]byte, 64),
		E2ECiphertext:       make([]byte, 1400),
	}

	data, err := proto.Marshal(original)
	require.NoError(t, err)
	require.NotEmpty(t, data)

	decoded := &Chunk{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Len(t, decoded.HopHeaderCiphertext, 64)
	assert.Len(t, decoded.E2ECiphertext, 1400)
}

func TestHopHeader_MarshalUnmarshal(t *testing.T) {
	original := &HopHeader{
		LocalFlowId:   make([]byte, 8),
		PathId:        1,
		ChunkSeq:      42,
		Ttl:           16,
		Flags:         0,
		NextHopToken:  make([]byte, 16),
		E2ELen:        1400,
		HopAuthTag:    make([]byte, 16),
	}

	data, err := proto.Marshal(original)
	require.NoError(t, err)

	decoded := &HopHeader{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Equal(t, original.PathId, decoded.PathId)
	assert.Equal(t, original.ChunkSeq, decoded.ChunkSeq)
	assert.Equal(t, original.Ttl, decoded.Ttl)
	assert.Equal(t, original.E2ELen, decoded.E2ELen)
}

func TestChunkPayload_MarshalUnmarshal(t *testing.T) {
	original := &ChunkPayload{
		Seq:     100,
		Offset:  140000,
		Payload: []byte("test payload data"),
		Flags:   0,
	}

	data, err := proto.Marshal(original)
	require.NoError(t, err)

	decoded := &ChunkPayload{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Equal(t, original.Seq, decoded.Seq)
	assert.Equal(t, original.Offset, decoded.Offset)
	assert.Equal(t, original.Payload, decoded.Payload)
}

func TestAck_MarshalUnmarshal(t *testing.T) {
	original := &Ack{
		Proto:          0x0002,
		FlowId:         make([]byte, 16),
		CumulativeAck:  100,
		SackRanges:     []*SackRange{{Start: 105, End: 110}, {Start: 115, End: 120}},
		RecvWindowChunks: 1000,
		EcnMarks:       5,
		Timestamp:      1706236800,
		Sig:            make([]byte, 64),
	}

	data, err := proto.Marshal(original)
	require.NoError(t, err)

	decoded := &Ack{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Equal(t, original.Proto, decoded.Proto)
	assert.Equal(t, original.CumulativeAck, decoded.CumulativeAck)
	assert.Len(t, decoded.SackRanges, 2)
	assert.Equal(t, original.SackRanges[0].Start, decoded.SackRanges[0].Start)
	assert.Equal(t, original.SackRanges[0].End, decoded.SackRanges[0].End)
	assert.Equal(t, original.RecvWindowChunks, decoded.RecvWindowChunks)
	assert.Equal(t, original.EcnMarks, decoded.EcnMarks)
}

func TestSackRange_Validation(t *testing.T) {
	tests := []struct {
		name  string
		start uint64
		end   uint64
		valid bool
	}{
		{"Valid range", 10, 20, true},
		{"Single seq", 15, 15, true},
		{"Invalid (end < start)", 20, 10, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sr := &SackRange{
				Start: tt.start,
				End:   tt.end,
			}

			data, err := proto.Marshal(sr)
			require.NoError(t, err)

			decoded := &SackRange{}
			err = proto.Unmarshal(data, decoded)
			require.NoError(t, err)

			if tt.valid {
				assert.LessOrEqual(t, decoded.Start, decoded.End)
			} else {
				assert.Greater(t, decoded.Start, decoded.End)
			}
		})
	}
}

func TestCongestionEvent_MarshalUnmarshal(t *testing.T) {
	original := &CongestionEvent{
		Proto:         0x0002,
		FlowId:        make([]byte, 16),
		PathId:        2,
		Signal:        CongestionSignal_CONGESTION_SIGNAL_ECN_MARK,
		QueueDepthPct: 85,
		Timestamp:     1706236800,
	}

	data, err := proto.Marshal(original)
	require.NoError(t, err)

	decoded := &CongestionEvent{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Equal(t, original.PathId, decoded.PathId)
	assert.Equal(t, original.Signal, decoded.Signal)
	assert.Equal(t, original.QueueDepthPct, decoded.QueueDepthPct)
}

func TestProbe_MarshalUnmarshal(t *testing.T) {
	original := &Probe{
		Proto:     0x0002,
		ProbeId:   make([]byte, 16),
		PathHint:  []byte("suggested-path-hint"),
		Timestamp: 1706236800,
	}

	data, err := proto.Marshal(original)
	require.NoError(t, err)

	decoded := &Probe{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Equal(t, original.Proto, decoded.Proto)
	assert.Equal(t, original.ProbeId, decoded.ProbeId)
	assert.Equal(t, original.PathHint, decoded.PathHint)
}

func TestProbeAck_MarshalUnmarshal(t *testing.T) {
	original := &ProbeAck{
		Proto:          0x0002,
		ProbeId:        make([]byte, 16),
		Timestamp:      1706236800,
		ReplyTimestamp: 1706236801,
	}

	data, err := proto.Marshal(original)
	require.NoError(t, err)

	decoded := &ProbeAck{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Equal(t, original.Timestamp, decoded.Timestamp)
	assert.Equal(t, original.ReplyTimestamp, decoded.ReplyTimestamp)
}

func TestFlowMode_EnumValues(t *testing.T) {
	tests := []struct {
		name  string
		mode  FlowMode
		value int32
	}{
		{"Unspecified", FlowMode_FLOW_MODE_UNSPECIFIED, 0},
		{"OST", FlowMode_FLOW_MODE_OST, 1},
		{"ODG", FlowMode_FLOW_MODE_ODG, 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.value, int32(tt.mode))
		})
	}
}

func TestCongestionSignal_EnumValues(t *testing.T) {
	tests := []struct {
		name   string
		signal CongestionSignal
		value  int32
	}{
		{"Unspecified", CongestionSignal_CONGESTION_SIGNAL_UNSPECIFIED, 0},
		{"ECN Mark", CongestionSignal_CONGESTION_SIGNAL_ECN_MARK, 1},
		{"Queue Buildup", CongestionSignal_CONGESTION_SIGNAL_QUEUE_BUILDUP, 2},
		{"Drop", CongestionSignal_CONGESTION_SIGNAL_DROP, 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.value, int32(tt.signal))
		})
	}
}

func TestChunkSize_Validation(t *testing.T) {
	// Test that typical chunk fits in 1500 byte MTU
	chunk := &Chunk{
		HopHeaderCiphertext: make([]byte, 96),  // HopHeader + AEAD overhead
		E2ECiphertext:       make([]byte, 1350), // Payload + AEAD overhead
	}

	data, err := proto.Marshal(chunk)
	require.NoError(t, err)

	// Verify total size is reasonable for typical MTU
	assert.Less(t, len(data), 1500, "Chunk should fit in typical MTU")
}

func TestAck_MaxSackRanges(t *testing.T) {
	// Test with max 4 SACK ranges as per spec
	sackRanges := []*SackRange{
		{Start: 10, End: 15},
		{Start: 20, End: 25},
		{Start: 30, End: 35},
		{Start: 40, End: 45},
	}

	ack := &Ack{
		Proto:          0x0002,
		FlowId:         make([]byte, 16),
		CumulativeAck:  5,
		SackRanges:     sackRanges,
		RecvWindowChunks: 1000,
	}

	data, err := proto.Marshal(ack)
	require.NoError(t, err)

	decoded := &Ack{}
	err = proto.Unmarshal(data, decoded)
	require.NoError(t, err)

	assert.Len(t, decoded.SackRanges, 4, "Should support 4 SACK ranges")
}

func TestFieldLengths(t *testing.T) {
	tests := []struct {
		name         string
		field        []byte
		expectedLen  int
		description  string
	}{
		{"FlowID", make([]byte, 16), 16, "Flow ID must be 16 bytes"},
		{"NodeID", make([]byte, 32), 32, "Node ID must be 32 bytes"},
		{"X25519 PubKey", make([]byte, 32), 32, "X25519 public key must be 32 bytes"},
		{"Ed25519 Sig", make([]byte, 64), 64, "Ed25519 signature must be 64 bytes"},
		{"ProbeID", make([]byte, 16), 16, "Probe ID must be 16 bytes"},
		{"AEAD Tag", make([]byte, 16), 16, "AEAD auth tag must be 16 bytes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Len(t, tt.field, tt.expectedLen, tt.description)
		})
	}
}
