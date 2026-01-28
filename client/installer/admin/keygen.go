package admin

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// KeyGenResult captures the outcome of admin signing key generation.
type KeyGenResult struct {
	Success      bool
	PublicKeyHex string        // Hex-encoded Ed25519 public key (32 bytes = 64 hex chars).
	Slot         PIVSlot       // Which PIV slot was used.
	GeneratedAt  time.Time     // When the key was generated.
	Error        string        // Non-empty on failure.
	AuditTrail   []KeyGenEvent // Chronological log of key generation events.
}

// KeyGenEvent captures a single step in the key generation process.
type KeyGenEvent struct {
	Step      string
	Timestamp time.Time
	Success   bool
	Detail    string
}

// KeyGenerator abstracts the actual key generation for testability.
// Production implementations generate keys directly on YubiKey PIV.
// Test implementations use in-memory Ed25519 generation.
type KeyGenerator interface {
	// GenerateOnSlot generates an Ed25519 key on the specified PIV slot.
	// Returns the public key. The private key never leaves the hardware.
	// Requires YubiKey touch for slot 9A.
	GenerateOnSlot(slot PIVSlot, requireTouch bool) (ed25519.PublicKey, error)
}

// GenerateAdminSigningKey generates the admin signing key on YubiKey PIV slot 9A.
//
// This is the trust anchor generation — the most critical operation in the system.
//
// Rules enforced:
//   - Key is generated ON the YubiKey. The seed never enters application memory.
//   - Slot 9A is the only valid target.
//   - Touch is required (slot 9A policy).
//   - If slot 9A is already occupied, generation is rejected.
//   - If YubiKey is not present, generation is NO-GO.
func GenerateAdminSigningKey(state *YubiKeyState, generator KeyGenerator) *KeyGenResult {
	result := &KeyGenResult{
		Slot: SlotSignature,
	}

	// Step 1: Validate YubiKey presence.
	result.AuditTrail = append(result.AuditTrail, KeyGenEvent{
		Step: "YUBIKEY_CHECK", Timestamp: time.Now(),
	})
	if !state.Present || !state.IsValid {
		result.Error = "YubiKey not present or invalid — NO-GO for key generation"
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = fmt.Sprintf("YubiKey detected (serial: %s)", state.SerialNumber)

	// Step 2: Verify slot 9A is not already occupied.
	result.AuditTrail = append(result.AuditTrail, KeyGenEvent{
		Step: "SLOT_CHECK", Timestamp: time.Now(),
	})
	sigSlot := state.Slots[SlotSignature]
	if sigSlot.Occupied {
		result.Error = "slot 9A is already occupied — key already exists; use rotation if replacement needed"
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = "slot 9A is available"

	// Step 3: Verify touch policy.
	result.AuditTrail = append(result.AuditTrail, KeyGenEvent{
		Step: "TOUCH_POLICY_CHECK", Timestamp: time.Now(),
	})
	if sigSlot.Touch != TouchRequired {
		result.Error = "slot 9A must have touch-required policy — configuration error"
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = "touch-required enforced"

	// Step 4: Generate key on hardware (requires touch).
	result.AuditTrail = append(result.AuditTrail, KeyGenEvent{
		Step: "KEY_GENERATION", Timestamp: time.Now(),
	})
	pubKey, err := generator.GenerateOnSlot(SlotSignature, true)
	if err != nil {
		result.Error = fmt.Sprintf("key generation failed: %v", err)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = "key generated on YubiKey (private key never left hardware)"

	// Step 5: Record success.
	result.Success = true
	result.PublicKeyHex = hex.EncodeToString(pubKey)
	result.GeneratedAt = time.Now()
	sigSlot.PublicKey = pubKey
	sigSlot.Occupied = true

	return result
}

// StubKeyGenerator is a test implementation that generates keys in memory.
// The private key IS accessible in tests (for verification), but in production
// the real KeyGenerator ensures the private key never leaves the YubiKey.
type StubKeyGenerator struct {
	GenerateError error           // If set, GenerateOnSlot returns this error.
	GeneratedKey  ed25519.PrivateKey // Set after generation (test access only).
}

// GenerateOnSlot implements KeyGenerator for testing.
func (g *StubKeyGenerator) GenerateOnSlot(slot PIVSlot, requireTouch bool) (ed25519.PublicKey, error) {
	if g.GenerateError != nil {
		return nil, g.GenerateError
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("ed25519 key generation failed: %w", err)
	}

	g.GeneratedKey = priv
	return pub, nil
}
