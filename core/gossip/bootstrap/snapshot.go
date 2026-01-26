package bootstrap

import (
	"crypto/ed25519"
	"encoding/binary"
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// Snapshot configuration constants
const (
	// Maximum peer candidates in bootstrap response
	MaxPeerCandidates = 50

	// Maximum path hints in bootstrap response
	MaxPathHints = 50

	// Maximum response size (64 KB)
	MaxResponseSize = 64 * 1024

	// Minimum time between serving bootstrap responses to same requester
	MinBootstrapInterval = 1 * time.Minute

	// Protocol version
	BootstrapProtocolVersion = 1
)

// BootstrapRequest represents a request for bootstrap snapshot
type BootstrapRequest struct {
	// Protocol version
	Version uint8

	// Requester identity
	RequesterID gossip.NodeID
	Role        string

	// Known state digests (for delta computation)
	MembershipDigest [32]byte // Hash of known peers
	HintDigest       [32]byte // Hash of known hints

	// Timestamp
	Timestamp time.Time

	// Signature (requester signs the request)
	Signature []byte
}

// EncodeRequest serializes BootstrapRequest to bytes
func (br *BootstrapRequest) EncodeRequest() []byte {
	// Calculate size: version(1) + requesterID(32) + role(variable) + digests(64) + timestamp(8)
	roleBytes := []byte(br.Role)
	roleLen := len(roleBytes)
	if roleLen > 255 {
		roleLen = 255
		roleBytes = roleBytes[:255]
	}

	buf := make([]byte, 1+32+1+roleLen+64+8)
	offset := 0

	// Version
	buf[offset] = br.Version
	offset++

	// RequesterID
	copy(buf[offset:], br.RequesterID[:])
	offset += 32

	// Role (length-prefixed)
	buf[offset] = byte(roleLen)
	offset++
	copy(buf[offset:], roleBytes)
	offset += roleLen

	// MembershipDigest
	copy(buf[offset:], br.MembershipDigest[:])
	offset += 32

	// HintDigest
	copy(buf[offset:], br.HintDigest[:])
	offset += 32

	// Timestamp
	binary.BigEndian.PutUint64(buf[offset:], uint64(br.Timestamp.UnixMilli()))

	return buf
}

// Sign signs the bootstrap request
func (br *BootstrapRequest) Sign(privateKey ed25519.PrivateKey) error {
	message := br.EncodeRequest()
	br.Signature = ed25519.Sign(privateKey, message)
	return nil
}

// Verify verifies the bootstrap request signature
func (br *BootstrapRequest) Verify(publicKey ed25519.PublicKey) error {
	message := br.EncodeRequest()
	if !ed25519.Verify(publicKey, message, br.Signature) {
		return fmt.Errorf("bootstrap request signature verification failed")
	}
	return nil
}

// PeerCandidate represents a peer candidate for bootstrapping
type PeerCandidate struct {
	NodeID    gossip.NodeID
	Endpoints []string
	Region    string
	ASN       string
	Role      string
}

// BootstrapResponse represents a response to bootstrap request
type BootstrapResponse struct {
	// Protocol version
	Version uint8

	// Responder identity
	ResponderID gossip.NodeID

	// Bounded peer candidates (max 50)
	PeerCandidates []PeerCandidate

	// Bounded path hints (max 50)
	PathHints []gossip.PathHint

	// Current membership digest
	MembershipDigest [32]byte

	// Timestamp
	Timestamp time.Time

	// Signature (responder signs the response)
	Signature []byte
}

// EncodeResponse serializes BootstrapResponse header for signing
func (br *BootstrapResponse) EncodeResponse() []byte {
	// Encode: version(1) + responderID(32) + peerCount(2) + hintCount(2) + digests(32) + timestamp(8)
	buf := make([]byte, 1+32+2+2+32+8)
	offset := 0

	// Version
	buf[offset] = br.Version
	offset++

	// ResponderID
	copy(buf[offset:], br.ResponderID[:])
	offset += 32

	// PeerCandidates count
	binary.BigEndian.PutUint16(buf[offset:], uint16(len(br.PeerCandidates)))
	offset += 2

	// PathHints count
	binary.BigEndian.PutUint16(buf[offset:], uint16(len(br.PathHints)))
	offset += 2

	// MembershipDigest
	copy(buf[offset:], br.MembershipDigest[:])
	offset += 32

	// Timestamp
	binary.BigEndian.PutUint64(buf[offset:], uint64(br.Timestamp.UnixMilli()))

	return buf
}

// Sign signs the bootstrap response
func (br *BootstrapResponse) Sign(privateKey ed25519.PrivateKey) error {
	message := br.EncodeResponse()
	br.Signature = ed25519.Sign(privateKey, message)
	return nil
}

// Verify verifies the bootstrap response signature
func (br *BootstrapResponse) Verify(publicKey ed25519.PublicKey) error {
	message := br.EncodeResponse()
	if !ed25519.Verify(publicKey, message, br.Signature) {
		return fmt.Errorf("bootstrap response signature verification failed")
	}
	return nil
}

// EstimateSize estimates the serialized size of the response
func (br *BootstrapResponse) EstimateSize() int {
	size := 1 + 32 + 2 + 2 + 32 + 8 + 64 // Header + signature

	// Peer candidates (approximate: NodeID + endpoints + tags)
	size += len(br.PeerCandidates) * 200

	// Path hints (133 bytes per hint from PR-3)
	size += len(br.PathHints) * 133

	return size
}

// BootstrapResponder manages bootstrap response rate limiting
type BootstrapResponder struct {
	// Last response time per requester
	lastResponse map[gossip.NodeID]time.Time

	mu sync.Mutex
}

// NewBootstrapResponder creates a new bootstrap responder
func NewBootstrapResponder() *BootstrapResponder {
	return &BootstrapResponder{
		lastResponse: make(map[gossip.NodeID]time.Time),
	}
}

// CanRespond checks if we can respond to a requester (rate limiting)
func (br *BootstrapResponder) CanRespond(requesterID gossip.NodeID) bool {
	br.mu.Lock()
	defer br.mu.Unlock()

	lastTime, exists := br.lastResponse[requesterID]
	if !exists {
		return true
	}

	return time.Since(lastTime) >= MinBootstrapInterval
}

// RecordResponse records that we responded to a requester
func (br *BootstrapResponder) RecordResponse(requesterID gossip.NodeID) {
	br.mu.Lock()
	defer br.mu.Unlock()

	br.lastResponse[requesterID] = time.Now()
}

// CleanupOld removes old response records
func (br *BootstrapResponder) CleanupOld(maxAge time.Duration) {
	br.mu.Lock()
	defer br.mu.Unlock()

	now := time.Now()
	for id, lastTime := range br.lastResponse {
		if now.Sub(lastTime) > maxAge {
			delete(br.lastResponse, id)
		}
	}
}

// CreateBootstrapResponse creates a bounded bootstrap response
func CreateBootstrapResponse(
	responderID gossip.NodeID,
	peers []PeerCandidate,
	hints []gossip.PathHint,
	membershipDigest [32]byte,
) *BootstrapResponse {
	// Bound peer candidates
	peerCandidates := peers
	if len(peerCandidates) > MaxPeerCandidates {
		peerCandidates = peerCandidates[:MaxPeerCandidates]
	}

	// Bound path hints
	pathHints := hints
	if len(pathHints) > MaxPathHints {
		pathHints = pathHints[:MaxPathHints]
	}

	resp := &BootstrapResponse{
		Version:          BootstrapProtocolVersion,
		ResponderID:      responderID,
		PeerCandidates:   peerCandidates,
		PathHints:        pathHints,
		MembershipDigest: membershipDigest,
		Timestamp:        time.Now(),
	}

	return resp
}

// ValidateBootstrapResponse validates a bootstrap response
func ValidateBootstrapResponse(resp *BootstrapResponse) error {
	// Check version
	if resp.Version != BootstrapProtocolVersion {
		return fmt.Errorf("unsupported bootstrap protocol version: %d", resp.Version)
	}

	// Check bounds
	if len(resp.PeerCandidates) > MaxPeerCandidates {
		return fmt.Errorf("too many peer candidates: %d (max %d)", len(resp.PeerCandidates), MaxPeerCandidates)
	}

	if len(resp.PathHints) > MaxPathHints {
		return fmt.Errorf("too many path hints: %d (max %d)", len(resp.PathHints), MaxPathHints)
	}

	// Check size estimate
	estimatedSize := resp.EstimateSize()
	if estimatedSize > MaxResponseSize {
		return fmt.Errorf("response too large: %d bytes (max %d)", estimatedSize, MaxResponseSize)
	}

	// Check timestamp (not too old, not from future)
	now := time.Now()
	age := now.Sub(resp.Timestamp)
	if age > 5*time.Minute {
		return fmt.Errorf("response too old: %s", age)
	}
	if age < -5*time.Second {
		return fmt.Errorf("response from future: %s", -age)
	}

	return nil
}
