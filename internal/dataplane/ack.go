package dataplane

import (
	"encoding/binary"
	"fmt"
	"time"
)

const (
	// Protocol magic number
	ProtoMagic = 0x4d455348 // 'MESH'

	// Message types
	MsgTypeAck           = 0x01
	MsgTypeCongestionEvt = 0x02
	MsgTypeProbe         = 0x03
	MsgTypeProbeAck      = 0x04
)

// Ack and SACKRange types are defined in reassembly.go to avoid duplication

// CongestionEvent represents a congestion signal
type CongestionEvent struct {
	Proto     uint32           // 0x4d455348
	FlowID    [16]byte         // Flow identifier
	PathID    uint8            // Path that experienced congestion
	EventType EventType        // Type of congestion event
	Seq       uint64           // Triggering chunk sequence
	Timestamp int64            // Unix nanoseconds
}

// EventType represents the type of congestion event
type EventType int

const (
	EventTypeECNMark      EventType = 0 // ECN mark received
	EventTypeTimeout      EventType = 1 // Retransmission timeout
	EventTypeFastRetrans  EventType = 2 // Fast retransmit triggered
)

// Probe represents a path probe message
type Probe struct {
	Proto     uint32   // 0x4d455348
	FlowID    [16]byte // Flow identifier
	PathID    uint8    // Path being probed
	ProbeSeq  uint64   // Probe sequence number
	SendTime  int64    // Unix nanoseconds when sent
}

// ProbeAck represents a probe acknowledgment
type ProbeAck struct {
	Proto     uint32   // 0x4d455348
	FlowID    [16]byte // Flow identifier
	PathID    uint8    // Path being probed
	ProbeSeq  uint64   // Probe sequence number
	RecvTime  int64    // Unix nanoseconds when received
}

// SerializeAck serializes an Ack message to bytes
func SerializeAck(ack *Ack) []byte {
	// Calculate total size (excluding timestamp for wire protocol)
	size := 4 + 16 + 8 + 2 + len(ack.SACKRanges)*16 + 8 + 4

	buf := make([]byte, size)
	offset := 0

	// Proto
	binary.BigEndian.PutUint32(buf[offset:], ack.Proto)
	offset += 4

	// FlowID
	copy(buf[offset:], ack.FlowID[:])
	offset += 16

	// CumulativeAck
	binary.BigEndian.PutUint64(buf[offset:], ack.CumulativeAck)
	offset += 8

	// SACK ranges count
	binary.BigEndian.PutUint16(buf[offset:], uint16(len(ack.SACKRanges)))
	offset += 2

	// SACK ranges
	for _, sackRange := range ack.SACKRanges {
		binary.BigEndian.PutUint64(buf[offset:], sackRange.Start)
		offset += 8
		binary.BigEndian.PutUint64(buf[offset:], sackRange.End)
		offset += 8
	}

	// RecvWindow
	binary.BigEndian.PutUint64(buf[offset:], ack.RecvWindow)
	offset += 8

	// ECNMarks
	binary.BigEndian.PutUint32(buf[offset:], ack.ECNMarks)

	// Note: Timestamp is not serialized for wire protocol (internal use only)

	return buf
}

// DeserializeAck deserializes an Ack message from bytes
func DeserializeAck(buf []byte) (*Ack, error) {
	if len(buf) < 34 {
		return nil, fmt.Errorf("buffer too small: got %d, need at least 34", len(buf))
	}

	ack := &Ack{}
	offset := 0

	// Proto
	ack.Proto = binary.BigEndian.Uint32(buf[offset:])
	offset += 4

	if ack.Proto != ProtoMagic {
		return nil, fmt.Errorf("invalid protocol magic: got 0x%x, expected 0x%x", ack.Proto, ProtoMagic)
	}

	// FlowID
	copy(ack.FlowID[:], buf[offset:offset+16])
	offset += 16

	// CumulativeAck
	ack.CumulativeAck = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	// SACK ranges count
	sackCount := binary.BigEndian.Uint16(buf[offset:])
	offset += 2

	// Validate buffer size for SACK ranges
	expectedSize := offset + int(sackCount)*16 + 8 + 4
	if len(buf) < expectedSize {
		return nil, fmt.Errorf("buffer too small for SACK ranges: got %d, need %d", len(buf), expectedSize)
	}

	// SACK ranges
	ack.SACKRanges = make([]SACKRange, sackCount)
	for i := 0; i < int(sackCount); i++ {
		ack.SACKRanges[i].Start = binary.BigEndian.Uint64(buf[offset:])
		offset += 8
		ack.SACKRanges[i].End = binary.BigEndian.Uint64(buf[offset:])
		offset += 8
	}

	// RecvWindow
	ack.RecvWindow = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	// ECNMarks
	ack.ECNMarks = binary.BigEndian.Uint32(buf[offset:])

	// Set timestamp to now (not transmitted over wire)
	ack.Timestamp = time.Now()

	return ack, nil
}

// SerializeCongestionEvent serializes a CongestionEvent message to bytes
func SerializeCongestionEvent(evt *CongestionEvent) []byte {
	buf := make([]byte, 4+16+1+1+8+8)
	offset := 0

	// Proto
	binary.BigEndian.PutUint32(buf[offset:], evt.Proto)
	offset += 4

	// FlowID
	copy(buf[offset:], evt.FlowID[:])
	offset += 16

	// PathID
	buf[offset] = evt.PathID
	offset++

	// EventType
	buf[offset] = byte(evt.EventType)
	offset++

	// Seq
	binary.BigEndian.PutUint64(buf[offset:], evt.Seq)
	offset += 8

	// Timestamp
	binary.BigEndian.PutUint64(buf[offset:], uint64(evt.Timestamp))

	return buf
}

// DeserializeCongestionEvent deserializes a CongestionEvent from bytes
func DeserializeCongestionEvent(buf []byte) (*CongestionEvent, error) {
	if len(buf) < 38 {
		return nil, fmt.Errorf("buffer too small: got %d, need 38", len(buf))
	}

	evt := &CongestionEvent{}
	offset := 0

	// Proto
	evt.Proto = binary.BigEndian.Uint32(buf[offset:])
	offset += 4

	if evt.Proto != ProtoMagic {
		return nil, fmt.Errorf("invalid protocol magic: got 0x%x, expected 0x%x", evt.Proto, ProtoMagic)
	}

	// FlowID
	copy(evt.FlowID[:], buf[offset:offset+16])
	offset += 16

	// PathID
	evt.PathID = buf[offset]
	offset++

	// EventType
	evt.EventType = EventType(buf[offset])
	offset++

	// Seq
	evt.Seq = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	// Timestamp
	evt.Timestamp = int64(binary.BigEndian.Uint64(buf[offset:]))

	return evt, nil
}

// SerializeProbe serializes a Probe message to bytes
func SerializeProbe(probe *Probe) []byte {
	buf := make([]byte, 4+16+1+8+8)
	offset := 0

	// Proto
	binary.BigEndian.PutUint32(buf[offset:], probe.Proto)
	offset += 4

	// FlowID
	copy(buf[offset:], probe.FlowID[:])
	offset += 16

	// PathID
	buf[offset] = probe.PathID
	offset++

	// ProbeSeq
	binary.BigEndian.PutUint64(buf[offset:], probe.ProbeSeq)
	offset += 8

	// SendTime
	binary.BigEndian.PutUint64(buf[offset:], uint64(probe.SendTime))

	return buf
}

// DeserializeProbe deserializes a Probe from bytes
func DeserializeProbe(buf []byte) (*Probe, error) {
	if len(buf) < 37 {
		return nil, fmt.Errorf("buffer too small: got %d, need 37", len(buf))
	}

	probe := &Probe{}
	offset := 0

	// Proto
	probe.Proto = binary.BigEndian.Uint32(buf[offset:])
	offset += 4

	if probe.Proto != ProtoMagic {
		return nil, fmt.Errorf("invalid protocol magic: got 0x%x, expected 0x%x", probe.Proto, ProtoMagic)
	}

	// FlowID
	copy(probe.FlowID[:], buf[offset:offset+16])
	offset += 16

	// PathID
	probe.PathID = buf[offset]
	offset++

	// ProbeSeq
	probe.ProbeSeq = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	// SendTime
	probe.SendTime = int64(binary.BigEndian.Uint64(buf[offset:]))

	return probe, nil
}

// SerializeProbeAck serializes a ProbeAck message to bytes
func SerializeProbeAck(probeAck *ProbeAck) []byte {
	buf := make([]byte, 4+16+1+8+8)
	offset := 0

	// Proto
	binary.BigEndian.PutUint32(buf[offset:], probeAck.Proto)
	offset += 4

	// FlowID
	copy(buf[offset:], probeAck.FlowID[:])
	offset += 16

	// PathID
	buf[offset] = probeAck.PathID
	offset++

	// ProbeSeq
	binary.BigEndian.PutUint64(buf[offset:], probeAck.ProbeSeq)
	offset += 8

	// RecvTime
	binary.BigEndian.PutUint64(buf[offset:], uint64(probeAck.RecvTime))

	return buf
}

// DeserializeProbeAck deserializes a ProbeAck from bytes
func DeserializeProbeAck(buf []byte) (*ProbeAck, error) {
	if len(buf) < 37 {
		return nil, fmt.Errorf("buffer too small: got %d, need 37", len(buf))
	}

	probeAck := &ProbeAck{}
	offset := 0

	// Proto
	probeAck.Proto = binary.BigEndian.Uint32(buf[offset:])
	offset += 4

	if probeAck.Proto != ProtoMagic {
		return nil, fmt.Errorf("invalid protocol magic: got 0x%x, expected 0x%x", probeAck.Proto, ProtoMagic)
	}

	// FlowID
	copy(probeAck.FlowID[:], buf[offset:offset+16])
	offset += 16

	// PathID
	probeAck.PathID = buf[offset]
	offset++

	// ProbeSeq
	probeAck.ProbeSeq = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	// RecvTime
	probeAck.RecvTime = int64(binary.BigEndian.Uint64(buf[offset:]))

	return probeAck, nil
}

// Helper functions for building ACKs

// NewAck creates a new Ack message
func NewAck(flowID [16]byte, cumulativeAck uint64, recvWindow uint64) *Ack {
	return &Ack{
		Proto:          ProtoMagic,
		FlowID:         flowID,
		CumulativeAck:  cumulativeAck,
		SACKRanges:     make([]SackRange, 0),
		RecvWindow:     recvWindow,
		ECNMarks:       0,
		Timestamp:      time.Now(),
	}
}

// AddSACKRange adds a selective acknowledgment range
func (ack *Ack) AddSACKRange(start, end uint64) {
	ack.SACKRanges = append(ack.SACKRanges, SackRange{
		Start: start,
		End:   end,
	})
}

// NewProbe creates a new Probe message
func NewProbe(flowID [16]byte, pathID uint8, probeSeq uint64, sendTime int64) *Probe {
	return &Probe{
		Proto:    ProtoMagic,
		FlowID:   flowID,
		PathID:   pathID,
		ProbeSeq: probeSeq,
		SendTime: sendTime,
	}
}

// NewProbeAck creates a new ProbeAck message
func NewProbeAck(flowID [16]byte, pathID uint8, probeSeq uint64, recvTime int64) *ProbeAck {
	return &ProbeAck{
		Proto:    ProtoMagic,
		FlowID:   flowID,
		PathID:   pathID,
		ProbeSeq: probeSeq,
		RecvTime: recvTime,
	}
}

// NewCongestionEvent creates a new CongestionEvent message
func NewCongestionEvent(flowID [16]byte, pathID uint8, eventType EventType, seq uint64, timestamp int64) *CongestionEvent {
	return &CongestionEvent{
		Proto:     ProtoMagic,
		FlowID:    flowID,
		PathID:    pathID,
		EventType: eventType,
		Seq:       seq,
		Timestamp: timestamp,
	}
}
