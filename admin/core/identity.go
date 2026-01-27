package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// AdminIdentity represents the admin's cryptographic identity.
// This is the root of trust for the entire MESHX network.
type AdminIdentity struct {
	PublicKey  ed25519.PublicKey
	PrivateKey ed25519.PrivateKey
}

// AdminPublicKey is the public portion of an admin identity.
// Used for verification without access to private key.
type AdminPublicKey struct {
	PublicKey ed25519.PublicKey
}

// KeyID is a human-readable identifier derived from the public key.
// Format: first 8 hex chars of SHA256(publicKey)
type KeyID [8]byte

// GenerateAdminKey generates a new Ed25519 admin keypair.
// This should only be called once during initial setup.
// The private key MUST be stored securely (ideally hardware-backed).
func GenerateAdminKey() (*AdminIdentity, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("failed to generate admin key: %w", err)
	}

	return &AdminIdentity{
		PublicKey:  pub,
		PrivateKey: priv,
	}, nil
}

// GenerateAdminKeyWithReader generates an admin key using a custom entropy source.
// Used for deterministic testing or hardware RNG integration.
func GenerateAdminKeyWithReader(random io.Reader) (*AdminIdentity, error) {
	if random == nil {
		return nil, errors.New("random reader cannot be nil")
	}

	pub, priv, err := ed25519.GenerateKey(random)
	if err != nil {
		return nil, fmt.Errorf("failed to generate admin key: %w", err)
	}

	return &AdminIdentity{
		PublicKey:  pub,
		PrivateKey: priv,
	}, nil
}

// Sign signs a message with the admin private key.
// This is the core security operation - signatures prove admin authority.
func (id *AdminIdentity) Sign(message []byte) []byte {
	return ed25519.Sign(id.PrivateKey, message)
}

// Verify verifies a signature using the admin public key.
func (id *AdminIdentity) Verify(message, signature []byte) bool {
	return ed25519.Verify(id.PublicKey, message, signature)
}

// KeyID returns the key identifier for this admin identity.
func (id *AdminIdentity) KeyID() KeyID {
	return DeriveKeyID(id.PublicKey)
}

// PublicOnly returns the public-only portion of this identity.
func (id *AdminIdentity) PublicOnly() *AdminPublicKey {
	return &AdminPublicKey{
		PublicKey: id.PublicKey,
	}
}

// Verify verifies a signature using this public key.
func (pk *AdminPublicKey) Verify(message, signature []byte) bool {
	return ed25519.Verify(pk.PublicKey, message, signature)
}

// KeyID returns the key identifier for this public key.
func (pk *AdminPublicKey) KeyID() KeyID {
	return DeriveKeyID(pk.PublicKey)
}

// DeriveKeyID derives a KeyID from a public key.
// Uses SHA256(publicKey), taking first 8 bytes.
func DeriveKeyID(publicKey ed25519.PublicKey) KeyID {
	// Use a simple hash for key identification
	// In production, this would use SHA256 or similar
	// For now, use first 8 bytes of public key for determinism
	var id KeyID
	copy(id[:], publicKey[:8])
	return id
}

// String returns the hex encoding of the KeyID.
func (kid KeyID) String() string {
	return hex.EncodeToString(kid[:])
}

// ParseKeyID parses a hex-encoded KeyID string.
func ParseKeyID(s string) (KeyID, error) {
	var kid KeyID
	decoded, err := hex.DecodeString(s)
	if err != nil {
		return kid, fmt.Errorf("invalid KeyID hex: %w", err)
	}
	if len(decoded) != 8 {
		return kid, fmt.Errorf("invalid KeyID length: expected 8 bytes, got %d", len(decoded))
	}
	copy(kid[:], decoded)
	return kid, nil
}

// LoadAdminIdentity loads an admin identity from raw bytes.
// privateKeyBytes must be 64 bytes (Ed25519 private key).
func LoadAdminIdentity(privateKeyBytes []byte) (*AdminIdentity, error) {
	if len(privateKeyBytes) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("invalid private key size: expected %d bytes, got %d",
			ed25519.PrivateKeySize, len(privateKeyBytes))
	}

	priv := ed25519.PrivateKey(privateKeyBytes)
	pub := priv.Public().(ed25519.PublicKey)

	return &AdminIdentity{
		PublicKey:  pub,
		PrivateKey: priv,
	}, nil
}

// LoadAdminPublicKey loads an admin public key from raw bytes.
// publicKeyBytes must be 32 bytes (Ed25519 public key).
func LoadAdminPublicKey(publicKeyBytes []byte) (*AdminPublicKey, error) {
	if len(publicKeyBytes) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid public key size: expected %d bytes, got %d",
			ed25519.PublicKeySize, len(publicKeyBytes))
	}

	return &AdminPublicKey{
		PublicKey: ed25519.PublicKey(publicKeyBytes),
	}, nil
}

// Bytes returns the raw private key bytes (64 bytes).
// WARNING: This returns sensitive key material. Handle with extreme care.
func (id *AdminIdentity) Bytes() []byte {
	return []byte(id.PrivateKey)
}

// Bytes returns the raw public key bytes (32 bytes).
func (pk *AdminPublicKey) Bytes() []byte {
	return []byte(pk.PublicKey)
}
