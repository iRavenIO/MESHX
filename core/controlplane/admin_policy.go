package controlplane

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// AdminPolicy represents operator-signed policy with role permissions and preferences
// This is signed by the network operator and disseminated to all nodes
type AdminPolicy struct {
	Version   int       `json:"version"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`

	// Role permissions (recommendations, not absolute commands)
	// Empty list means no specific restrictions (fail-open)
	// Valid values: "client", "relay", "exit"
	AllowedRoles []string `json:"allowed_roles,omitempty"`

	// Resource limits (hard when set, nil means no limit)
	MaxBandwidthMbps   *int `json:"max_bandwidth_mbps,omitempty"`
	MaxConcurrentFlows *int `json:"max_concurrent_flows,omitempty"`

	// Exit preferences (weighted recommendations)
	// ISO 3166-1 alpha-2 country codes (e.g., "DE", "NL", "US")
	PreferredExitRegions []string `json:"preferred_exit_regions,omitempty"`
	AvoidExitRegions     []string `json:"avoid_exit_regions,omitempty"`

	// Internal exits (exits located inside censored region)
	// Default: false (do not use internal exits)
	AllowInternalExits bool `json:"allow_internal_exits"`

	// Ed25519 signature over canonical JSON encoding
	// Signature covers all fields above, computed as:
	// sig = Ed25519.Sign(adminPrivKey, CanonicalJSON(policy without signature))
	Signature []byte `json:"signature"`
}

// PolicyForSigning represents the policy data that gets signed
// This is the same as AdminPolicy but without the Signature field
type PolicyForSigning struct {
	Version                int       `json:"version"`
	IssuedAt               time.Time `json:"issued_at"`
	ExpiresAt              time.Time `json:"expires_at"`
	AllowedRoles           []string  `json:"allowed_roles,omitempty"`
	MaxBandwidthMbps       *int      `json:"max_bandwidth_mbps,omitempty"`
	MaxConcurrentFlows     *int      `json:"max_concurrent_flows,omitempty"`
	PreferredExitRegions   []string  `json:"preferred_exit_regions,omitempty"`
	AvoidExitRegions       []string  `json:"avoid_exit_regions,omitempty"`
	AllowInternalExits     bool      `json:"allow_internal_exits"`
}

var (
	ErrInvalidSignature  = errors.New("admin policy signature verification failed")
	ErrPolicyExpired     = errors.New("admin policy has expired")
	ErrPolicyNotYetValid = errors.New("admin policy not yet valid")
	ErrInvalidVersion    = errors.New("admin policy version invalid")
	ErrInvalidTimeRange  = errors.New("admin policy time range invalid (expires before issued)")
)

// NewAdminPolicy creates a new unsigned admin policy with default values
func NewAdminPolicy() *AdminPolicy {
	return &AdminPolicy{
		Version:              1,
		AllowedRoles:         []string{},
		PreferredExitRegions: []string{},
		AvoidExitRegions:     []string{},
		AllowInternalExits:   false,
	}
}

// SerializeForSigning returns canonical JSON encoding for signature computation
// This is the deterministic serialization that both signer and verifier use
func (p *AdminPolicy) SerializeForSigning() ([]byte, error) {
	// Create policy struct without signature field
	forSigning := PolicyForSigning{
		Version:                p.Version,
		IssuedAt:               p.IssuedAt,
		ExpiresAt:              p.ExpiresAt,
		AllowedRoles:           p.AllowedRoles,
		MaxBandwidthMbps:       p.MaxBandwidthMbps,
		MaxConcurrentFlows:     p.MaxConcurrentFlows,
		PreferredExitRegions:   p.PreferredExitRegions,
		AvoidExitRegions:       p.AvoidExitRegions,
		AllowInternalExits:     p.AllowInternalExits,
	}

	// Canonical JSON encoding (deterministic, no extra whitespace)
	data, err := json.Marshal(forSigning)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize policy: %w", err)
	}

	return data, nil
}

// SignAdminPolicy signs the policy with the admin private key
// This is used by the admin tool to create signed policies
func SignAdminPolicy(policy *AdminPolicy, adminPrivKey ed25519.PrivateKey) error {
	if len(adminPrivKey) != ed25519.PrivateKeySize {
		return fmt.Errorf("invalid admin private key size: got %d, want %d", len(adminPrivKey), ed25519.PrivateKeySize)
	}

	// Serialize policy for signing
	data, err := policy.SerializeForSigning()
	if err != nil {
		return fmt.Errorf("failed to serialize policy: %w", err)
	}

	// Sign with Ed25519
	signature := ed25519.Sign(adminPrivKey, data)
	policy.Signature = signature

	return nil
}

// VerifyAdminPolicy verifies the signature and validates time bounds.
// Supports both Ed25519 and ECDSA-P256 signatures via algorithm-aware AdminPublicKey.
// Returns nil if policy is valid and not expired.
func VerifyAdminPolicy(policy *AdminPolicy, adminPubKey *adminkey.AdminPublicKey) error {
	if policy == nil {
		return errors.New("policy is nil")
	}

	if adminPubKey == nil {
		return errors.New("admin public key is nil")
	}

	// Validate version (must be >= 1)
	if policy.Version < 1 {
		return ErrInvalidVersion
	}

	// Validate time range
	if policy.ExpiresAt.Before(policy.IssuedAt) {
		return ErrInvalidTimeRange
	}

	// Check time validity (against current time)
	now := time.Now()
	if now.Before(policy.IssuedAt) {
		return ErrPolicyNotYetValid
	}
	if now.After(policy.ExpiresAt) {
		return ErrPolicyExpired
	}

	// Verify signature is present (ECDSA signatures are variable length, so no fixed size check)
	if len(policy.Signature) == 0 {
		return fmt.Errorf("missing signature")
	}

	// Serialize policy for verification (same canonical encoding)
	data, err := policy.SerializeForSigning()
	if err != nil {
		return fmt.Errorf("failed to serialize policy for verification: %w", err)
	}

	// Verify signature using algorithm-aware method
	if !adminPubKey.Verify(data, policy.Signature) {
		return ErrInvalidSignature
	}

	return nil
}

// IsExpired returns true if the policy has expired
func (p *AdminPolicy) IsExpired() bool {
	return time.Now().After(p.ExpiresAt)
}

// IsActive returns true if the policy is currently valid (not expired, not future)
func (p *AdminPolicy) IsActive() bool {
	now := time.Now()
	return !now.Before(p.IssuedAt) && !now.After(p.ExpiresAt)
}

// HasRoleRestrictions returns true if policy specifies allowed roles
func (p *AdminPolicy) HasRoleRestrictions() bool {
	return len(p.AllowedRoles) > 0
}

// IsRoleAllowed checks if a role is in the allowed list
// Returns true if AllowedRoles is empty (no restrictions) or role is in list
// Role parameter should be one of: "client", "relay", "exit"
func (p *AdminPolicy) IsRoleAllowed(role string) bool {
	// Empty list = no restrictions (fail-open)
	if len(p.AllowedRoles) == 0 {
		return true
	}

	// Check if role is in allowed list
	for _, allowedRole := range p.AllowedRoles {
		if allowedRole == role {
			return true
		}
	}

	return false
}

// HasBandwidthLimit returns true if policy specifies a bandwidth limit
func (p *AdminPolicy) HasBandwidthLimit() bool {
	return p.MaxBandwidthMbps != nil
}

// HasFlowLimit returns true if policy specifies a concurrent flow limit
func (p *AdminPolicy) HasFlowLimit() bool {
	return p.MaxConcurrentFlows != nil
}

// HasExitPreferences returns true if policy specifies any exit preferences
func (p *AdminPolicy) HasExitPreferences() bool {
	return len(p.PreferredExitRegions) > 0 || len(p.AvoidExitRegions) > 0
}

// IsExitRegionPreferred returns true if the region is in the preferred list
func (p *AdminPolicy) IsExitRegionPreferred(region string) bool {
	for _, preferred := range p.PreferredExitRegions {
		if preferred == region {
			return true
		}
	}
	return false
}

// IsExitRegionAvoided returns true if the region is in the avoid list
func (p *AdminPolicy) IsExitRegionAvoided(region string) bool {
	for _, avoided := range p.AvoidExitRegions {
		if avoided == region {
			return true
		}
	}
	return false
}
