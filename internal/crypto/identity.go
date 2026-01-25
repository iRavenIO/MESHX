package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

// NodeID is a unique identifier for a node, derived from its public key
type NodeID [32]byte

// String returns the hex-encoded string representation of the NodeID
func (n NodeID) String() string {
	return hex.EncodeToString(n[:])
}

// NodeIDFromString parses a hex-encoded NodeID string
func NodeIDFromString(s string) (NodeID, error) {
	var nodeID NodeID
	bytes, err := hex.DecodeString(s)
	if err != nil {
		return nodeID, err
	}
	if len(bytes) != 32 {
		return nodeID, errors.New("invalid NodeID length")
	}
	copy(nodeID[:], bytes)
	return nodeID, nil
}

// IdentityKey represents an Ed25519 identity key pair
type IdentityKey struct {
	PublicKey  ed25519.PublicKey
	PrivateKey ed25519.PrivateKey
}

// GenerateIdentityKey generates a new Ed25519 identity key pair
func GenerateIdentityKey() (*IdentityKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}

	return &IdentityKey{
		PublicKey:  pub,
		PrivateKey: priv,
	}, nil
}

// DeriveNodeID derives a NodeID from a public key using SHA-256
func DeriveNodeID(pub ed25519.PublicKey) NodeID {
	hash := sha256.Sum256(pub)
	return NodeID(hash)
}

// NodeID returns the NodeID for this identity key
func (ik *IdentityKey) NodeID() NodeID {
	return DeriveNodeID(ik.PublicKey)
}

// SaveToFile saves the private key to a file
func (ik *IdentityKey) SaveToFile(path string) error {
	return os.WriteFile(path, ik.PrivateKey, 0600)
}

// LoadFromFile loads a private key from a file
func LoadFromFile(path string) (*IdentityKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	if len(data) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid private key size")
	}

	priv := ed25519.PrivateKey(data)
	pub := priv.Public().(ed25519.PublicKey)

	return &IdentityKey{
		PublicKey:  pub,
		PrivateKey: priv,
	}, nil
}

// GenerateNonce generates a random nonce of the specified size
func GenerateNonce(size int) ([]byte, error) {
	nonce := make([]byte, size)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return nonce, nil
}
