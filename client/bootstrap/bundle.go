package bootstrap

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
)

// EnrollmentBundle represents an admin-issued identity package for a new client.
// Bundle format matches PHASE_9_ARCHITECTURE.md specification.
type EnrollmentBundle struct {
	Version  int               `json:"version"`
	Identity IdentityPayload   `json:"identity"`
	Seeds    []string          `json:"seeds"`    // Initial seed endpoints
	AdminSig string            `json:"admin_signature"`
	Metadata BundleMetadata    `json:"metadata"` // Not signed, for operator use only
}

// IdentityPayload contains the client's cryptographic identity.
// This portion is covered by admin signature.
type IdentityPayload struct {
	NodeID                string `json:"node_id"`
	Certificate           string `json:"certificate"`            // PEM-encoded MembershipCertificate
	PrivateKeyEncrypted   string `json:"private_key_encrypted"`  // Base64-encoded AES-256-GCM ciphertext
	EncryptionSalt        string `json:"encryption_salt"`        // Base64-encoded salt for PBKDF2
	EncryptionIterations  int    `json:"encryption_iterations"`  // PBKDF2 iteration count (default: 100000)
}

// BundleMetadata contains operator-facing metadata (not cryptographically protected).
type BundleMetadata struct {
	IssuedAt    time.Time `json:"issued_at"`
	IssuedBy    string    `json:"issued_by"`     // Admin identifier (for audit)
	Description string    `json:"description"`   // Human-readable description
	ExpiresAt   time.Time `json:"expires_at"`    // Bundle expiry (not cert expiry)
}

// Errors
var (
	ErrInvalidBundleFormat    = errors.New("invalid enrollment bundle format")
	ErrInvalidSignature       = errors.New("invalid admin signature")
	ErrBundleExpired          = errors.New("enrollment bundle expired")
	ErrUnsupportedVersion     = errors.New("unsupported bundle version")
	ErrMissingNodeID          = errors.New("missing node_id in bundle")
	ErrMissingCertificate     = errors.New("missing certificate in bundle")
	ErrMissingEncryptedKey    = errors.New("missing encrypted private key in bundle")
	ErrMissingSalt            = errors.New("missing encryption salt in bundle")
	ErrInvalidIterationCount  = errors.New("invalid iteration count (must be >= 10000)")
	ErrNoSeeds                = errors.New("bundle contains no seed endpoints")
)

// ParseBundle reads and validates the structure of an enrollment bundle.
// Does NOT verify signature or decrypt keys — those are separate steps.
func ParseBundle(bundlePath string) (*EnrollmentBundle, error) {
	data, err := os.ReadFile(bundlePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read bundle: %w", err)
	}

	var bundle EnrollmentBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidBundleFormat, err)
	}

	// Validate bundle structure
	if err := validateBundleStructure(&bundle); err != nil {
		return nil, err
	}

	return &bundle, nil
}

// validateBundleStructure performs structural validation (no crypto).
func validateBundleStructure(bundle *EnrollmentBundle) error {
	// Version check
	if bundle.Version != 1 {
		return fmt.Errorf("%w: got %d, expected 1", ErrUnsupportedVersion, bundle.Version)
	}

	// Identity payload validation
	if bundle.Identity.NodeID == "" {
		return ErrMissingNodeID
	}
	if bundle.Identity.Certificate == "" {
		return ErrMissingCertificate
	}
	if bundle.Identity.PrivateKeyEncrypted == "" {
		return ErrMissingEncryptedKey
	}
	if bundle.Identity.EncryptionSalt == "" {
		return ErrMissingSalt
	}
	if bundle.Identity.EncryptionIterations < 10000 {
		return fmt.Errorf("%w: got %d", ErrInvalidIterationCount, bundle.Identity.EncryptionIterations)
	}

	// Seeds validation
	if len(bundle.Seeds) == 0 {
		return ErrNoSeeds
	}

	// Admin signature must be present
	if bundle.AdminSig == "" {
		return ErrInvalidSignature
	}

	// Bundle expiry check (if specified)
	if !bundle.Metadata.ExpiresAt.IsZero() {
		if time.Now().After(bundle.Metadata.ExpiresAt) {
			return ErrBundleExpired
		}
	}

	return nil
}

// VerifyBundleSignature verifies the admin signature over the bundle.
// Signature covers: version, identity payload, and seeds.
// Supports both Ed25519 and ECDSA-P256 signatures via the algorithm-aware AdminPublicKey.
func VerifyBundleSignature(bundle *EnrollmentBundle, adminPublicKey *core.AdminPublicKey) error {
	if adminPublicKey == nil {
		return fmt.Errorf("admin public key is nil")
	}

	// Canonical encoding for signature verification
	canonical, err := canonicalizeBundle(bundle)
	if err != nil {
		return fmt.Errorf("failed to canonicalize bundle: %w", err)
	}

	// Decode admin signature
	sigBytes, err := base64.StdEncoding.DecodeString(bundle.AdminSig)
	if err != nil {
		return fmt.Errorf("invalid admin signature encoding: %w", err)
	}

	// Verify signature using algorithm-aware method (supports Ed25519 and ECDSA-P256)
	if !adminPublicKey.Verify(canonical, sigBytes) {
		return ErrInvalidSignature
	}

	return nil
}

// canonicalizeBundle produces a deterministic byte representation for signing.
// Covers: version, identity (all fields), seeds.
// Does NOT cover: metadata (not cryptographically protected).
func canonicalizeBundle(bundle *EnrollmentBundle) ([]byte, error) {
	// Create a signing payload (deterministic JSON)
	sigPayload := struct {
		Version  int             `json:"version"`
		Identity IdentityPayload `json:"identity"`
		Seeds    []string        `json:"seeds"`
	}{
		Version:  bundle.Version,
		Identity: bundle.Identity,
		Seeds:    bundle.Seeds,
	}

	// Marshal to canonical JSON (sorted keys)
	canonical, err := json.Marshal(sigPayload)
	if err != nil {
		return nil, err
	}

	// Hash the canonical representation (prevents signature reuse across encodings)
	hash := sha256.Sum256(canonical)
	return hash[:], nil
}

// BundleOneTimeUse marks a bundle as used by renaming it.
// Prevents accidental reuse of the same bundle.
func BundleOneTimeUse(bundlePath string) error {
	usedPath := bundlePath + ".used"
	if err := os.Rename(bundlePath, usedPath); err != nil {
		return fmt.Errorf("failed to mark bundle as used: %w", err)
	}
	return nil
}
