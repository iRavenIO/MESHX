package dataplane

import (
	"testing"
	"time"
)

func TestAckSerializeDeserialize(t *testing.T) {
	// Create test ACK
	flowID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	ack := NewAck(flowID, 1000, 500)
	ack.AddSACKRange(1010, 1015)
	ack.AddSACKRange(1020, 1025)
	ack.ECNMarks = 3

	// Serialize
	buf := SerializeAck(ack)

	// Deserialize
	ack2, err := DeserializeAck(buf)
	if err != nil {
		t.Fatalf("DeserializeAck failed: %v", err)
	}

	// Verify
	if ack2.Proto != ProtoMagic {
		t.Errorf("Proto mismatch: got 0x%x, want 0x%x", ack2.Proto, ProtoMagic)
	}

	if ack2.FlowID != flowID {
		t.Errorf("FlowID mismatch: got %v, want %v", ack2.FlowID, flowID)
	}

	if ack2.CumulativeAck != 1000 {
		t.Errorf("CumulativeAck mismatch: got %d, want 1000", ack2.CumulativeAck)
	}

	if ack2.RecvWindow != 500 {
		t.Errorf("RecvWindow mismatch: got %d, want 500", ack2.RecvWindow)
	}

	if ack2.ECNMarks != 3 {
		t.Errorf("ECNMarks mismatch: got %d, want 3", ack2.ECNMarks)
	}

	if len(ack2.SACKRanges) != 2 {
		t.Fatalf("SACKRanges length mismatch: got %d, want 2", len(ack2.SACKRanges))
	}

	if ack2.SACKRanges[0].Start != 1010 || ack2.SACKRanges[0].End != 1015 {
		t.Errorf("SACK range 0 mismatch: got [%d,%d), want [1010,1015)", ack2.SACKRanges[0].Start, ack2.SACKRanges[0].End)
	}

	if ack2.SACKRanges[1].Start != 1020 || ack2.SACKRanges[1].End != 1025 {
		t.Errorf("SACK range 1 mismatch: got [%d,%d), want [1020,1025)", ack2.SACKRanges[1].Start, ack2.SACKRanges[1].End)
	}
}

func TestAckDeserializeInvalidBuffer(t *testing.T) {
	// Too short buffer
	buf := make([]byte, 10)
	_, err := DeserializeAck(buf)
	if err == nil {
		t.Error("Expected error for too short buffer, got nil")
	}
}

func TestAckDeserializeInvalidMagic(t *testing.T) {
	// Create buffer with invalid magic
	buf := make([]byte, 34)
	// Set invalid magic
	buf[0] = 0xFF
	buf[1] = 0xFF
	buf[2] = 0xFF
	buf[3] = 0xFF

	_, err := DeserializeAck(buf)
	if err == nil {
		t.Error("Expected error for invalid magic, got nil")
	}
}

func TestProbeSerializeDeserialize(t *testing.T) {
	flowID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	sendTime := time.Now().UnixNano()

	probe := NewProbe(flowID, 5, 12345, sendTime)

	// Serialize
	buf := SerializeProbe(probe)

	// Deserialize
	probe2, err := DeserializeProbe(buf)
	if err != nil {
		t.Fatalf("DeserializeProbe failed: %v", err)
	}

	// Verify
	if probe2.Proto != ProtoMagic {
		t.Errorf("Proto mismatch: got 0x%x, want 0x%x", probe2.Proto, ProtoMagic)
	}

	if probe2.FlowID != flowID {
		t.Errorf("FlowID mismatch: got %v, want %v", probe2.FlowID, flowID)
	}

	if probe2.PathID != 5 {
		t.Errorf("PathID mismatch: got %d, want 5", probe2.PathID)
	}

	if probe2.ProbeSeq != 12345 {
		t.Errorf("ProbeSeq mismatch: got %d, want 12345", probe2.ProbeSeq)
	}

	if probe2.SendTime != sendTime {
		t.Errorf("SendTime mismatch: got %d, want %d", probe2.SendTime, sendTime)
	}
}

func TestProbeAckSerializeDeserialize(t *testing.T) {
	flowID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	recvTime := time.Now().UnixNano()

	probeAck := NewProbeAck(flowID, 7, 54321, recvTime)

	// Serialize
	buf := SerializeProbeAck(probeAck)

	// Deserialize
	probeAck2, err := DeserializeProbeAck(buf)
	if err != nil {
		t.Fatalf("DeserializeProbeAck failed: %v", err)
	}

	// Verify
	if probeAck2.Proto != ProtoMagic {
		t.Errorf("Proto mismatch: got 0x%x, want 0x%x", probeAck2.Proto, ProtoMagic)
	}

	if probeAck2.FlowID != flowID {
		t.Errorf("FlowID mismatch: got %v, want %v", probeAck2.FlowID, flowID)
	}

	if probeAck2.PathID != 7 {
		t.Errorf("PathID mismatch: got %d, want 7", probeAck2.PathID)
	}

	if probeAck2.ProbeSeq != 54321 {
		t.Errorf("ProbeSeq mismatch: got %d, want 54321", probeAck2.ProbeSeq)
	}

	if probeAck2.RecvTime != recvTime {
		t.Errorf("RecvTime mismatch: got %d, want %d", probeAck2.RecvTime, recvTime)
	}
}

func TestCongestionEventSerializeDeserialize(t *testing.T) {
	flowID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	timestamp := time.Now().UnixNano()

	evt := NewCongestionEvent(flowID, 3, EventTypeECNMark, 999, timestamp)

	// Serialize
	buf := SerializeCongestionEvent(evt)

	// Deserialize
	evt2, err := DeserializeCongestionEvent(buf)
	if err != nil {
		t.Fatalf("DeserializeCongestionEvent failed: %v", err)
	}

	// Verify
	if evt2.Proto != ProtoMagic {
		t.Errorf("Proto mismatch: got 0x%x, want 0x%x", evt2.Proto, ProtoMagic)
	}

	if evt2.FlowID != flowID {
		t.Errorf("FlowID mismatch: got %v, want %v", evt2.FlowID, flowID)
	}

	if evt2.PathID != 3 {
		t.Errorf("PathID mismatch: got %d, want 3", evt2.PathID)
	}

	if evt2.EventType != EventTypeECNMark {
		t.Errorf("EventType mismatch: got %d, want %d", evt2.EventType, EventTypeECNMark)
	}

	if evt2.Seq != 999 {
		t.Errorf("Seq mismatch: got %d, want 999", evt2.Seq)
	}

	if evt2.Timestamp != timestamp {
		t.Errorf("Timestamp mismatch: got %d, want %d", evt2.Timestamp, timestamp)
	}
}

func TestEventTypes(t *testing.T) {
	tests := []struct {
		eventType EventType
		name      string
	}{
		{EventTypeECNMark, "ECN Mark"},
		{EventTypeTimeout, "Timeout"},
		{EventTypeFastRetrans, "Fast Retransmit"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flowID := [16]byte{}
			evt := NewCongestionEvent(flowID, 0, tt.eventType, 0, 0)

			if evt.EventType != tt.eventType {
				t.Errorf("EventType mismatch: got %d, want %d", evt.EventType, tt.eventType)
			}
		})
	}
}

func BenchmarkAckSerialize(b *testing.B) {
	flowID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	ack := NewAck(flowID, 1000, 500)
	ack.AddSACKRange(1010, 1015)
	ack.AddSACKRange(1020, 1025)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = SerializeAck(ack)
	}
}

func BenchmarkAckDeserialize(b *testing.B) {
	flowID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	ack := NewAck(flowID, 1000, 500)
	ack.AddSACKRange(1010, 1015)
	buf := SerializeAck(ack)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = DeserializeAck(buf)
	}
}
