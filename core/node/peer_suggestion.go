package node

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/core/gossip"
)

// PeerSuggestion represents an untrusted hint about a potential peer.
// All fields are hints only and MUST be verified via PerformIdentityHandshake.
//
// Security: This structure carries no authority. A suggestion from peer B
// about peer C does NOT imply C is trusted. Caller must verify C independently.
type PeerSuggestion struct {
	PeerID        gossip.NodeID // Suggested peer's node ID
	Endpoint      string        // IP:port where peer can be reached
	PublicKeyHash [32]byte      // SHA256(peer's Ed25519 public key)
	CertHash      [32]byte      // SHA256(peer's MembershipCertificate)
	ValidUntil    time.Time     // Expiry time for this suggestion
	SuggestedBy   gossip.NodeID // Who suggested this peer
	SuggestedAt   time.Time     // When suggestion was made
}

// NewPeerSuggestion creates a peer suggestion from verified identity.
// This is called when a node wants to suggest a known peer to a neighbor.
//
// The suggestion includes hashes of the peer's public key and certificate
// to allow pre-filtering, but these hashes are NOT a substitute for
// full certificate verification during handshake.
func NewPeerSuggestion(
	identity *VerifiedPeerIdentity,
	endpoint string,
	suggestedBy gossip.NodeID,
	ttl time.Duration,
) *PeerSuggestion {
	now := time.Now()

	return &PeerSuggestion{
		PeerID:        identity.NodeID,
		Endpoint:      endpoint,
		PublicKeyHash: sha256.Sum256(identity.PublicKey),
		CertHash:      computeCertHash(identity),
		ValidUntil:    now.Add(ttl),
		SuggestedBy:   suggestedBy,
		SuggestedAt:   now,
	}
}

// IsValid checks basic validity of a suggestion.
// This is a pre-filter only. Full verification happens during handshake.
func (ps *PeerSuggestion) IsValid(now time.Time) bool {
	// Check expiry
	if now.After(ps.ValidUntil) {
		return false
	}

	// Check endpoint format
	if ps.Endpoint == "" {
		return false
	}

	// Check zero values
	if ps.PeerID == (gossip.NodeID{}) {
		return false
	}

	if ps.PublicKeyHash == [32]byte{} {
		return false
	}

	if ps.CertHash == [32]byte{} {
		return false
	}

	return true
}

// IsExpired checks if suggestion has expired.
func (ps *PeerSuggestion) IsExpired(now time.Time) bool {
	return now.After(ps.ValidUntil)
}

// Serialize converts suggestion to wire format.
//
// Format:
// - PeerID: 32 bytes
// - Endpoint length: 2 bytes
// - Endpoint: variable
// - PublicKeyHash: 32 bytes
// - CertHash: 32 bytes
// - ValidUntil: 8 bytes (Unix nanoseconds)
// - SuggestedBy: 32 bytes
// - SuggestedAt: 8 bytes (Unix nanoseconds)
func (ps *PeerSuggestion) Serialize() ([]byte, error) {
	endpointBytes := []byte(ps.Endpoint)
	if len(endpointBytes) > 255 {
		return nil, fmt.Errorf("endpoint too long: %d bytes", len(endpointBytes))
	}

	// Calculate size
	size := 32 + 2 + len(endpointBytes) + 32 + 32 + 8 + 32 + 8
	buf := make([]byte, size)
	offset := 0

	// PeerID
	copy(buf[offset:], ps.PeerID[:])
	offset += 32

	// Endpoint length + data
	binary.BigEndian.PutUint16(buf[offset:], uint16(len(endpointBytes)))
	offset += 2
	copy(buf[offset:], endpointBytes)
	offset += len(endpointBytes)

	// PublicKeyHash
	copy(buf[offset:], ps.PublicKeyHash[:])
	offset += 32

	// CertHash
	copy(buf[offset:], ps.CertHash[:])
	offset += 32

	// ValidUntil
	binary.BigEndian.PutUint64(buf[offset:], uint64(ps.ValidUntil.UnixNano()))
	offset += 8

	// SuggestedBy
	copy(buf[offset:], ps.SuggestedBy[:])
	offset += 32

	// SuggestedAt
	binary.BigEndian.PutUint64(buf[offset:], uint64(ps.SuggestedAt.UnixNano()))

	return buf, nil
}

// DeserializePeerSuggestion parses suggestion from wire format.
func DeserializePeerSuggestion(data []byte) (*PeerSuggestion, error) {
	if len(data) < 32+2 {
		return nil, fmt.Errorf("data too short: %d bytes", len(data))
	}

	ps := &PeerSuggestion{}
	offset := 0

	// PeerID
	copy(ps.PeerID[:], data[offset:offset+32])
	offset += 32

	// Endpoint length
	endpointLen := int(binary.BigEndian.Uint16(data[offset : offset+2]))
	offset += 2

	if len(data) < offset+endpointLen {
		return nil, fmt.Errorf("insufficient data for endpoint: have %d, need %d", len(data)-offset, endpointLen)
	}

	// Endpoint data
	ps.Endpoint = string(data[offset : offset+endpointLen])
	offset += endpointLen

	// Remaining fixed fields
	if len(data) < offset+32+32+8+32+8 {
		return nil, fmt.Errorf("insufficient data for fixed fields")
	}

	// PublicKeyHash
	copy(ps.PublicKeyHash[:], data[offset:offset+32])
	offset += 32

	// CertHash
	copy(ps.CertHash[:], data[offset:offset+32])
	offset += 32

	// ValidUntil
	validUntilNano := int64(binary.BigEndian.Uint64(data[offset : offset+8]))
	ps.ValidUntil = time.Unix(0, validUntilNano)
	offset += 8

	// SuggestedBy
	copy(ps.SuggestedBy[:], data[offset:offset+32])
	offset += 32

	// SuggestedAt
	suggestedAtNano := int64(binary.BigEndian.Uint64(data[offset : offset+8]))
	ps.SuggestedAt = time.Unix(0, suggestedAtNano)

	return ps, nil
}

// computeCertHash computes a hash of the certificate for pre-filtering.
// This is NOT a substitute for full signature verification.
func computeCertHash(identity *VerifiedPeerIdentity) [32]byte {
	// We don't have the full certificate in VerifiedPeerIdentity,
	// so we hash the available fields as a fingerprint.
	// This is sufficient for pre-filtering (avoiding duplicate suggestions).
	h := sha256.New()
	h.Write(identity.NodeID[:])
	h.Write(identity.PublicKey)
	h.Write([]byte(identity.Platform))
	for _, role := range identity.AllowedRoles {
		h.Write([]byte(role))
	}

	var result [32]byte
	copy(result[:], h.Sum(nil))
	return result
}

// SuggestionQuality tracks the quality of suggestions from a peer.
// Used to penalize peers that suggest unreachable or invalid peers.
type SuggestionQuality struct {
	SuccessCount int
	FailureCount int
	LastFailure  time.Time
}

// RecordSuccess increments success counter.
func (sq *SuggestionQuality) RecordSuccess() {
	sq.SuccessCount++
}

// RecordFailure increments failure counter.
func (sq *SuggestionQuality) RecordFailure() {
	sq.FailureCount++
	sq.LastFailure = time.Now()
}

// Score returns a quality score in [0.0, 1.0].
// Score decreases with failures, increases with successes.
func (sq *SuggestionQuality) Score() float64 {
	total := sq.SuccessCount + sq.FailureCount
	if total == 0 {
		return 1.0 // No history, assume good
	}

	return float64(sq.SuccessCount) / float64(total)
}

// IsPenalized returns true if peer should be temporarily ignored.
// Peers with score < 0.3 and recent failures are penalized.
func (sq *SuggestionQuality) IsPenalized(now time.Time) bool {
	if sq.Score() < 0.3 && now.Sub(sq.LastFailure) < 5*time.Minute {
		return true
	}
	return false
}

// RequestPeerSuggestions is a request for peer suggestions.
// This message MUST be sent over an authenticated session.
type RequestPeerSuggestions struct {
	RequestID  [16]byte  // Random nonce for request tracking
	MaxResults int       // Max peers requested (will be capped)
	Timestamp  time.Time // Request timestamp (replay protection)
}

// Serialize converts request to wire format.
func (rps *RequestPeerSuggestions) Serialize() []byte {
	buf := make([]byte, 16+4+8)
	offset := 0

	// RequestID
	copy(buf[offset:], rps.RequestID[:])
	offset += 16

	// MaxResults
	binary.BigEndian.PutUint32(buf[offset:], uint32(rps.MaxResults))
	offset += 4

	// Timestamp
	binary.BigEndian.PutUint64(buf[offset:], uint64(rps.Timestamp.UnixNano()))

	return buf
}

// DeserializeRequestPeerSuggestions parses request from wire format.
func DeserializeRequestPeerSuggestions(data []byte) (*RequestPeerSuggestions, error) {
	if len(data) < 28 {
		return nil, fmt.Errorf("insufficient data: %d bytes", len(data))
	}

	rps := &RequestPeerSuggestions{}
	offset := 0

	// RequestID
	copy(rps.RequestID[:], data[offset:offset+16])
	offset += 16

	// MaxResults
	rps.MaxResults = int(binary.BigEndian.Uint32(data[offset : offset+4]))
	offset += 4

	// Timestamp
	timestampNano := int64(binary.BigEndian.Uint64(data[offset : offset+8]))
	rps.Timestamp = time.Unix(0, timestampNano)

	return rps, nil
}

// ProvidePeerSuggestions is a response with peer suggestions.
// This message MUST be sent over an authenticated session.
type ProvidePeerSuggestions struct {
	RequestID   [16]byte          // Matches request
	Suggestions []*PeerSuggestion // Bounded list of suggestions
	Timestamp   time.Time         // Response timestamp
}

// Serialize converts response to wire format.
func (pps *ProvidePeerSuggestions) Serialize() ([]byte, error) {
	// Calculate size
	size := 16 + 4 + 8 // RequestID + count + timestamp
	for _, s := range pps.Suggestions {
		sBytes, err := s.Serialize()
		if err != nil {
			return nil, fmt.Errorf("failed to serialize suggestion: %w", err)
		}
		size += 4 + len(sBytes) // length prefix + data
	}

	buf := make([]byte, size)
	offset := 0

	// RequestID
	copy(buf[offset:], pps.RequestID[:])
	offset += 16

	// Count
	binary.BigEndian.PutUint32(buf[offset:], uint32(len(pps.Suggestions)))
	offset += 4

	// Timestamp
	binary.BigEndian.PutUint64(buf[offset:], uint64(pps.Timestamp.UnixNano()))
	offset += 8

	// Suggestions
	for _, s := range pps.Suggestions {
		sBytes, _ := s.Serialize()
		binary.BigEndian.PutUint32(buf[offset:], uint32(len(sBytes)))
		offset += 4
		copy(buf[offset:], sBytes)
		offset += len(sBytes)
	}

	return buf, nil
}

// DeserializeProvidePeerSuggestions parses response from wire format.
func DeserializeProvidePeerSuggestions(data []byte) (*ProvidePeerSuggestions, error) {
	if len(data) < 28 {
		return nil, fmt.Errorf("insufficient data: %d bytes", len(data))
	}

	pps := &ProvidePeerSuggestions{}
	offset := 0

	// RequestID
	copy(pps.RequestID[:], data[offset:offset+16])
	offset += 16

	// Count
	count := int(binary.BigEndian.Uint32(data[offset : offset+4]))
	offset += 4

	if count > 100 { // Sanity check
		return nil, fmt.Errorf("unreasonable suggestion count: %d", count)
	}

	// Timestamp
	timestampNano := int64(binary.BigEndian.Uint64(data[offset : offset+8]))
	pps.Timestamp = time.Unix(0, timestampNano)
	offset += 8

	// Suggestions
	pps.Suggestions = make([]*PeerSuggestion, 0, count)
	for i := 0; i < count; i++ {
		if len(data) < offset+4 {
			return nil, fmt.Errorf("insufficient data for suggestion %d length", i)
		}

		sLen := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		offset += 4

		if len(data) < offset+sLen {
			return nil, fmt.Errorf("insufficient data for suggestion %d", i)
		}

		s, err := DeserializePeerSuggestion(data[offset : offset+sLen])
		if err != nil {
			return nil, fmt.Errorf("failed to deserialize suggestion %d: %w", i, err)
		}

		pps.Suggestions = append(pps.Suggestions, s)
		offset += sLen
	}

	return pps, nil
}

// Helper function to create cert hash from actual certificate (when available).
// This is used when suggesting peers we have full certificates for.
func ComputeCertificateHash(cert *controlplane.MembershipCertificate) [32]byte {
	// Hash the canonical certificate bytes
	certBytes := cert.Serialize() // Assumes MembershipCertificate has Serialize method
	return sha256.Sum256(certBytes)
}
