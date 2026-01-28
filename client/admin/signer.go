package admin

import (
	"crypto/ed25519"
	"errors"
)

// Signer errors.
var (
	ErrSigningFailed = errors.New("signing operation failed")
	ErrNoSigningKey  = errors.New("no signing key available")
)

// ActionSigner provides cryptographic signing for admin action artifacts.
//
// CRITICAL: In production, the private signing key NEVER leaves the hardware.
// The signer interface abstracts the hardware boundary.
// Sign() delegates to the hardware for the actual cryptographic operation.
type ActionSigner interface {
	// Sign signs the given data hash. Returns Ed25519 signature bytes.
	Sign(dataHash []byte) ([]byte, error)
	// PublicKey returns the signer's public key (for artifact verification).
	PublicKey() ed25519.PublicKey
	// IsHardwareBacked returns true if the key resides on a hardware device.
	IsHardwareBacked() bool
}

// HardwareBackedSigner wraps a hardware security module (YubiKey PIV / FIDO2).
// The private key NEVER leaves the hardware.
type HardwareBackedSigner struct {
	pubKey ed25519.PublicKey
	// Production: holds reference to FIDO2/PIV authenticator handle
}

// NewHardwareBackedSigner creates a signer backed by a hardware key.
// pubKey is the corresponding public key (extracted from hardware at enrollment).
func NewHardwareBackedSigner(pubKey ed25519.PublicKey) *HardwareBackedSigner {
	return &HardwareBackedSigner{pubKey: pubKey}
}

func (s *HardwareBackedSigner) Sign(_ []byte) ([]byte, error) {
	// Production: delegate Sign to hardware via PIV or FIDO2 assertion.
	// The private key is never extracted — signing happens on-device.
	// This placeholder returns an error until hardware integration is complete.
	return nil, ErrSigningFailed
}

func (s *HardwareBackedSigner) PublicKey() ed25519.PublicKey { return s.pubKey }
func (s *HardwareBackedSigner) IsHardwareBacked() bool      { return true }

// TestActionSigner provides in-memory signing for test environments.
// Functionally identical to hardware signing — same Ed25519 algorithm.
// Key is in-memory only — NEVER used in production.
type TestActionSigner struct {
	privKey ed25519.PrivateKey
	pubKey  ed25519.PublicKey
}

// NewTestActionSigner generates a fresh Ed25519 keypair for testing.
func NewTestActionSigner() *TestActionSigner {
	pub, priv, _ := ed25519.GenerateKey(nil)
	return &TestActionSigner{privKey: priv, pubKey: pub}
}

// NewTestActionSignerFromKey creates a test signer from explicit key material.
// Used when tests need deterministic signing (same key = same signatures).
func NewTestActionSignerFromKey(privKey ed25519.PrivateKey) *TestActionSigner {
	return &TestActionSigner{
		privKey: privKey,
		pubKey:  privKey.Public().(ed25519.PublicKey),
	}
}

func (s *TestActionSigner) Sign(dataHash []byte) ([]byte, error) {
	if len(s.privKey) == 0 {
		return nil, ErrNoSigningKey
	}
	// Ed25519 signing is deterministic (RFC 8032):
	// same key + same message → same signature, always.
	sig := ed25519.Sign(s.privKey, dataHash)
	return sig, nil
}

func (s *TestActionSigner) PublicKey() ed25519.PublicKey { return s.pubKey }
func (s *TestActionSigner) IsHardwareBacked() bool      { return false }
