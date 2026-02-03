package controlplane

import (
	"crypto/ed25519"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
)

// Protocol version
const ProtocolVersion = 1

// UpdateType defines the type of admin update
type UpdateType string

const (
	UpdateTypeAddNode          UpdateType = "add_node"
	UpdateTypeRevokeNode       UpdateType = "revoke_node"
	UpdateTypeNodePolicy       UpdateType = "node_policy"
	UpdateTypeGlobalPolicy     UpdateType = "global_policy"
	UpdateTypeSeedList         UpdateType = "seed_list"
	UpdateTypeAdminKeyRotation UpdateType = "admin_key_rotation"
)

// NodeRole defines the role of a node in the network
type NodeRole string

const (
	NodeRoleClient NodeRole = "client"
	NodeRoleRelay  NodeRole = "relay"
	NodeRoleExit   NodeRole = "exit"
)

// UpdateID is a unique identifier for an update
type UpdateID [32]byte

// AdminUpdate represents a signed administrative update
type AdminUpdate struct {
	Proto     uint32     `json:"proto"`
	Type      UpdateType `json:"type"`
	Epoch     uint64     `json:"epoch"`
	NotBefore time.Time  `json:"not_before"`
	NotAfter  time.Time  `json:"not_after"`
	Payload   []byte     `json:"payload"`
	Signature []byte     `json:"signature"`
}

// AdminBatch represents a signed update history snapshot (SUH)
type AdminBatch struct {
	BatchID     string    `json:"batch_id"`
	EpochMin    uint64    `json:"epoch_min"`
	EpochMax    uint64    `json:"epoch_max"`
	MerkleRoot  []byte    `json:"merkle_root"`
	Timestamp   time.Time `json:"timestamp"`
	Signature   []byte    `json:"signature"`
}

// AddNodePayload contains the data for adding a node
type AddNodePayload struct {
	NodeID      crypto.NodeID    `json:"node_id"`
	Role        string           `json:"role"`
	IdentityPub ed25519.PublicKey `json:"identity_pub"`
	RegionTag   string           `json:"region_tag,omitempty"`
	ASNTag      string           `json:"asn_tag,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// RevokeNodePayload contains the data for revoking a node
type RevokeNodePayload struct {
	NodeID crypto.NodeID `json:"node_id"`
	Reason string        `json:"reason,omitempty"`
}

// NodePolicyPayload contains node-specific policy updates
type NodePolicyPayload struct {
	NodeID      crypto.NodeID     `json:"node_id"`
	MaxFlows    *int              `json:"max_flows,omitempty"`
	RateLimit   *float64          `json:"rate_limit,omitempty"`
	Constraints map[string]string `json:"constraints,omitempty"`
}

// GlobalPolicyPayload contains network-wide policy updates
type GlobalPolicyPayload struct {
	MinProtocolVersion *uint32           `json:"min_protocol_version,omitempty"`
	MaxPathLength      *int              `json:"max_path_length,omitempty"`
	DefaultTTL         *uint8            `json:"default_ttl,omitempty"`
	Parameters         map[string]string `json:"parameters,omitempty"`
}

// SeedListPayload contains bootstrap seed endpoints
type SeedListPayload struct {
	Seeds []SeedEndpoint `json:"seeds"`
}

// SeedEndpoint represents a bootstrap seed
type SeedEndpoint struct {
	NodeID    crypto.NodeID `json:"node_id"`
	Address   string        `json:"address"`
	RegionTag string        `json:"region_tag,omitempty"`
	ASNTag    string        `json:"asn_tag,omitempty"`
}

// AdminKeyRotationPayload contains new admin public key.
// Supports both Ed25519 and ECDSA-P256 keys via the algorithm-aware AdminPublicKey.
type AdminKeyRotationPayload struct {
	NewPublicKey *adminkey.AdminPublicKey `json:"-"`                  // Algorithm-aware key (not serialized directly)
	NewKeyBytes  []byte               `json:"new_key_bytes"`      // Raw key bytes for serialization
	NewAlgorithm string               `json:"new_algorithm"`      // "Ed25519" or "ECDSA-P256"
	EffectiveAt  time.Time            `json:"effective_at"`
}

// AdminKeySet manages admin public keys including rotations.
// Supports both Ed25519 and ECDSA-P256 keys via algorithm-aware AdminPublicKey.
type AdminKeySet struct {
	CurrentKey     *adminkey.AdminPublicKey
	FutureKeys     []AdminKeyRotationPayload
	HistoricalKeys []*adminkey.AdminPublicKey
}

// GetActiveKey returns the appropriate admin key for a given timestamp.
// Returns the current key or a future key that has become effective.
func (aks *AdminKeySet) GetActiveKey(timestamp time.Time) *adminkey.AdminPublicKey {
	// Check if any future key is now active
	for _, rotation := range aks.FutureKeys {
		if timestamp.After(rotation.EffectiveAt) || timestamp.Equal(rotation.EffectiveAt) {
			return rotation.NewPublicKey
		}
	}
	return aks.CurrentKey
}

// AddFutureKey adds a scheduled key rotation
func (aks *AdminKeySet) AddFutureKey(rotation AdminKeyRotationPayload) {
	aks.FutureKeys = append(aks.FutureKeys, rotation)
}

// PromoteFutureKey promotes a future key to current if its effective time has passed
func (aks *AdminKeySet) PromoteFutureKey(now time.Time) bool {
	for i, rotation := range aks.FutureKeys {
		if now.After(rotation.EffectiveAt) || now.Equal(rotation.EffectiveAt) {
			// Archive current key
			aks.HistoricalKeys = append(aks.HistoricalKeys, aks.CurrentKey)
			// Promote future key
			aks.CurrentKey = rotation.NewPublicKey
			// Remove from future keys
			aks.FutureKeys = append(aks.FutureKeys[:i], aks.FutureKeys[i+1:]...)
			return true
		}
	}
	return false
}

// NodeEntry represents a node in the admin state
type NodeEntry struct {
	NodeID      crypto.NodeID
	Role        string
	IdentityPub ed25519.PublicKey
	RegionTag   string
	ASNTag      string
	Metadata    map[string]string
	AddedEpoch  uint64
	AddedAt     time.Time
}

// AuthState represents the authorization state of a node
type AuthState int

const (
	AuthStateUnknown AuthState = iota
	AuthStateAuthorized
	AuthStateRevoked
	AuthStateExpired
)

func (as AuthState) String() string {
	switch as {
	case AuthStateUnknown:
		return "unknown"
	case AuthStateAuthorized:
		return "authorized"
	case AuthStateRevoked:
		return "revoked"
	case AuthStateExpired:
		return "expired"
	default:
		return "invalid"
	}
}
