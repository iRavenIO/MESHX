package core

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
)

// KeyAlgorithm identifies the cryptographic algorithm used for admin keys.
type KeyAlgorithm uint8

const (
	KeyAlgorithmUnknown KeyAlgorithm = iota
	KeyAlgorithmEd25519
	KeyAlgorithmECDSA_P256
)

// String returns the human-readable name of the algorithm.
func (ka KeyAlgorithm) String() string {
	switch ka {
	case KeyAlgorithmEd25519:
		return "Ed25519"
	case KeyAlgorithmECDSA_P256:
		return "ECDSA-P256"
	default:
		return "Unknown"
	}
}

// ParseKeyAlgorithm parses a string into a KeyAlgorithm.
func ParseKeyAlgorithm(s string) (KeyAlgorithm, error) {
	switch s {
	case "Ed25519":
		return KeyAlgorithmEd25519, nil
	case "ECDSA-P256":
		return KeyAlgorithmECDSA_P256, nil
	default:
		return KeyAlgorithmUnknown, fmt.Errorf("unknown key algorithm: %s", s)
	}
}

// AdminIdentity represents the admin's cryptographic identity.
// This is the root of trust for the entire MESHX network.
type AdminIdentity struct {
	PublicKey  ed25519.PublicKey
	PrivateKey ed25519.PrivateKey
}

// AdminPublicKey is the public portion of an admin identity.
// Used for verification without access to private key.
// Supports both Ed25519 and ECDSA-P256 algorithms.
type AdminPublicKey struct {
	publicKeyBytes []byte       // Raw public key bytes
	algorithm      KeyAlgorithm // Algorithm used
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
		publicKeyBytes: []byte(id.PublicKey),
		algorithm:      KeyAlgorithmEd25519,
	}
}

// Verify verifies a signature using this public key.
// Supports both Ed25519 and ECDSA-P256 signatures.
func (pk *AdminPublicKey) Verify(message, signature []byte) bool {
	switch pk.algorithm {
	case KeyAlgorithmEd25519:
		if len(pk.publicKeyBytes) != ed25519.PublicKeySize {
			return false
		}
		return ed25519.Verify(ed25519.PublicKey(pk.publicKeyBytes), message, signature)

	case KeyAlgorithmECDSA_P256:
		// Parse uncompressed EC point (65 bytes: 0x04 || X || Y)
		if len(pk.publicKeyBytes) != 65 || pk.publicKeyBytes[0] != 0x04 {
			return false
		}

		x := new(big.Int).SetBytes(pk.publicKeyBytes[1:33])
		y := new(big.Int).SetBytes(pk.publicKeyBytes[33:65])

		ecdsaPub := &ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     x,
			Y:     y,
		}

		// Hash the message with SHA-256 (ECDSA signs the hash)
		hash := sha256.Sum256(message)

		// Parse ASN.1 DER signature (YubiKey format)
		var sig struct{ R, S *big.Int }
		if _, err := asn1.Unmarshal(signature, &sig); err != nil {
			return false
		}

		return ecdsa.Verify(ecdsaPub, hash[:], sig.R, sig.S)

	default:
		return false
	}
}

// KeyID returns the key identifier for this public key.
func (pk *AdminPublicKey) KeyID() KeyID {
	return DeriveKeyIDFromBytes(pk.publicKeyBytes)
}

// Algorithm returns the key algorithm.
func (pk *AdminPublicKey) Algorithm() KeyAlgorithm {
	return pk.algorithm
}

// DeriveKeyID derives a KeyID from an Ed25519 public key (legacy support).
// Uses first 8 bytes of public key.
func DeriveKeyID(publicKey ed25519.PublicKey) KeyID {
	return DeriveKeyIDFromBytes([]byte(publicKey))
}

// DeriveKeyIDFromBytes derives a KeyID from raw public key bytes.
// Uses SHA256(publicKey), taking first 8 bytes.
func DeriveKeyIDFromBytes(publicKeyBytes []byte) KeyID {
	// Use SHA256 hash for key identification
	hash := sha256.Sum256(publicKeyBytes)
	var id KeyID
	copy(id[:], hash[:8])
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
// Deprecated: Use NewAdminPublicKey with explicit algorithm.
func LoadAdminPublicKey(publicKeyBytes []byte) (*AdminPublicKey, error) {
	if len(publicKeyBytes) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid public key size: expected %d bytes, got %d",
			ed25519.PublicKeySize, len(publicKeyBytes))
	}

	return &AdminPublicKey{
		publicKeyBytes: publicKeyBytes,
		algorithm:      KeyAlgorithmEd25519,
	}, nil
}

// NewAdminPublicKey creates an AdminPublicKey from raw bytes with explicit algorithm.
// For Ed25519: publicKeyBytes must be 32 bytes.
// For ECDSA-P256: publicKeyBytes must be 65 bytes (uncompressed point: 0x04 || X || Y).
func NewAdminPublicKey(publicKeyBytes []byte, algorithm KeyAlgorithm) (*AdminPublicKey, error) {
	switch algorithm {
	case KeyAlgorithmEd25519:
		if len(publicKeyBytes) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("invalid Ed25519 public key size: expected %d bytes, got %d",
				ed25519.PublicKeySize, len(publicKeyBytes))
		}
	case KeyAlgorithmECDSA_P256:
		if len(publicKeyBytes) != 65 {
			return nil, fmt.Errorf("invalid ECDSA-P256 public key size: expected 65 bytes (uncompressed), got %d",
				len(publicKeyBytes))
		}
		if publicKeyBytes[0] != 0x04 {
			return nil, fmt.Errorf("invalid ECDSA-P256 public key format: expected uncompressed point (0x04 prefix)")
		}
	default:
		return nil, fmt.Errorf("unsupported key algorithm: %v", algorithm)
	}

	// Make a copy of the bytes
	keyBytes := make([]byte, len(publicKeyBytes))
	copy(keyBytes, publicKeyBytes)

	return &AdminPublicKey{
		publicKeyBytes: keyBytes,
		algorithm:      algorithm,
	}, nil
}

// Bytes returns the raw private key bytes (64 bytes).
// WARNING: This returns sensitive key material. Handle with extreme care.
func (id *AdminIdentity) Bytes() []byte {
	return []byte(id.PrivateKey)
}

// Bytes returns the raw public key bytes.
// For Ed25519: 32 bytes.
// For ECDSA-P256: 65 bytes (uncompressed point).
func (pk *AdminPublicKey) Bytes() []byte {
	return pk.publicKeyBytes
}
