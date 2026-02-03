package controlplane

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// MembershipCertificate represents an admin-signed certificate authorizing
// a node to join the MESHX network with specific roles and capabilities.
//
// This certificate is the core security primitive for Phase 8:
// - Nodes CANNOT join without a valid certificate
// - Certificate proves admin authorization
// - Certificate is time-bounded (ExpiresAt)
// - Certificate specifies allowed roles and platform
type MembershipCertificate struct {
	Version int    `json:"version"` // Schema version, currently 1
	NodeID  string `json:"node_id"` // Unique node identifier

	// Node's Ed25519 public key (32 bytes hex-encoded)
	NodePublicKey []byte `json:"node_public_key"`

	// Roles this node is authorized to assume
	// Values: "client", "relay", "exit"
	// Node can assume any role in this list based on local config
	AllowedRoles []string `json:"allowed_roles"`

	// Platform type for this node
	// Values: "mobile", "desktop", "server"
	// Affects bandwidth caps and resource limits
	Platform string `json:"platform"`

	// Temporal validity
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`

	// Optional metadata for targeting and organization
	Region string            `json:"region,omitempty"` // e.g., "IR", "US", "DE"
	Tags   map[string]string `json:"tags,omitempty"`   // Custom key-value tags

	// Admin's Ed25519 signature over canonical encoding
	// Signs: SHA256(canonical_json(all_fields_above))
	AdminSignature []byte `json:"admin_signature"`
}

// NewMembershipCertificate creates a new unsigned certificate.
// Admin must call SignCertificate() before distributing.
func NewMembershipCertificate(nodeID string, nodePubKey ed25519.PublicKey, allowedRoles []string, platform string, issuedAt, expiresAt time.Time) *MembershipCertificate {
	return &MembershipCertificate{
		Version:       1,
		NodeID:        nodeID,
		NodePublicKey: nodePubKey,
		AllowedRoles:  allowedRoles,
		Platform:      platform,
		IssuedAt:      issuedAt,
		ExpiresAt:     expiresAt,
		Tags:          make(map[string]string),
	}
}

// SignCertificate signs the certificate with admin's private key.
// Must be called before certificate is valid.
func SignCertificate(cert *MembershipCertificate, adminPrivKey ed25519.PrivateKey) error {
	if len(adminPrivKey) != ed25519.PrivateKeySize {
		return fmt.Errorf("invalid admin private key size: %d (expected %d)", len(adminPrivKey), ed25519.PrivateKeySize)
	}

	// Compute canonical hash
	hash, err := cert.canonicalHash()
	if err != nil {
		return fmt.Errorf("failed to compute canonical hash: %w", err)
	}

	// Sign hash with admin key
	cert.AdminSignature = ed25519.Sign(adminPrivKey, hash)
	return nil
}

// VerifySignature verifies the admin signature on this certificate.
// Supports both Ed25519 and ECDSA-P256 signatures via algorithm-aware AdminPublicKey.
func (c *MembershipCertificate) VerifySignature(adminPubKey *adminkey.AdminPublicKey) error {
	if adminPubKey == nil {
		return fmt.Errorf("admin public key is nil")
	}

	if len(c.AdminSignature) == 0 {
		return fmt.Errorf("certificate not signed")
	}

	// Recompute canonical hash
	hash, err := c.canonicalHash()
	if err != nil {
		return fmt.Errorf("failed to compute canonical hash: %w", err)
	}

	// Verify signature using algorithm-aware method
	if !adminPubKey.Verify(hash, c.AdminSignature) {
		return fmt.Errorf("invalid admin signature (algorithm: %s)", adminPubKey.Algorithm())
	}

	return nil
}

// IsValid checks if the certificate is currently valid (not expired, well-formed).
func (c *MembershipCertificate) IsValid(now time.Time) error {
	// Check version
	if c.Version != 1 {
		return fmt.Errorf("unsupported certificate version: %d", c.Version)
	}

	// Check fields populated
	if c.NodeID == "" {
		return fmt.Errorf("node_id is empty")
	}

	if len(c.NodePublicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid node_public_key size: %d (expected %d)", len(c.NodePublicKey), ed25519.PublicKeySize)
	}

	if len(c.AllowedRoles) == 0 {
		return fmt.Errorf("allowed_roles is empty")
	}

	// Validate allowed roles
	validRoles := map[string]bool{"client": true, "relay": true, "exit": true}
	for _, role := range c.AllowedRoles {
		if !validRoles[role] {
			return fmt.Errorf("invalid role: %s (must be client, relay, or exit)", role)
		}
	}

	// Validate platform
	validPlatforms := map[string]bool{"mobile": true, "desktop": true, "server": true}
	if !validPlatforms[c.Platform] {
		return fmt.Errorf("invalid platform: %s (must be mobile, desktop, or server)", c.Platform)
	}

	// Check temporal validity
	if c.IssuedAt.IsZero() {
		return fmt.Errorf("issued_at is zero")
	}

	if c.ExpiresAt.IsZero() {
		return fmt.Errorf("expires_at is zero")
	}

	if c.ExpiresAt.Before(c.IssuedAt) {
		return fmt.Errorf("expires_at (%s) is before issued_at (%s)", c.ExpiresAt, c.IssuedAt)
	}

	// Check not expired
	if now.After(c.ExpiresAt) {
		return fmt.Errorf("certificate expired at %s (now: %s)", c.ExpiresAt, now)
	}

	// Check not issued in future (with 5-minute clock skew tolerance)
	if now.Add(5 * time.Minute).Before(c.IssuedAt) {
		return fmt.Errorf("certificate issued in future: %s (now: %s)", c.IssuedAt, now)
	}

	return nil
}

// AllowsRole checks if this certificate authorizes the given role.
func (c *MembershipCertificate) AllowsRole(role string) bool {
	for _, r := range c.AllowedRoles {
		if r == role {
			return true
		}
	}
	return false
}

// MatchesPublicKey checks if the certificate is for the given public key.
func (c *MembershipCertificate) MatchesPublicKey(pubKey ed25519.PublicKey) bool {
	if len(pubKey) != ed25519.PublicKeySize || len(c.NodePublicKey) != ed25519.PublicKeySize {
		return false
	}

	for i := 0; i < ed25519.PublicKeySize; i++ {
		if c.NodePublicKey[i] != pubKey[i] {
			return false
		}
	}

	return true
}

// canonicalHash computes SHA256 hash of canonical JSON representation.
// Used for signing and verification.
//
// The canonical encoding includes all fields EXCEPT AdminSignature.
func (c *MembershipCertificate) canonicalHash() ([]byte, error) {
	// Create copy without signature for hashing
	canonical := struct {
		Version       int               `json:"version"`
		NodeID        string            `json:"node_id"`
		NodePublicKey []byte            `json:"node_public_key"`
		AllowedRoles  []string          `json:"allowed_roles"`
		Platform      string            `json:"platform"`
		IssuedAt      time.Time         `json:"issued_at"`
		ExpiresAt     time.Time         `json:"expires_at"`
		Region        string            `json:"region,omitempty"`
		Tags          map[string]string `json:"tags,omitempty"`
	}{
		Version:       c.Version,
		NodeID:        c.NodeID,
		NodePublicKey: c.NodePublicKey,
		AllowedRoles:  c.AllowedRoles,
		Platform:      c.Platform,
		IssuedAt:      c.IssuedAt,
		ExpiresAt:     c.ExpiresAt,
		Region:        c.Region,
		Tags:          c.Tags,
	}

	// Marshal to JSON (deterministic due to struct field order)
	jsonBytes, err := json.Marshal(canonical)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal certificate: %w", err)
	}

	// Compute SHA256 hash
	hash := sha256.Sum256(jsonBytes)
	return hash[:], nil
}

// TimeUntilExpiry returns the duration until certificate expires.
// Returns 0 if already expired.
func (c *MembershipCertificate) TimeUntilExpiry(now time.Time) time.Duration {
	if now.After(c.ExpiresAt) {
		return 0
	}
	return c.ExpiresAt.Sub(now)
}

// Validate performs comprehensive validation of the certificate.
// This is the main entry point for certificate verification.
// Supports both Ed25519 and ECDSA-P256 admin signatures.
func (c *MembershipCertificate) Validate(adminPubKey *adminkey.AdminPublicKey, now time.Time) error {
	// Check signature first
	if err := c.VerifySignature(adminPubKey); err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}

	// Check validity
	if err := c.IsValid(now); err != nil {
		return fmt.Errorf("validity check failed: %w", err)
	}

	return nil
}
