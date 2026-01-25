package crypto

import (
	"crypto/ed25519"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateIdentityKey(t *testing.T) {
	key, err := GenerateIdentityKey()
	require.NoError(t, err)
	require.NotNil(t, key)

	assert.Len(t, key.PublicKey, ed25519.PublicKeySize)
	assert.Len(t, key.PrivateKey, ed25519.PrivateKeySize)
}

func TestDeriveNodeID(t *testing.T) {
	key1, err := GenerateIdentityKey()
	require.NoError(t, err)

	key2, err := GenerateIdentityKey()
	require.NoError(t, err)

	// NodeID should be deterministic for the same public key
	nodeID1a := DeriveNodeID(key1.PublicKey)
	nodeID1b := DeriveNodeID(key1.PublicKey)
	assert.Equal(t, nodeID1a, nodeID1b)

	// NodeID should be different for different public keys
	nodeID2 := DeriveNodeID(key2.PublicKey)
	assert.NotEqual(t, nodeID1a, nodeID2)

	// NodeID should be 32 bytes (SHA-256 output)
	assert.Len(t, nodeID1a, 32)
}

func TestIdentityKeyNodeID(t *testing.T) {
	key, err := GenerateIdentityKey()
	require.NoError(t, err)

	nodeID := key.NodeID()
	expectedNodeID := DeriveNodeID(key.PublicKey)

	assert.Equal(t, expectedNodeID, nodeID)
}

func TestNodeIDString(t *testing.T) {
	key, err := GenerateIdentityKey()
	require.NoError(t, err)

	nodeID := key.NodeID()
	str := nodeID.String()

	// Should be hex-encoded (64 characters for 32 bytes)
	assert.Len(t, str, 64)

	// Should be able to parse back
	parsedNodeID, err := NodeIDFromString(str)
	require.NoError(t, err)
	assert.Equal(t, nodeID, parsedNodeID)
}

func TestNodeIDFromString(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{
			name:    "valid hex string",
			input:   "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			wantErr: false,
		},
		{
			name:    "invalid hex characters",
			input:   "xyz",
			wantErr: true,
		},
		{
			name:    "wrong length",
			input:   "0123456789abcdef",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NodeIDFromString(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestSaveAndLoadFromFile(t *testing.T) {
	// Create a temporary file
	tmpFile, err := os.CreateTemp("", "identity-test-*.key")
	require.NoError(t, err)
	tmpPath := tmpFile.Name()
	tmpFile.Close()
	defer os.Remove(tmpPath)

	// Generate and save a key
	key, err := GenerateIdentityKey()
	require.NoError(t, err)

	err = key.SaveToFile(tmpPath)
	require.NoError(t, err)

	// Load the key
	loadedKey, err := LoadFromFile(tmpPath)
	require.NoError(t, err)

	// Verify the keys match
	assert.Equal(t, key.PublicKey, loadedKey.PublicKey)
	assert.Equal(t, key.PrivateKey, loadedKey.PrivateKey)
	assert.Equal(t, key.NodeID(), loadedKey.NodeID())
}

func TestLoadFromFileErrors(t *testing.T) {
	// Non-existent file
	_, err := LoadFromFile("/nonexistent/path/to/key.key")
	assert.Error(t, err)

	// Invalid key size
	tmpFile, err := os.CreateTemp("", "identity-test-*.key")
	require.NoError(t, err)
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	// Write invalid data
	err = os.WriteFile(tmpPath, []byte("invalid"), 0600)
	require.NoError(t, err)

	_, err = LoadFromFile(tmpPath)
	assert.Error(t, err)
}

func TestGenerateNonce(t *testing.T) {
	sizes := []int{16, 24, 32}

	for _, size := range sizes {
		t.Run("size", func(t *testing.T) {
			nonce, err := GenerateNonce(size)
			require.NoError(t, err)
			assert.Len(t, nonce, size)

			// Generate another nonce and ensure they're different
			nonce2, err := GenerateNonce(size)
			require.NoError(t, err)
			assert.NotEqual(t, nonce, nonce2)
		})
	}
}
