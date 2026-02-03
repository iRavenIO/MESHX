package activation

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/admin"
)

// Key rotation errors.
var (
	ErrMissingOldKey       = errors.New("old signer public key is required")
	ErrMissingNewKey       = errors.New("new signer public key is required")
	ErrMissingRotateOp     = errors.New("operator is required for key rotation")
	ErrMissingRotateReason = errors.New("rationale is required for key rotation")
	ErrOldKeyTooShort      = errors.New("old key must be a valid Ed25519 public key (32 bytes hex-encoded)")
	ErrNewKeyTooShort      = errors.New("new key must be a valid Ed25519 public key (32 bytes hex-encoded)")
	ErrSameKey             = errors.New("old and new keys must be different")
	ErrGracePeriodInvalid  = errors.New("grace period must be positive")

	ErrMissingOldSignature   = errors.New("dual-signature bridge requires old key signature")
	ErrMissingNewSignature   = errors.New("dual-signature bridge requires new key signature")
	ErrOldSignatureInvalid   = errors.New("old key signature verification failed")
	ErrNewSignatureInvalid   = errors.New("new key signature verification failed")
	ErrBridgeExpired         = errors.New("rotation bridge artifact has expired")
	ErrRotationUntrusted     = errors.New("rotation old key is not in the current trusted set")
	ErrNewKeyAlreadyTrusted  = errors.New("new key is already in the trusted set (rotation unnecessary)")
)

// KeyRotationIntent represents an admin key rotation request.
// This is a Phase 10 intent that implements Phase 9's ActionIntent interface
// via COMPOSITION — no modification to admin/ code.
//
// Key rotation is the ONLY way to change the trust anchor.
// It requires dual-signature verification: the old key signs to authorize
// the transition, the new key signs to prove possession.
type KeyRotationIntent struct {
	OldKeyHex   string        `json:"old_key_hex"`
	NewKeyHex   string        `json:"new_key_hex"`
	OperatorID  string        `json:"operator"`
	Rationale   string        `json:"rationale"`
	GracePeriod time.Duration `json:"grace_period_ns"` // How long old key remains valid after rotation
	RequestedAt time.Time     `json:"requested_at"`
}

// ActionType implements admin.ActionIntent.
func (i *KeyRotationIntent) ActionType() string { return "KEY_ROTATION" }

// Operator implements admin.ActionIntent.
func (i *KeyRotationIntent) Operator() string { return i.OperatorID }

// Validate implements admin.ActionIntent.
// All fields are checked BEFORE any cryptographic or hardware operations.
func (i *KeyRotationIntent) Validate() error {
	if i.OldKeyHex == "" {
		return ErrMissingOldKey
	}
	if i.NewKeyHex == "" {
		return ErrMissingNewKey
	}
	if i.OperatorID == "" {
		return ErrMissingRotateOp
	}
	if i.Rationale == "" {
		return ErrMissingRotateReason
	}

	// Validate key lengths (Ed25519 public key = 32 bytes = 64 hex chars)
	oldBytes, err := hex.DecodeString(i.OldKeyHex)
	if err != nil || len(oldBytes) != ed25519.PublicKeySize {
		return ErrOldKeyTooShort
	}
	newBytes, err := hex.DecodeString(i.NewKeyHex)
	if err != nil || len(newBytes) != ed25519.PublicKeySize {
		return ErrNewKeyTooShort
	}

	// Old and new must be different keys
	if i.OldKeyHex == i.NewKeyHex {
		return ErrSameKey
	}

	// Grace period must be positive
	if i.GracePeriod <= 0 {
		return ErrGracePeriodInvalid
	}

	return nil
}

// Summary implements admin.ActionIntent.
func (i *KeyRotationIntent) Summary() string {
	return fmt.Sprintf("Rotate admin key: old=%s... new=%s... grace=%s operator=%s",
		truncateStr(i.OldKeyHex, 16),
		truncateStr(i.NewKeyHex, 16),
		i.GracePeriod.Round(time.Second),
		i.OperatorID)
}

// DualSignatureBridge is the artifact structure for key rotation.
// It embeds the signed artifact from the ActionPipeline (signed by old key)
// and adds a second signature from the new key to prove possession.
//
// Verification requires BOTH signatures to be valid:
//   - OldKeySignature: proves the old key holder authorized the rotation
//   - NewKeySignature: proves the new key holder is present and controls the key
//
// Both signatures are over the same IntentHash for binding.
type DualSignatureBridge struct {
	// Base artifact (signed by old key via ActionPipeline)
	Base *admin.SignedArtifact `json:"base_artifact"`

	// Second signature from the new key (over the same IntentHash)
	NewKeySignature string `json:"new_key_signature"` // hex-encoded Ed25519 signature
	NewKeyPub       string `json:"new_key_public"`    // hex-encoded Ed25519 public key

	// Rotation metadata
	GracePeriodNS int64     `json:"grace_period_ns"`
	CreatedAt     time.Time `json:"created_at"`
	OperatorID    string    `json:"operator"`
}

// SignWithNewKey adds the new key's signature to create a complete dual-signature bridge.
// The new key signs the same IntentHash as the base artifact.
// This proves the new key holder is present and authorized the transition.
func SignWithNewKey(base *admin.SignedArtifact, newPriv ed25519.PrivateKey, gracePeriod time.Duration, operator string) (*DualSignatureBridge, error) {
	if base == nil {
		return nil, fmt.Errorf("base artifact is nil")
	}

	// Decode IntentHash to bytes for signing
	hashBytes, err := hex.DecodeString(base.IntentHash)
	if err != nil {
		return nil, fmt.Errorf("invalid intent hash in base artifact: %w", err)
	}

	// New key signs the same hash
	newSig := ed25519.Sign(newPriv, hashBytes)
	newPub := newPriv.Public().(ed25519.PublicKey)

	return &DualSignatureBridge{
		Base:            base,
		NewKeySignature: hex.EncodeToString(newSig),
		NewKeyPub:       hex.EncodeToString(newPub),
		GracePeriodNS:   gracePeriod.Nanoseconds(),
		CreatedAt:       time.Now(),
		OperatorID:      operator,
	}, nil
}

// VerifyDualSignatureBridge validates both signatures on a rotation bridge.
// Returns nil only if:
//  1. Base artifact is structurally valid (non-nil, required fields)
//  2. Base artifact hash matches payload (tamper check)
//  3. Base artifact signature is valid for declared old key
//  4. Old key is in the current trusted set
//  5. New key signature is valid for the declared new key
//  6. Bridge has not expired (CreatedAt + GracePeriod > now)
//
// All stages are checked sequentially. First failure is returned.
func VerifyDualSignatureBridge(bridge *DualSignatureBridge, trustedSet *TrustedSignerSet) error {
	if bridge == nil {
		return fmt.Errorf("bridge artifact is nil")
	}
	if bridge.Base == nil {
		return fmt.Errorf("bridge base artifact is nil")
	}

	// Stage 1-3: Verify the base artifact (old key signature)
	if err := admin.VerifyArtifact(bridge.Base, nil); err != nil {
		return fmt.Errorf("%w: %v", ErrOldSignatureInvalid, err)
	}

	// Stage 4: Old key must be trusted
	if !trustedSet.Contains(bridge.Base.SignerPub) {
		return ErrRotationUntrusted
	}

	// Stage 5: Verify new key signature over the same IntentHash
	if bridge.NewKeySignature == "" {
		return ErrMissingNewSignature
	}

	newSigBytes, err := hex.DecodeString(bridge.NewKeySignature)
	if err != nil {
		return fmt.Errorf("invalid new key signature encoding: %w", err)
	}

	newPubBytes, err := hex.DecodeString(bridge.NewKeyPub)
	if err != nil {
		return fmt.Errorf("invalid new key public key encoding: %w", err)
	}

	hashBytes, err := hex.DecodeString(bridge.Base.IntentHash)
	if err != nil {
		return fmt.Errorf("invalid intent hash in base artifact: %w", err)
	}

	// Detect algorithm by key size and verify
	var newAdminKey *core.AdminPublicKey
	switch len(newPubBytes) {
	case 32: // Ed25519
		newAdminKey, err = core.NewAdminPublicKey(newPubBytes, core.KeyAlgorithmEd25519)
	case 65: // ECDSA-P256 (uncompressed with 0x04 prefix)
		newAdminKey, err = core.NewAdminPublicKey(newPubBytes, core.KeyAlgorithmECDSA_P256)
	default:
		return fmt.Errorf("invalid new public key size: %d bytes (expected 32 for Ed25519 or 65 for ECDSA-P256)", len(newPubBytes))
	}
	if err != nil {
		return fmt.Errorf("invalid new public key: %w", err)
	}

	if !newAdminKey.Verify(hashBytes, newSigBytes) {
		return ErrNewSignatureInvalid
	}

	// Stage 6: Check bridge expiry
	if bridge.GracePeriodNS > 0 {
		expiresAt := bridge.CreatedAt.Add(time.Duration(bridge.GracePeriodNS))
		if time.Now().After(expiresAt) {
			return ErrBridgeExpired
		}
	}

	return nil
}

// ApplyRotation transitions the trust anchor from old key to new key.
// This is the ONLY function that modifies the TrustedSignerSet.
// It requires a fully verified DualSignatureBridge.
//
// After rotation:
//   - New key is added to the trusted set
//   - Old key remains in the trusted set for the grace period duration
//   - A RotationRecord is returned for audit purposes
//
// The caller is responsible for removing the old key after the grace period.
// No background goroutine removes keys automatically.
type RotationRecord struct {
	OldKeyHex       string    `json:"old_key_hex"`
	NewKeyHex       string    `json:"new_key_hex"`
	RotatedAt       time.Time `json:"rotated_at"`
	OperatorID      string    `json:"operator"`
	GracePeriodNS   int64     `json:"grace_period_ns"`
	OldKeyExpiresAt time.Time `json:"old_key_expires_at"`
}

// ApplyRotation applies a verified rotation bridge to the trusted signer set.
// The bridge MUST have been verified via VerifyDualSignatureBridge first.
// This function does NOT verify — it trusts the caller to have verified.
func ApplyRotation(bridge *DualSignatureBridge, trustedSet *TrustedSignerSet) (*RotationRecord, error) {
	if bridge == nil {
		return nil, fmt.Errorf("bridge is nil")
	}

	newPubBytes, err := hex.DecodeString(bridge.NewKeyPub)
	if err != nil {
		return nil, fmt.Errorf("invalid new key: %w", err)
	}

	// Check new key is not already trusted (rotation unnecessary)
	if trustedSet.Contains(bridge.NewKeyPub) {
		return nil, ErrNewKeyAlreadyTrusted
	}

	// Create AdminPublicKey with algorithm detection by size
	var newAdminKey *core.AdminPublicKey
	switch len(newPubBytes) {
	case 32: // Ed25519
		newAdminKey, err = core.NewAdminPublicKey(newPubBytes, core.KeyAlgorithmEd25519)
	case 65: // ECDSA-P256
		newAdminKey, err = core.NewAdminPublicKey(newPubBytes, core.KeyAlgorithmECDSA_P256)
	default:
		return nil, fmt.Errorf("invalid new key size: %d bytes (expected 32 for Ed25519 or 65 for ECDSA-P256)", len(newPubBytes))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to create admin key: %w", err)
	}

	// Add new key to trusted set
	trustedSet.Add(newAdminKey)

	gracePeriod := time.Duration(bridge.GracePeriodNS)

	return &RotationRecord{
		OldKeyHex:       bridge.Base.SignerPub,
		NewKeyHex:       bridge.NewKeyPub,
		RotatedAt:       time.Now(),
		OperatorID:      bridge.OperatorID,
		GracePeriodNS:   bridge.GracePeriodNS,
		OldKeyExpiresAt: time.Now().Add(gracePeriod),
	}, nil
}

// RemoveOldKey removes a key from the trusted set after its grace period.
// This is an explicit operator action — no automatic removal.
// The caller must verify the grace period has elapsed before calling.
func RemoveOldKey(keyHex string, trustedSet *TrustedSignerSet) error {
	if !trustedSet.Contains(keyHex) {
		return fmt.Errorf("key %s is not in the trusted set", truncateStr(keyHex, 16))
	}
	trustedSet.Remove(keyHex)
	return nil
}

// --- Helper to compute intent hash from rotation intent ---

// ComputeRotationIntentHash computes the deterministic SHA-256 hash of a
// KeyRotationIntent for use in dual-signature binding.
func ComputeRotationIntentHash(intent *KeyRotationIntent) (string, error) {
	data, err := json.Marshal(intent)
	if err != nil {
		return "", fmt.Errorf("intent serialization failed: %w", err)
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]), nil
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
