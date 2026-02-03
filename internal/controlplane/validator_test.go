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

func makeAdminKey(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)
	return key
}

func TestValidatorValidUpdate(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	payload := &AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	update, err := NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)

	err = SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	err = validator.ValidateUpdate(update, time.Now())
	assert.NoError(t, err)
}

func TestValidatorInvalidProtocolVersion(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	update := &AdminUpdate{
		Proto:     999, // Invalid version
		Type:      UpdateTypeAddNode,
		Epoch:     1000,
		NotBefore: time.Now(),
		NotAfter:  time.Now().Add(24 * time.Hour),
		Payload:   []byte("test"),
	}

	err = SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	err = validator.ValidateUpdate(update, time.Now())
	assert.ErrorIs(t, err, ErrInvalidProtocolVersion)
}

func TestValidatorInvalidEpoch(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	update := &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeAddNode,
		Epoch:     0, // Invalid
		NotBefore: time.Now(),
		NotAfter:  time.Now().Add(24 * time.Hour),
		Payload:   []byte("test"),
	}

	err = validator.ValidateUpdate(update, time.Now())
	assert.ErrorIs(t, err, ErrInvalidEpoch)
}

func TestValidatorInvalidTimeRange(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	update := &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeAddNode,
		Epoch:     1000,
		NotBefore: time.Now().Add(24 * time.Hour),
		NotAfter:  time.Now(), // NotAfter before NotBefore
		Payload:   []byte("test"),
	}

	err = validator.ValidateUpdate(update, time.Now())
	assert.ErrorIs(t, err, ErrInvalidTimeRange)
}

func TestValidatorEmptyPayload(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	update := &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeAddNode,
		Epoch:     1000,
		NotBefore: time.Now(),
		NotAfter:  time.Now().Add(24 * time.Hour),
		Payload:   []byte{}, // Empty
	}

	err = SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	err = validator.ValidateUpdate(update, time.Now())
	assert.ErrorIs(t, err, ErrEmptyPayload)
}

func TestValidatorInvalidRole(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	payload := &AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "invalid_role",
		IdentityPub: nodeKey.PublicKey,
	}

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	update, err := NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)

	err = SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	err = validator.ValidateUpdate(update, time.Now())
	assert.Error(t, err)
}

func TestValidatorValidBatch(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	batch := &AdminBatch{
		BatchID:    "batch-001",
		EpochMin:   1000,
		EpochMax:   2000,
		MerkleRoot: []byte("test-root"),
		Timestamp:  time.Now(),
	}

	err = SignBatch(adminKey.PrivateKey, batch)
	require.NoError(t, err)

	err = validator.ValidateBatch(batch, time.Now())
	assert.NoError(t, err)
}

func TestValidatorInvalidBatchEpochRange(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	batch := &AdminBatch{
		BatchID:    "batch-001",
		EpochMin:   2000,
		EpochMax:   1000, // Max < Min
		MerkleRoot: []byte("test-root"),
		Timestamp:  time.Now(),
	}

	err = validator.ValidateBatch(batch, time.Now())
	assert.Error(t, err)
}

func TestValidatorUpdateMaxEpoch(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	validator := NewValidator(makeAdminKey(t, adminKey.PublicKey), 1*time.Hour)

	assert.Equal(t, uint64(0), validator.GetMaxEpoch())

	validator.UpdateMaxEpoch(1000)
	assert.Equal(t, uint64(1000), validator.GetMaxEpoch())

	validator.UpdateMaxEpoch(500) // Lower value shouldn't update
	assert.Equal(t, uint64(1000), validator.GetMaxEpoch())

	validator.UpdateMaxEpoch(2000)
	assert.Equal(t, uint64(2000), validator.GetMaxEpoch())
}
