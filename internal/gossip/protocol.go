package gossip

import (
	"encoding/json"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
)

// MessageType defines the type of gossip message
type MessageType string

const (
	MsgTypeCPDigest      MessageType = "cp_digest"
	MsgTypeCPGetRange    MessageType = "cp_get_range"
	MsgTypeCPRangeResp   MessageType = "cp_range_resp"
	MsgTypeCPUpdate      MessageType = "cp_update"
	MsgTypeCPSUH         MessageType = "cp_suh"
	MsgTypePing          MessageType = "ping"
	MsgTypePingReq       MessageType = "ping_req"
	MsgTypeAck           MessageType = "ack"
	MsgTypeClaim         MessageType = "claim"
)

// GossipMessage is the envelope for all gossip messages
type GossipMessage struct {
	Type      MessageType `json:"type"`
	Sender    crypto.NodeID `json:"sender"`
	Timestamp time.Time   `json:"timestamp"`
	Payload   []byte      `json:"payload"`
}

// NewGossipMessage creates a new gossip message
func NewGossipMessage(msgType MessageType, sender crypto.NodeID, payload interface{}) (*GossipMessage, error) {
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	return &GossipMessage{
		Type:      msgType,
		Sender:    sender,
		Timestamp: time.Now(),
		Payload:   payloadBytes,
	}, nil
}

// CPDigest represents a control plane digest for anti-entropy
type CPDigest struct {
	MaxEpoch         uint64   `json:"max_epoch"`
	MaxPolicyEpoch   uint64   `json:"max_policy_epoch"`
	LatestSUHHash    []byte   `json:"latest_suh_hash"`
	MerkleFrontier   map[uint64][]byte `json:"merkle_frontier"`
}

// CPGetRange requests updates in a specific epoch range
type CPGetRange struct {
	EpochFrom uint64 `json:"epoch_from"`
	EpochTo   uint64 `json:"epoch_to"`
}

// CPRangeResp responds with updates and Merkle proofs
type CPRangeResp struct {
	Updates       []*controlplane.AdminUpdate      `json:"updates"`
	MerkleProofs  []*controlplane.MerkleProof      `json:"merkle_proofs"`
}

// CPUpdate contains a single admin update for gossip
type CPUpdate struct {
	Update *controlplane.AdminUpdate `json:"update"`
}

// CPSUH contains a Signed Update History batch
type CPSUH struct {
	Batch *controlplane.AdminBatch `json:"batch"`
}

// Ping is a SWIM ping message
type Ping struct {
	SeqNo        uint64        `json:"seq_no"`
	Incarnation  uint64        `json:"incarnation"`
}

// PingReq is a SWIM indirect ping request
type PingReq struct {
	SeqNo        uint64        `json:"seq_no"`
	Target       crypto.NodeID `json:"target"`
	Incarnation  uint64        `json:"incarnation"`
}

// Ack is a SWIM acknowledgment
type Ack struct {
	SeqNo        uint64        `json:"seq_no"`
	Incarnation  uint64        `json:"incarnation"`
	Piggyback    []byte        `json:"piggyback,omitempty"`
}

// Claim represents a signed claim made by a node
type Claim struct {
	Proto       uint32        `json:"proto"`
	Type        ClaimType     `json:"type"`
	Issuer      crypto.NodeID `json:"issuer"`
	Timestamp   time.Time     `json:"timestamp"`
	TTL         time.Duration `json:"ttl"`
	Body        []byte        `json:"body"`
	Signature   []byte        `json:"signature"`
}

// ClaimType defines the type of claim
type ClaimType string

const (
	ClaimTypeEndpoint     ClaimType = "endpoint"
	ClaimTypeCapacity     ClaimType = "capacity"
	ClaimTypeNeighborHint ClaimType = "neighbor_hint"
	ClaimTypeMetric       ClaimType = "metric"
)

// EndpointClaim contains endpoint information
type EndpointClaim struct {
	Address   string `json:"address"`
	Port      uint16 `json:"port"`
	Protocol  string `json:"protocol"`
}

// CapacityClaim contains node capacity information
type CapacityClaim struct {
	MaxFlows      int     `json:"max_flows"`
	CurrentFlows  int     `json:"current_flows"`
	Bandwidth     float64 `json:"bandwidth_mbps"`
	CPU           float64 `json:"cpu_percent"`
	Memory        float64 `json:"memory_percent"`
}

// NeighborHintClaim contains neighbor suggestions
type NeighborHintClaim struct {
	Neighbors []crypto.NodeID `json:"neighbors"`
	RegionTag string          `json:"region_tag,omitempty"`
}

// MetricClaim contains node metrics
type MetricClaim struct {
	Metrics map[string]float64 `json:"metrics"`
}

// EncodePayload encodes a payload to JSON
func EncodePayload(payload interface{}) ([]byte, error) {
	return json.Marshal(payload)
}

// DecodeCPDigest decodes a CPDigest from bytes
func DecodeCPDigest(data []byte) (*CPDigest, error) {
	var digest CPDigest
	if err := json.Unmarshal(data, &digest); err != nil {
		return nil, err
	}
	return &digest, nil
}

// DecodeCPGetRange decodes a CPGetRange from bytes
func DecodeCPGetRange(data []byte) (*CPGetRange, error) {
	var req CPGetRange
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	return &req, nil
}

// DecodeCPRangeResp decodes a CPRangeResp from bytes
func DecodeCPRangeResp(data []byte) (*CPRangeResp, error) {
	var resp CPRangeResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// DecodeCPUpdate decodes a CPUpdate from bytes
func DecodeCPUpdate(data []byte) (*CPUpdate, error) {
	var update CPUpdate
	if err := json.Unmarshal(data, &update); err != nil {
		return nil, err
	}
	return &update, nil
}

// DecodeCPSUH decodes a CPSUH from bytes
func DecodeCPSUH(data []byte) (*CPSUH, error) {
	var suh CPSUH
	if err := json.Unmarshal(data, &suh); err != nil {
		return nil, err
	}
	return &suh, nil
}

// DecodePing decodes a Ping from bytes
func DecodePing(data []byte) (*Ping, error) {
	var ping Ping
	if err := json.Unmarshal(data, &ping); err != nil {
		return nil, err
	}
	return &ping, nil
}

// DecodePingReq decodes a PingReq from bytes
func DecodePingReq(data []byte) (*PingReq, error) {
	var pingReq PingReq
	if err := json.Unmarshal(data, &pingReq); err != nil {
		return nil, err
	}
	return &pingReq, nil
}

// DecodeAck decodes an Ack from bytes
func DecodeAck(data []byte) (*Ack, error) {
	var ack Ack
	if err := json.Unmarshal(data, &ack); err != nil {
		return nil, err
	}
	return &ack, nil
}

// DecodeClaim decodes a Claim from bytes
func DecodeClaim(data []byte) (*Claim, error) {
	var claim Claim
	if err := json.Unmarshal(data, &claim); err != nil {
		return nil, err
	}
	return &claim, nil
}
