package controlplane

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func wrapAdminKey(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)
	return key
}

func TestCanonicalEncode(t *testing.T) {
	update := &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeAddNode,
		Epoch:     1000,
		NotBefore: time.Unix(1700000000, 0),
		NotAfter:  time.Unix(1800000000, 0),
		Payload:   []byte("test payload"),
	}

	// Encode once
	encoded1, err := CanonicalEncode(update)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded1)

	// Encode again - should be deterministic
	encoded2, err := CanonicalEncode(update)
	require.NoError(t, err)
	assert.Equal(t, encoded1, encoded2)

	// Different update should produce different encoding
	update2 := *update
	update2.Epoch = 1001
	encoded3, err := CanonicalEncode(&update2)
	require.NoError(t, err)
	assert.NotEqual(t, encoded1, encoded3)
}

func TestComputeUpdateID(t *testing.T) {
	update := &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeAddNode,
		Epoch:     1000,
		NotBefore: time.Unix(1700000000, 0),
		NotAfter:  time.Unix(1800000000, 0),
		Payload:   []byte("test payload"),
	}

	// Compute ID twice - should be deterministic
	id1, err := ComputeUpdateID(update)
	require.NoError(t, err)

	id2, err := ComputeUpdateID(update)
	require.NoError(t, err)
	assert.Equal(t, id1, id2)

	// Different update should have different ID
	update2 := *update
	update2.Epoch = 1001
	id3, err := ComputeUpdateID(&update2)
	require.NoError(t, err)
	assert.NotEqual(t, id1, id3)
}

func TestSignAndVerifyUpdate(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	update := &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeAddNode,
		Epoch:     1000,
		NotBefore: time.Unix(1700000000, 0),
		NotAfter:  time.Unix(1800000000, 0),
		Payload:   []byte("test payload"),
	}

	// Sign the update
	err = SignUpdate(key.PrivateKey, update)
	require.NoError(t, err)
	assert.NotEmpty(t, update.Signature)
	assert.Len(t, update.Signature, ed25519.SignatureSize)

	// Verify the signature
	err = VerifyUpdate(update, wrapAdminKey(t, key.PublicKey))
	assert.NoError(t, err)

	// Verify fails with wrong public key
	key2, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	err = VerifyUpdate(update, wrapAdminKey(t, key2.PublicKey))
	assert.Error(t, err)

	// Verify fails with modified update
	update.Epoch = 1001
	err = VerifyUpdate(update, wrapAdminKey(t, key.PublicKey))
	assert.Error(t, err)
}

func TestVerifyUpdateWithoutSignature(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	update := &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeAddNode,
		Epoch:     1000,
		NotBefore: time.Unix(1700000000, 0),
		NotAfter:  time.Unix(1800000000, 0),
		Payload:   []byte("test payload"),
	}

	// Verify without signing should fail
	err = VerifyUpdate(update, wrapAdminKey(t, key.PublicKey))
	assert.Error(t, err)
}

func TestCanonicalEncodeBatch(t *testing.T) {
	batch := &AdminBatch{
		BatchID:    "batch-001",
		EpochMin:   1000,
		EpochMax:   2000,
		MerkleRoot: []byte("merkle-root-hash"),
		Timestamp:  time.Unix(1700000000, 0),
	}

	// Encode once
	encoded1, err := CanonicalEncodeBatch(batch)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded1)

	// Encode again - should be deterministic
	encoded2, err := CanonicalEncodeBatch(batch)
	require.NoError(t, err)
	assert.Equal(t, encoded1, encoded2)
}

func TestSignAndVerifyBatch(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	batch := &AdminBatch{
		BatchID:    "batch-001",
		EpochMin:   1000,
		EpochMax:   2000,
		MerkleRoot: []byte("merkle-root-hash"),
		Timestamp:  time.Unix(1700000000, 0),
	}

	// Sign the batch
	err = SignBatch(key.PrivateKey, batch)
	require.NoError(t, err)
	assert.NotEmpty(t, batch.Signature)

	// Verify the signature
	err = VerifyBatch(batch, wrapAdminKey(t, key.PublicKey))
	assert.NoError(t, err)

	// Verify fails with wrong public key
	key2, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	err = VerifyBatch(batch, wrapAdminKey(t, key2.PublicKey))
	assert.Error(t, err)
}

func TestEncodeDecodeAddNodePayload(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	payload := &AddNodePayload{
		NodeID:      key.NodeID(),
		Role:        "relay",
		IdentityPub: key.PublicKey,
		RegionTag:   "us-east",
		ASNTag:      "AS1234",
		Metadata: map[string]string{
			"version": "1.0.0",
		},
	}

	// Encode
	encoded, err := EncodeAddNodePayload(payload)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded)

	// Decode
	decoded, err := DecodeAddNodePayload(encoded)
	require.NoError(t, err)
	assert.Equal(t, payload.NodeID, decoded.NodeID)
	assert.Equal(t, payload.Role, decoded.Role)
	assert.Equal(t, payload.IdentityPub, decoded.IdentityPub)
	assert.Equal(t, payload.RegionTag, decoded.RegionTag)
	assert.Equal(t, payload.ASNTag, decoded.ASNTag)
	assert.Equal(t, payload.Metadata, decoded.Metadata)
}

func TestEncodeDecodeRevokeNodePayload(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	payload := &RevokeNodePayload{
		NodeID: key.NodeID(),
		Reason: "compromised",
	}

	// Encode
	encoded, err := EncodeRevokeNodePayload(payload)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded)

	// Decode
	decoded, err := DecodeRevokeNodePayload(encoded)
	require.NoError(t, err)
	assert.Equal(t, payload.NodeID, decoded.NodeID)
	assert.Equal(t, payload.Reason, decoded.Reason)
}

func TestNewAddNodeUpdate(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	payload := &AddNodePayload{
		NodeID:      key.NodeID(),
		Role:        "relay",
		IdentityPub: key.PublicKey,
	}

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	update, err := NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	assert.Equal(t, uint32(ProtocolVersion), update.Proto)
	assert.Equal(t, UpdateTypeAddNode, update.Type)
	assert.Equal(t, uint64(1000), update.Epoch)
	assert.Equal(t, notBefore, update.NotBefore)
	assert.Equal(t, notAfter, update.NotAfter)
	assert.NotEmpty(t, update.Payload)

	// Decode and verify payload
	decoded, err := DecodeAddNodePayload(update.Payload)
	require.NoError(t, err)
	assert.Equal(t, payload.NodeID, decoded.NodeID)
	assert.Equal(t, payload.Role, decoded.Role)
}

func TestNewRevokeNodeUpdate(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	payload := &RevokeNodePayload{
		NodeID: key.NodeID(),
		Reason: "test revocation",
	}

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	update, err := NewRevokeNodeUpdate(1001, notBefore, notAfter, payload)
	require.NoError(t, err)
	assert.Equal(t, uint32(ProtocolVersion), update.Proto)
	assert.Equal(t, UpdateTypeRevokeNode, update.Type)
	assert.Equal(t, uint64(1001), update.Epoch)

	// Decode and verify payload
	decoded, err := DecodeRevokeNodePayload(update.Payload)
	require.NoError(t, err)
	assert.Equal(t, payload.NodeID, decoded.NodeID)
	assert.Equal(t, payload.Reason, decoded.Reason)
}

func TestAdminKeySetGetActiveKey(t *testing.T) {
	key1, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	key2, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	now := time.Now()
	future := now.Add(24 * time.Hour)

	key1Wrapped := wrapAdminKey(t, key1.PublicKey)
	key2Wrapped := wrapAdminKey(t, key2.PublicKey)

	keySet := &AdminKeySet{
		CurrentKey: key1Wrapped,
		FutureKeys: []AdminKeyRotationPayload{
			{
				NewPublicKey: key2Wrapped,
				EffectiveAt:  future,
			},
		},
	}

	// Before rotation, should return current key
	activeKey := keySet.GetActiveKey(now)
	assert.Equal(t, key1Wrapped, activeKey)

	// After rotation, should return new key
	activeKey = keySet.GetActiveKey(future.Add(1 * time.Hour))
	assert.Equal(t, key2Wrapped, activeKey)
}

func TestAdminKeySetPromoteFutureKey(t *testing.T) {
	key1, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	key2, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	now := time.Now()
	past := now.Add(-24 * time.Hour)

	key1Wrapped := wrapAdminKey(t, key1.PublicKey)
	key2Wrapped := wrapAdminKey(t, key2.PublicKey)

	keySet := &AdminKeySet{
		CurrentKey: key1Wrapped,
		FutureKeys: []AdminKeyRotationPayload{
			{
				NewPublicKey: key2Wrapped,
				EffectiveAt:  past,
			},
		},
		HistoricalKeys: []*adminkey.AdminPublicKey{},
	}

	// Promote the future key
	promoted := keySet.PromoteFutureKey(now)
	assert.True(t, promoted)
	assert.Equal(t, key2Wrapped, keySet.CurrentKey)
	assert.Len(t, keySet.FutureKeys, 0)
	assert.Len(t, keySet.HistoricalKeys, 1)
	assert.Equal(t, key1Wrapped, keySet.HistoricalKeys[0])
}

func TestAuthStateString(t *testing.T) {
	tests := []struct {
		state    AuthState
		expected string
	}{
		{AuthStateUnknown, "unknown"},
		{AuthStateAuthorized, "authorized"},
		{AuthStateRevoked, "revoked"},
		{AuthStateExpired, "expired"},
		{AuthState(999), "invalid"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.state.String())
		})
	}
}
