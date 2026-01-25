package dataplane

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"golang.org/x/crypto/curve25519"
)

var (
	ErrFlowNotFound    = errors.New("flow not found")
	ErrFlowExists      = errors.New("flow already exists")
	ErrInvalidFlowMode = errors.New("invalid flow mode")
)

// FlowID is a unique identifier for a flow
type FlowID [16]byte

// FlowMode defines the mode of operation for a flow
type FlowMode string

const (
	FlowModeStream   FlowMode = "stream"
	FlowModeDatagram FlowMode = "datagram"
)

// FlowRole defines the role in a flow
type FlowRole int

const (
	FlowRoleClient FlowRole = iota
	FlowRoleExit
)

// FlowState represents the state of a flow
type FlowState int

const (
	FlowStateSetup FlowState = iota
	FlowStateActive
	FlowStateClosing
	FlowStateClosed
)

// Flow represents an end-to-end flow between client and exit
type Flow struct {
	mu sync.RWMutex

	FlowID    FlowID
	Role      FlowRole
	State     FlowState
	ExitNode  crypto.NodeID
	Dest      string // destination address (for exit)
	Mode      FlowMode
	CreatedAt time.Time

	// E2E encryption keys
	E2EMasterKey []byte // 32 bytes
	CK_up        []byte // Chain key for client→exit
	CK_down      []byte // Chain key for exit→client

	// Chunk sequencing
	NextSeqUp   uint64 // Next sequence number to send (client→exit)
	NextSeqDown uint64 // Next sequence number to send (exit→client)

	// Flow control
	RecvWindowChunks int
	SendWindowChunks int

	// Statistics
	BytesSent     uint64
	BytesReceived uint64
	ChunksSent    uint64
	ChunksReceived uint64
}

// NewFlow creates a new flow
func NewFlow(flowID FlowID, role FlowRole, exitNode crypto.NodeID, dest string, mode FlowMode) *Flow {
	return &Flow{
		FlowID:           flowID,
		Role:             role,
		State:            FlowStateSetup,
		ExitNode:         exitNode,
		Dest:             dest,
		Mode:             mode,
		CreatedAt:        time.Now(),
		NextSeqUp:        0,
		NextSeqDown:      0,
		RecvWindowChunks: 256,
		SendWindowChunks: 256,
	}
}

// SetE2EKeys sets the E2E master key and initializes chain keys
func (f *Flow) SetE2EKeys(masterKey []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if len(masterKey) != 32 {
		return errors.New("master key must be 32 bytes")
	}

	f.E2EMasterKey = make([]byte, 32)
	copy(f.E2EMasterKey, masterKey)

	// Initialize chain keys from master key
	f.CK_up = make([]byte, 32)
	f.CK_down = make([]byte, 32)

	// Derive initial chain keys using simple KDF
	// CK_up = HKDF(master, "up")
	// CK_down = HKDF(master, "down")
	copy(f.CK_up, masterKey)
	copy(f.CK_down, masterKey)
	f.CK_up[0] ^= 0x01 // Simple differentiation
	f.CK_down[0] ^= 0x02

	return nil
}

// GetNextSeq returns and increments the next sequence number
func (f *Flow) GetNextSeq(direction bool) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()

	if direction { // up (client→exit)
		seq := f.NextSeqUp
		f.NextSeqUp++
		return seq
	} else { // down (exit→client)
		seq := f.NextSeqDown
		f.NextSeqDown++
		return seq
	}
}

// UpdateStats updates flow statistics
func (f *Flow) UpdateStats(sent bool, bytes, chunks uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if sent {
		f.BytesSent += bytes
		f.ChunksSent += chunks
	} else {
		f.BytesReceived += bytes
		f.ChunksReceived += chunks
	}
}

// GetState returns the current flow state
func (f *Flow) GetState() FlowState {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.State
}

// SetState sets the flow state
func (f *Flow) SetState(state FlowState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.State = state
}

// FlowSetup is the initial handshake message from client to exit
type FlowSetup struct {
	Proto         uint32        `json:"proto"`
	FlowID        FlowID        `json:"flow_id"`
	ExitNodeID    crypto.NodeID `json:"exit_node_id"`
	Dest          string        `json:"dest"`
	Mode          FlowMode      `json:"mode"`
	ClientEphPub  []byte        `json:"client_eph_pub"` // X25519 public key
	SigClient     []byte        `json:"sig_client"`
}

// FlowSetupAck is the acknowledgment from exit to client
type FlowSetupAck struct {
	Proto            uint32 `json:"proto"`
	FlowID           FlowID `json:"flow_id"`
	ExitEphPub       []byte `json:"exit_eph_pub"` // X25519 public key
	RecvWindowChunks int    `json:"recv_window_chunks"`
	SigExit          []byte `json:"sig_exit"`
}

// GenerateFlowID generates a random flow ID
func GenerateFlowID() (FlowID, error) {
	var id FlowID
	if _, err := rand.Read(id[:]); err != nil {
		return id, err
	}
	return id, nil
}

// FlowIDFromBytes converts bytes to FlowID
func FlowIDFromBytes(b []byte) (FlowID, error) {
	var id FlowID
	if len(b) != 16 {
		return id, errors.New("invalid flow ID length")
	}
	copy(id[:], b)
	return id, nil
}

// Bytes returns the FlowID as bytes
func (f FlowID) Bytes() []byte {
	return f[:]
}

// FlowManager manages active flows
type FlowManager struct {
	mu sync.RWMutex

	flows      map[FlowID]*Flow
	maxFlows   int
	localNode  crypto.NodeID
	role       FlowRole
}

// NewFlowManager creates a new flow manager
func NewFlowManager(localNode crypto.NodeID, role FlowRole, maxFlows int) *FlowManager {
	return &FlowManager{
		flows:     make(map[FlowID]*Flow),
		maxFlows:  maxFlows,
		localNode: localNode,
		role:      role,
	}
}

// CreateFlow creates a new flow
func (fm *FlowManager) CreateFlow(exitNode crypto.NodeID, dest string, mode FlowMode) (*Flow, error) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if len(fm.flows) >= fm.maxFlows {
		return nil, errors.New("max flows exceeded")
	}

	flowID, err := GenerateFlowID()
	if err != nil {
		return nil, err
	}

	flow := NewFlow(flowID, fm.role, exitNode, dest, mode)
	fm.flows[flowID] = flow

	return flow, nil
}

// AddFlow adds an existing flow
func (fm *FlowManager) AddFlow(flow *Flow) error {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if len(fm.flows) >= fm.maxFlows {
		return errors.New("max flows exceeded")
	}

	if _, exists := fm.flows[flow.FlowID]; exists {
		return ErrFlowExists
	}

	fm.flows[flow.FlowID] = flow
	return nil
}

// GetFlow retrieves a flow by ID
func (fm *FlowManager) GetFlow(flowID FlowID) (*Flow, error) {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	flow, exists := fm.flows[flowID]
	if !exists {
		return nil, ErrFlowNotFound
	}

	return flow, nil
}

// RemoveFlow removes a flow
func (fm *FlowManager) RemoveFlow(flowID FlowID) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	delete(fm.flows, flowID)
}

// GetAllFlows returns all flows
func (fm *FlowManager) GetAllFlows() []*Flow {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	flows := make([]*Flow, 0, len(fm.flows))
	for _, flow := range fm.flows {
		flows = append(flows, flow)
	}

	return flows
}

// Count returns the number of active flows
func (fm *FlowManager) Count() int {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	return len(fm.flows)
}

// CleanupClosed removes flows in closed state
func (fm *FlowManager) CleanupClosed() int {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	removed := 0
	for id, flow := range fm.flows {
		if flow.GetState() == FlowStateClosed {
			delete(fm.flows, id)
			removed++
		}
	}

	return removed
}

// X25519KeyPair represents an X25519 key pair
type X25519KeyPair struct {
	PublicKey  []byte
	PrivateKey []byte
}

// GenerateX25519KeyPair generates an X25519 key pair
func GenerateX25519KeyPair() (*X25519KeyPair, error) {
	privateKey := make([]byte, curve25519.ScalarSize)
	if _, err := rand.Read(privateKey); err != nil {
		return nil, err
	}

	publicKey, err := curve25519.X25519(privateKey, curve25519.Basepoint)
	if err != nil {
		return nil, err
	}

	return &X25519KeyPair{
		PublicKey:  publicKey,
		PrivateKey: privateKey,
	}, nil
}

// DeriveSharedSecret derives a shared secret using X25519
func DeriveSharedSecret(privateKey, peerPublicKey []byte) ([]byte, error) {
	return curve25519.X25519(privateKey, peerPublicKey)
}

// Uint64ToBytes converts uint64 to bytes
func Uint64ToBytes(n uint64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, n)
	return b
}

// BytesToUint64 converts bytes to uint64
func BytesToUint64(b []byte) uint64 {
	return binary.BigEndian.Uint64(b)
}
