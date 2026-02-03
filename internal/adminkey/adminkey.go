// Package adminkey provides algorithm-aware admin public key verification.
// This package has no dependencies on higher-level packages (core/, admin/)
// to avoid import cycles.
package adminkey

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/hex"
	"fmt"
	"math/big"
)

// KeyAlgorithm identifies the cryptographic algorithm used for an admin key.
type KeyAlgorithm string

const (
	KeyAlgorithmEd25519    KeyAlgorithm = "Ed25519"
	KeyAlgorithmECDSA_P256 KeyAlgorithm = "ECDSA-P256"
)

// AdminPublicKey wraps a public key with algorithm awareness.
// Supports Ed25519 (32 bytes) and ECDSA-P256 (65 bytes uncompressed).
type AdminPublicKey struct {
	algorithm KeyAlgorithm
	raw       []byte
	keyID     string
}

// NewAdminPublicKey creates an AdminPublicKey from raw bytes.
// keyBytes must be 32 bytes for Ed25519 or 65 bytes for ECDSA-P256.
func NewAdminPublicKey(keyBytes []byte, algorithm KeyAlgorithm) (*AdminPublicKey, error) {
	switch algorithm {
	case KeyAlgorithmEd25519:
		if len(keyBytes) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("Ed25519 key must be %d bytes, got %d", ed25519.PublicKeySize, len(keyBytes))
		}
	case KeyAlgorithmECDSA_P256:
		if len(keyBytes) != 65 {
			return nil, fmt.Errorf("ECDSA-P256 uncompressed key must be 65 bytes, got %d", len(keyBytes))
		}
		if keyBytes[0] != 0x04 {
			return nil, fmt.Errorf("ECDSA-P256 key must have 0x04 prefix for uncompressed format")
		}
	default:
		return nil, fmt.Errorf("unsupported algorithm: %s", algorithm)
	}

	// Compute key ID (first 8 bytes of SHA256 hash, hex-encoded)
	hash := sha256.Sum256(keyBytes)
	keyID := hex.EncodeToString(hash[:8])

	return &AdminPublicKey{
		algorithm: algorithm,
		raw:       append([]byte{}, keyBytes...), // Copy to prevent mutation
		keyID:     keyID,
	}, nil
}

// NewAdminPublicKeyFromBytes creates an AdminPublicKey by detecting algorithm from key size.
// 32 bytes = Ed25519, 65 bytes = ECDSA-P256.
func NewAdminPublicKeyFromBytes(keyBytes []byte) (*AdminPublicKey, error) {
	switch len(keyBytes) {
	case 32:
		return NewAdminPublicKey(keyBytes, KeyAlgorithmEd25519)
	case 65:
		return NewAdminPublicKey(keyBytes, KeyAlgorithmECDSA_P256)
	default:
		return nil, fmt.Errorf("invalid admin public key size: %d bytes (expected 32 for Ed25519 or 65 for ECDSA-P256)", len(keyBytes))
	}
}

// Algorithm returns the cryptographic algorithm.
func (k *AdminPublicKey) Algorithm() KeyAlgorithm {
	return k.algorithm
}

// Bytes returns the raw public key bytes.
func (k *AdminPublicKey) Bytes() []byte {
	return append([]byte{}, k.raw...) // Return copy
}

// KeyID returns a short identifier for the key (first 8 bytes of SHA256, hex).
func (k *AdminPublicKey) KeyID() string {
	return k.keyID
}

// Verify checks if signature is valid for message using this public key.
// Handles both Ed25519 and ECDSA-P256 algorithms.
func (k *AdminPublicKey) Verify(message, signature []byte) bool {
	switch k.algorithm {
	case KeyAlgorithmEd25519:
		return ed25519.Verify(k.raw, message, signature)

	case KeyAlgorithmECDSA_P256:
		// Parse uncompressed point
		x := new(big.Int).SetBytes(k.raw[1:33])
		y := new(big.Int).SetBytes(k.raw[33:65])
		pubKey := &ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     x,
			Y:     y,
		}

		// Parse ASN.1 DER signature
		var sig struct {
			R, S *big.Int
		}
		if _, err := asn1.Unmarshal(signature, &sig); err != nil {
			return false
		}

		// ECDSA signs the hash of the data
		digest := sha256.Sum256(message)
		return ecdsa.Verify(pubKey, digest[:], sig.R, sig.S)

	default:
		return false
	}
}

// VerifyAdminSignature verifies a signature using algorithm detection.
// This is a convenience function that creates an AdminPublicKey and verifies in one step.
func VerifyAdminSignature(pubKeyBytes, message, signature []byte) error {
	key, err := NewAdminPublicKeyFromBytes(pubKeyBytes)
	if err != nil {
		return err
	}
	if !key.Verify(message, signature) {
		return fmt.Errorf("signature verification failed (algorithm: %s)", key.Algorithm())
	}
	return nil
}
