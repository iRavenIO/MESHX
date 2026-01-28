package node

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeriveSessionKey(t *testing.T) {
	// Generate two keypairs
	pub1, priv1, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	pub2, priv2, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	// Derive session keys (both directions)
	key1to2, err := DeriveSessionKey(priv1, pub2)
	require.NoError(t, err)

	key2to1, err := DeriveSessionKey(priv2, pub1)
	require.NoError(t, err)

	// Session keys should match (symmetric)
	assert.Equal(t, key1to2, key2to1)
}

func TestDeriveSessionKey_Deterministic(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	peerPub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	// Derive key multiple times
	key1, err := DeriveSessionKey(priv, peerPub)
	require.NoError(t, err)

	key2, err := DeriveSessionKey(priv, peerPub)
	require.NoError(t, err)

	// Keys should be identical (deterministic)
	assert.Equal(t, key1, key2)

	_ = pub // Avoid unused variable
}

func TestDeriveSessionKey_UniquePerPeer(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	peerPub1, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	peerPub2, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	// Derive keys for different peers
	key1, err := DeriveSessionKey(priv, peerPub1)
	require.NoError(t, err)

	key2, err := DeriveSessionKey(priv, peerPub2)
	require.NoError(t, err)

	// Keys should be different
	assert.NotEqual(t, key1, key2)

	_ = pub // Avoid unused variable
}

func TestEncryptDecryptMessage(t *testing.T) {
	// Generate session key
	pub1, priv1, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	pub2, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	sessionKey, err := DeriveSessionKey(priv1, pub2)
	require.NoError(t, err)

	// Test message
	plaintext := []byte("This is a secret message for testing encryption")

	// Encrypt
	counter := uint64(1)
	encrypted, err := EncryptMessage(sessionKey, counter, plaintext)
	require.NoError(t, err)
	require.NotNil(t, encrypted)

	assert.Equal(t, counter, encrypted.Counter)
	assert.NotEqual(t, plaintext, encrypted.Ciphertext)

	// Decrypt
	decrypted, err := DecryptMessage(sessionKey, encrypted)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted)

	_ = pub1 // Avoid unused variable
}

func TestEncryptDecryptMessage_WrongKey(t *testing.T) {
	// Generate two different session keys
	pub1, priv1, _ := ed25519.GenerateKey(rand.Reader)
	pub2, priv2, _ := ed25519.GenerateKey(rand.Reader)

	sessionKey1, err := DeriveSessionKey(priv1, pub2)
	require.NoError(t, err)

	sessionKey2, err := DeriveSessionKey(priv2, pub1)
	require.NoError(t, err)

	// Different keys (shouldn't happen in practice, but test anyway)
	pub3, _, _ := ed25519.GenerateKey(rand.Reader)
	wrongKey, _ := DeriveSessionKey(priv1, pub3)

	plaintext := []byte("Secret message")

	// Encrypt with sessionKey1
	encrypted, err := EncryptMessage(sessionKey1, 1, plaintext)
	require.NoError(t, err)

	// Decrypt with correct key (sessionKey1, same as encryption key)
	decrypted, err := DecryptMessage(sessionKey1, encrypted)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted)

	// Decrypt with wrong key (should fail)
	_, err = DecryptMessage(wrongKey, encrypted)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "decryption failed")

	_ = sessionKey2 // Avoid unused variable
}

func TestEncryptDecryptMessage_Tampering(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	peerPub, _, _ := ed25519.GenerateKey(rand.Reader)

	sessionKey, err := DeriveSessionKey(priv, peerPub)
	require.NoError(t, err)

	plaintext := []byte("Original message")

	// Encrypt
	encrypted, err := EncryptMessage(sessionKey, 1, plaintext)
	require.NoError(t, err)

	// Tamper with ciphertext
	encrypted.Ciphertext[0] ^= 0xFF

	// Decrypt (should fail due to AEAD tag verification)
	_, err = DecryptMessage(sessionKey, encrypted)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "decryption failed")

	_ = pub // Avoid unused variable
}

func TestEncryptMessage_CounterVariation(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	peerPub, _, _ := ed25519.GenerateKey(rand.Reader)

	sessionKey, err := DeriveSessionKey(priv, peerPub)
	require.NoError(t, err)

	plaintext := []byte("Same message")

	// Encrypt same plaintext with different counters
	encrypted1, err := EncryptMessage(sessionKey, 1, plaintext)
	require.NoError(t, err)

	encrypted2, err := EncryptMessage(sessionKey, 2, plaintext)
	require.NoError(t, err)

	// Nonces should be different
	assert.NotEqual(t, encrypted1.Nonce, encrypted2.Nonce)

	// Ciphertexts should be different (different nonces)
	assert.NotEqual(t, encrypted1.Ciphertext, encrypted2.Ciphertext)

	// Both should decrypt correctly
	decrypted1, err := DecryptMessage(sessionKey, encrypted1)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted1)

	decrypted2, err := DecryptMessage(sessionKey, encrypted2)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted2)

	_ = pub // Avoid unused variable
}

func TestSerializeDeserializeEncryptedMessage(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	peerPub, _, _ := ed25519.GenerateKey(rand.Reader)

	sessionKey, err := DeriveSessionKey(priv, peerPub)
	require.NoError(t, err)

	plaintext := []byte("Test message for serialization")

	// Encrypt
	original, err := EncryptMessage(sessionKey, 42, plaintext)
	require.NoError(t, err)

	// Serialize
	serialized := SerializeEncryptedMessage(original)
	assert.NotEmpty(t, serialized)

	// Deserialize
	deserialized, err := DeserializeEncryptedMessage(serialized)
	require.NoError(t, err)

	// Verify fields match
	assert.Equal(t, original.Nonce, deserialized.Nonce)
	assert.Equal(t, original.Counter, deserialized.Counter)
	assert.Equal(t, original.Ciphertext, deserialized.Ciphertext)

	// Decrypt deserialized message
	decrypted, err := DecryptMessage(sessionKey, deserialized)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted)

	_ = pub // Avoid unused variable
}

func TestDeserializeEncryptedMessage_TooShort(t *testing.T) {
	data := make([]byte, 30) // Too short (minimum 52 bytes)
	msg, err := DeserializeEncryptedMessage(data)
	assert.Error(t, err)
	assert.Nil(t, msg)
	assert.Contains(t, err.Error(), "too short")
}

func TestDeserializeEncryptedMessage_TooLarge(t *testing.T) {
	// Create message with excessive ciphertext length
	data := make([]byte, 52)

	// Set ciphertext length to 20MB (over 10MB limit)
	binary.BigEndian.PutUint32(data[32:36], 20*1024*1024)

	msg, err := DeserializeEncryptedMessage(data)
	assert.Error(t, err)
	assert.Nil(t, msg)
	assert.Contains(t, err.Error(), "too large")
}

func TestDeserializeEncryptedMessage_Truncated(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	peerPub, _, _ := ed25519.GenerateKey(rand.Reader)

	sessionKey, err := DeriveSessionKey(priv, peerPub)
	require.NoError(t, err)

	plaintext := []byte("Test message")
	encrypted, err := EncryptMessage(sessionKey, 1, plaintext)
	require.NoError(t, err)

	serialized := SerializeEncryptedMessage(encrypted)

	// Truncate serialized data
	truncated := serialized[:len(serialized)-10]

	// Deserialize (should fail)
	msg, err := DeserializeEncryptedMessage(truncated)
	assert.Error(t, err)
	assert.Nil(t, msg)
	assert.Contains(t, err.Error(), "truncated")

	_ = pub // Avoid unused variable
}

func TestRotateSessionKey(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, nil)

	// Setup initial identity and session
	nodeID := generateTestNodeID(t)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	oldKey := generateTestSessionKey(t)
	oldSession, err := guard.AdmitSession(nodeID, oldKey)
	require.NoError(t, err)
	assert.Equal(t, oldKey, oldSession.SessionKey)

	// Rotate to new key
	newKey := generateTestSessionKey(t)
	err = RotateSessionKey(guard, nodeID, newKey)
	require.NoError(t, err)

	// Verify new session uses new key
	newSession := guard.GetSession(nodeID)
	require.NotNil(t, newSession)
	assert.Equal(t, newKey, newSession.SessionKey)
	assert.NotEqual(t, oldKey, newSession.SessionKey)

	// Counters should be reset
	assert.Equal(t, uint64(0), newSession.SendCounter)
	assert.Equal(t, uint64(0), newSession.RecvCounter)
}

func TestDeriveNonce_Deterministic(t *testing.T) {
	sessionKey := generateTestSessionKey(t)
	counter := uint64(123)

	nonce1 := deriveNonce(sessionKey, counter)
	nonce2 := deriveNonce(sessionKey, counter)

	assert.Equal(t, nonce1, nonce2)
}

func TestDeriveNonce_UniquePerCounter(t *testing.T) {
	sessionKey := generateTestSessionKey(t)

	nonce1 := deriveNonce(sessionKey, 1)
	nonce2 := deriveNonce(sessionKey, 2)

	assert.NotEqual(t, nonce1, nonce2)
}

func TestDeriveNonce_UniquePerKey(t *testing.T) {
	key1 := generateTestSessionKey(t)
	key2 := generateTestSessionKey(t)

	nonce1 := deriveNonce(key1, 1)
	nonce2 := deriveNonce(key2, 1)

	assert.NotEqual(t, nonce1, nonce2)
}

func TestEncryptDecryptMessage_LargeMessage(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	peerPub, _, _ := ed25519.GenerateKey(rand.Reader)

	sessionKey, err := DeriveSessionKey(priv, peerPub)
	require.NoError(t, err)

	// Large message (1MB)
	plaintext := make([]byte, 1024*1024)
	_, err = rand.Read(plaintext)
	require.NoError(t, err)

	// Encrypt
	encrypted, err := EncryptMessage(sessionKey, 1, plaintext)
	require.NoError(t, err)

	// Decrypt
	decrypted, err := DecryptMessage(sessionKey, encrypted)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted)

	// Serialize/deserialize
	serialized := SerializeEncryptedMessage(encrypted)
	deserialized, err := DeserializeEncryptedMessage(serialized)
	require.NoError(t, err)

	// Decrypt deserialized
	decrypted2, err := DecryptMessage(sessionKey, deserialized)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted2)

	_ = pub // Avoid unused variable
}

func TestEncryptDecryptMessage_EmptyMessage(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	peerPub, _, _ := ed25519.GenerateKey(rand.Reader)

	sessionKey, err := DeriveSessionKey(priv, peerPub)
	require.NoError(t, err)

	// Empty message
	plaintext := []byte{}

	// Encrypt
	encrypted, err := EncryptMessage(sessionKey, 1, plaintext)
	require.NoError(t, err)

	// Decrypt
	decrypted, err := DecryptMessage(sessionKey, encrypted)
	require.NoError(t, err)
	// Empty message decrypts to nil or empty slice (both acceptable)
	assert.Empty(t, decrypted)

	_ = pub // Avoid unused variable
}
