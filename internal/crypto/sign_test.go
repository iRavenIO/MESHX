package crypto

import (
	"crypto/ed25519"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignAndVerify(t *testing.T) {
	key, err := GenerateIdentityKey()
	require.NoError(t, err)

	message := []byte("test message")

	// Sign the message
	signature, err := Sign(key.PrivateKey, message)
	require.NoError(t, err)
	assert.Len(t, signature, ed25519.SignatureSize)

	// Verify the signature
	valid := Verify(key.PublicKey, message, signature)
	assert.True(t, valid)

	// Verify fails with wrong message
	wrongMessage := []byte("wrong message")
	valid = Verify(key.PublicKey, wrongMessage, signature)
	assert.False(t, valid)

	// Verify fails with wrong public key
	key2, err := GenerateIdentityKey()
	require.NoError(t, err)
	valid = Verify(key2.PublicKey, message, signature)
	assert.False(t, valid)

	// Verify fails with corrupted signature
	corruptedSig := make([]byte, len(signature))
	copy(corruptedSig, signature)
	corruptedSig[0] ^= 0xFF
	valid = Verify(key.PublicKey, message, corruptedSig)
	assert.False(t, valid)
}

func TestSignWithInvalidKey(t *testing.T) {
	invalidKey := ed25519.PrivateKey([]byte("too short"))
	message := []byte("test message")

	_, err := Sign(invalidKey, message)
	assert.Error(t, err)
}

func TestVerifyWithInvalidKey(t *testing.T) {
	key, err := GenerateIdentityKey()
	require.NoError(t, err)

	message := []byte("test message")
	signature, err := Sign(key.PrivateKey, message)
	require.NoError(t, err)

	// Invalid public key
	invalidPubKey := ed25519.PublicKey([]byte("too short"))
	valid := Verify(invalidPubKey, message, signature)
	assert.False(t, valid)

	// Invalid signature length
	invalidSig := []byte("too short")
	valid = Verify(key.PublicKey, message, invalidSig)
	assert.False(t, valid)
}

func TestSignWithIdentity(t *testing.T) {
	key, err := GenerateIdentityKey()
	require.NoError(t, err)

	message := []byte("test message")

	signature, err := SignWithIdentity(key, message)
	require.NoError(t, err)
	assert.Len(t, signature, ed25519.SignatureSize)

	valid := VerifyWithIdentity(key, message, signature)
	assert.True(t, valid)
}

func TestVerifyWithIdentity(t *testing.T) {
	key, err := GenerateIdentityKey()
	require.NoError(t, err)

	message := []byte("test message")
	signature, err := SignWithIdentity(key, message)
	require.NoError(t, err)

	// Verify with correct key
	valid := VerifyWithIdentity(key, message, signature)
	assert.True(t, valid)

	// Verify fails with different message
	wrongMessage := []byte("wrong message")
	valid = VerifyWithIdentity(key, wrongMessage, signature)
	assert.False(t, valid)

	// Verify fails with different key
	key2, err := GenerateIdentityKey()
	require.NoError(t, err)
	valid = VerifyWithIdentity(key2, message, signature)
	assert.False(t, valid)
}

func TestSignatureConsistency(t *testing.T) {
	key, err := GenerateIdentityKey()
	require.NoError(t, err)

	message := []byte("test message")

	// Sign the same message multiple times
	sig1, err := Sign(key.PrivateKey, message)
	require.NoError(t, err)

	sig2, err := Sign(key.PrivateKey, message)
	require.NoError(t, err)

	// Ed25519 signatures should be deterministic
	assert.Equal(t, sig1, sig2)
}
