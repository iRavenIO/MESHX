package membership

import (
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// PeerState represents the lifecycle state of a peer
type PeerState int

const (
	// PeerCandidate: discovered but not yet authenticated
	PeerCandidate PeerState = iota
	// PeerAuthenticated: handshake complete, identity verified
	PeerAuthenticated
	// PeerHealthy: actively responding to liveness probes
	PeerHealthy
	// PeerSuspect: missed recent probes, may be failing
	PeerSuspect
	// PeerFailed: confirmed unreachable or revoked
	PeerFailed
)

func (s PeerState) String() string {
	switch s {
	case PeerCandidate:
		return "Candidate"
	case PeerAuthenticated:
		return "Authenticated"
	case PeerHealthy:
		return "Healthy"
	case PeerSuspect:
		return "Suspect"
	case PeerFailed:
		return "Failed"
	default:
		return "Unknown"
	}
}

// Peer represents a known peer in the overlay network
type Peer struct {
	// Identity
	NodeID    gossip.NodeID
	PublicKey []byte // Ed25519 public key (32 bytes)

	// State
	State     PeerState
	StateTime time.Time // When current state was entered

	// Liveness
	LastSeen     time.Time
	LastPingSent time.Time
	LastPongRecv time.Time
	Incarnation  uint64 // SWIM incarnation number for refuting suspicions

	// Connectivity
	Endpoints []string // Known endpoints (IP:port)
	RTT       time.Duration

	// Reputation (for abuse resistance)
	ReputationScore int // Higher is better, starts at 0

	mu sync.RWMutex
}

// NewPeer creates a new peer in Candidate state
func NewPeer(nodeID gossip.NodeID, publicKey []byte) *Peer {
	now := time.Now()
	return &Peer{
		NodeID:          nodeID,
		PublicKey:       publicKey,
		State:           PeerCandidate,
		StateTime:       now,
		LastSeen:        now,
		Incarnation:     0,
		Endpoints:       make([]string, 0),
		ReputationScore: 0,
	}
}

// UpdateState transitions peer to a new state
func (p *Peer) UpdateState(newState PeerState) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.State != newState {
		p.State = newState
		p.StateTime = time.Now()
	}
}

// GetState returns current state (thread-safe)
func (p *Peer) GetState() PeerState {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.State
}

// MarkSeen updates LastSeen timestamp
func (p *Peer) MarkSeen() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.LastSeen = time.Now()
}

// MarkPingSent updates LastPingSent timestamp
func (p *Peer) MarkPingSent() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.LastPingSent = time.Now()
}

// MarkPongReceived updates LastPongRecv and RTT
func (p *Peer) MarkPongReceived(rtt time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.LastPongRecv = time.Now()
	p.RTT = rtt

	// Receiving pong transitions Suspect → Healthy
	if p.State == PeerSuspect {
		p.State = PeerHealthy
		p.StateTime = time.Now()
	}
}

// IncrementIncarnation bumps incarnation number (for refuting suspicions)
func (p *Peer) IncrementIncarnation() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.Incarnation++
	return p.Incarnation
}

// GetIncarnation returns current incarnation
func (p *Peer) GetIncarnation() uint64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.Incarnation
}

// AddEndpoint adds a new endpoint if not already known
func (p *Peer) AddEndpoint(endpoint string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, ep := range p.Endpoints {
		if ep == endpoint {
			return // Already known
		}
	}

	p.Endpoints = append(p.Endpoints, endpoint)
}

// GetEndpoints returns copy of endpoints (thread-safe)
func (p *Peer) GetEndpoints() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	endpoints := make([]string, len(p.Endpoints))
	copy(endpoints, p.Endpoints)
	return endpoints
}

// AdjustReputation modifies reputation score (bounded to [-100, 100])
func (p *Peer) AdjustReputation(delta int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.ReputationScore += delta

	// Clamp to bounds
	if p.ReputationScore > 100 {
		p.ReputationScore = 100
	} else if p.ReputationScore < -100 {
		p.ReputationScore = -100
	}
}

// GetReputation returns current reputation score
func (p *Peer) GetReputation() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.ReputationScore
}

// IsSuspicious returns true if peer should be suspected based on last pong time
func (p *Peer) IsSuspicious(timeout time.Duration) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()

	// If we've sent a ping but haven't received pong within timeout, suspect
	if p.State == PeerHealthy && !p.LastPingSent.IsZero() {
		// If never received a pong, check time since ping was sent
		if p.LastPongRecv.IsZero() {
			return time.Since(p.LastPingSent) > timeout
		}
		// If received pong before, check if it's stale
		return time.Since(p.LastPongRecv) > timeout
	}

	return false
}

// String returns human-readable representation
func (p *Peer) String() string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	return fmt.Sprintf("Peer{ID: %x, State: %s, Inc: %d, Reputation: %d, Endpoints: %v}",
		p.NodeID[:8], p.State, p.Incarnation, p.ReputationScore, p.Endpoints)
}
