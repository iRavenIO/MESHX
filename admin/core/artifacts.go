package core

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// ArtifactType identifies the type of admin artifact.
type ArtifactType uint8

const (
	ArtifactTypeUnknown ArtifactType = iota
	ArtifactTypeAddNode
	ArtifactTypeRevokeNode
	ArtifactTypeUpdatePolicy
	ArtifactTypeBootstrapBundle
	ArtifactTypeKeyRotation
	ArtifactTypeEmergencyFreeze
)

// String returns the human-readable name of the artifact type.
func (at ArtifactType) String() string {
	switch at {
	case ArtifactTypeAddNode:
		return "AddNode"
	case ArtifactTypeRevokeNode:
		return "RevokeNode"
	case ArtifactTypeUpdatePolicy:
		return "UpdatePolicy"
	case ArtifactTypeBootstrapBundle:
		return "BootstrapBundle"
	case ArtifactTypeKeyRotation:
		return "KeyRotation"
	case ArtifactTypeEmergencyFreeze:
		return "EmergencyFreeze"
	default:
		return "Unknown"
	}
}

// NodeRole specifies the role of a node in the network.
type NodeRole uint8

const (
	NodeRoleUnknown NodeRole = iota
	NodeRoleClient
	NodeRoleRelay
	NodeRoleExit
)

// String returns the human-readable name of the node role.
func (nr NodeRole) String() string {
	switch nr {
	case NodeRoleClient:
		return "client"
	case NodeRoleRelay:
		return "relay"
	case NodeRoleExit:
		return "exit"
	default:
		return "unknown"
	}
}

// ParseNodeRole parses a string into a NodeRole.
func ParseNodeRole(s string) (NodeRole, error) {
	switch s {
	case "client":
		return NodeRoleClient, nil
	case "relay":
		return NodeRoleRelay, nil
	case "exit":
		return NodeRoleExit, nil
	default:
		return NodeRoleUnknown, fmt.Errorf("invalid node role: %s", s)
	}
}

// Artifact is the base structure for all admin artifacts.
// All state changes in MESHX are represented as signed artifacts.
type Artifact struct {
	Type      ArtifactType
	Epoch     uint64    // Monotonically increasing version
	Timestamp time.Time // Creation time (for audit/expiry)
	Payload   []byte    // Type-specific payload (CBOR-encoded)
	Signature []byte    // Ed25519 signature over canonical encoding
}

// AddNodePayload contains the data for adding a node to the network.
type AddNodePayload struct {
	NodeID       gossip.NodeID     // Node's public identity
	PublicKey    ed25519.PublicKey // Node's Ed25519 public key
	Role         NodeRole          // Node's role (client/relay/exit)
	RegionTag    string            // Geographic region (for diversity)
	ASNTag       string            // Autonomous system (for diversity)
	MaxBandwidth uint64            // Max bandwidth in bytes/sec (0 = unlimited)
	Notes        string            // Human-readable notes (operator name, etc.)
}

// RevokeNodePayload contains the data for revoking a node.
type RevokeNodePayload struct {
	NodeID gossip.NodeID // Node to revoke
	Reason string        // Human-readable reason (required for audit)
}

// UpdatePolicyPayload contains network-wide policy updates.
type UpdatePolicyPayload struct {
	PolicyKey   string // Policy identifier (e.g., "max_degree", "gossip_interval")
	PolicyValue []byte // CBOR-encoded value
	Description string // Human-readable description
}

// BootstrapBundlePayload contains initial bootstrap material.
type BootstrapBundlePayload struct {
	SeedNodes         []SeedNodeDescriptor // Initial seed nodes
	AdminKey          []byte               // Admin public key bytes (variable length based on algorithm)
	AdminKeyAlgorithm KeyAlgorithm         // Algorithm for admin key (Ed25519 or ECDSA-P256)
	NetworkID         [32]byte             // Network identifier (prevents cross-network replay)
	Version           uint32               // Bundle format version (2 = with algorithm support)
}

// SeedNodeDescriptor describes a seed node for bootstrap.
type SeedNodeDescriptor struct {
	NodeID    gossip.NodeID
	Endpoints []string  // Network addresses (e.g., "ip:port")
	RegionTag string    // Geographic region
	ASNTag    string    // Autonomous system
	PublicKey ed25519.PublicKey
}

// KeyRotationPayload contains admin key rotation data.
type KeyRotationPayload struct {
	OldKeyID        KeyID        // Previous admin key ID
	NewKey          []byte       // New admin public key bytes
	NewKeyAlgorithm KeyAlgorithm // Algorithm for new key
	EffectiveAt     time.Time    // When rotation takes effect
	Reason          string       // Human-readable reason
}

// EmergencyFreezePayload halts all network state changes.
// Used only in catastrophic scenarios (key compromise, critical bug).
type EmergencyFreezePayload struct {
	Reason    string    // Human-readable reason (REQUIRED)
	ExpiresAt time.Time // Automatic unfreeze time (prevents permanent freeze)
}

// ArtifactID is a unique identifier for an artifact.
// Computed as: hex(SHA256(canonical_encoding))
type ArtifactID [32]byte

// String returns the hex encoding of the artifact ID.
func (aid ArtifactID) String() string {
	return hex.EncodeToString(aid[:])
}

// NewArtifact creates a new unsigned artifact.
// Signature must be added via Sign() before use.
func NewArtifact(artifactType ArtifactType, epoch uint64, payload []byte) *Artifact {
	return &Artifact{
		Type:      artifactType,
		Epoch:     epoch,
		Timestamp: time.Now().UTC(),
		Payload:   payload,
		Signature: nil,
	}
}

// Sign signs the artifact with the given admin identity.
// This computes the canonical encoding and generates an Ed25519 signature.
func (a *Artifact) Sign(admin *AdminIdentity) error {
	if admin == nil {
		return errors.New("admin identity cannot be nil")
	}

	canonical := a.CanonicalEncoding()
	a.Signature = admin.Sign(canonical)
	return nil
}

// Verify verifies the artifact signature against the given admin public key.
func (a *Artifact) Verify(adminKey *AdminPublicKey) error {
	if adminKey == nil {
		return errors.New("admin public key cannot be nil")
	}

	if len(a.Signature) == 0 {
		return errors.New("artifact is not signed")
	}

	canonical := a.CanonicalEncoding()
	if !adminKey.Verify(canonical, a.Signature) {
		return errors.New("signature verification failed")
	}

	return nil
}

// ID computes the artifact ID.
// This is deterministic and used for deduplication.
func (a *Artifact) ID() ArtifactID {
	return ComputeArtifactID(a)
}

// Validate performs basic validation on the artifact.
func (a *Artifact) Validate() error {
	if a.Type == ArtifactTypeUnknown {
		return errors.New("invalid artifact type")
	}

	if a.Epoch == 0 {
		return errors.New("epoch cannot be zero")
	}

	if a.Timestamp.IsZero() {
		return errors.New("timestamp cannot be zero")
	}

	if len(a.Payload) == 0 {
		return errors.New("payload cannot be empty")
	}

	if len(a.Signature) == 0 {
		return errors.New("artifact must be signed")
	}

	// Check timestamp is not too far in the future (prevents future-dated attacks)
	maxFuture := time.Now().UTC().Add(10 * time.Minute)
	if a.Timestamp.After(maxFuture) {
		return fmt.Errorf("timestamp too far in future: %v", a.Timestamp)
	}

	return nil
}

// IsExpired checks if the artifact is older than the given TTL.
func (a *Artifact) IsExpired(ttl time.Duration) bool {
	expiryTime := a.Timestamp.Add(ttl)
	return time.Now().UTC().After(expiryTime)
}

// Summary returns a human-readable summary of the artifact.
func (a *Artifact) Summary() string {
	return fmt.Sprintf("Artifact{Type=%s, Epoch=%d, Timestamp=%s, PayloadSize=%d, Signed=%v}",
		a.Type, a.Epoch, a.Timestamp.Format(time.RFC3339), len(a.Payload), len(a.Signature) > 0)
}
