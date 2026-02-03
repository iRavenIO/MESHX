package core

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateAdminKey(t *testing.T) {
	admin, err := GenerateAdminKey()
	require.NoError(t, err)
	require.NotNil(t, admin)

	// Verify key sizes
	assert.Equal(t, ed25519.PublicKeySize, len(admin.PublicKey))
	assert.Equal(t, ed25519.PrivateKeySize, len(admin.PrivateKey))

	// Verify public key can be derived from private key
	derivedPub := admin.PrivateKey.Public().(ed25519.PublicKey)
	assert.Equal(t, admin.PublicKey, derivedPub)
}

func TestGenerateAdminKeyWithReader(t *testing.T) {
	// Test with custom entropy source
	admin, err := GenerateAdminKeyWithReader(rand.Reader)
	require.NoError(t, err)
	require.NotNil(t, admin)

	// Test with nil reader (should fail)
	_, err = GenerateAdminKeyWithReader(nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "random reader cannot be nil")
}

func TestAdminIdentity_Sign_Verify(t *testing.T) {
	admin, err := GenerateAdminKey()
	require.NoError(t, err)

	message := []byte("test message")

	// Sign message
	signature := admin.Sign(message)
	assert.NotNil(t, signature)
	assert.Equal(t, ed25519.SignatureSize, len(signature))

	// Verify with correct key
	valid := admin.Verify(message, signature)
	assert.True(t, valid)

	// Verify with wrong message
	wrongMessage := []byte("wrong message")
	valid = admin.Verify(wrongMessage, signature)
	assert.False(t, valid)

	// Verify with tampered signature
	tamperedSig := make([]byte, len(signature))
	copy(tamperedSig, signature)
	tamperedSig[0] ^= 0xFF // Flip bits
	valid = admin.Verify(message, tamperedSig)
	assert.False(t, valid)
}

func TestAdminPublicKey_Verify(t *testing.T) {
	admin, err := GenerateAdminKey()
	require.NoError(t, err)

	message := []byte("test message")
	signature := admin.Sign(message)

	// Verify with public key only
	publicKey := admin.PublicOnly()
	valid := publicKey.Verify(message, signature)
	assert.True(t, valid)

	// Verify with wrong message
	wrongMessage := []byte("wrong message")
	valid = publicKey.Verify(wrongMessage, signature)
	assert.False(t, valid)
}

func TestKeyID_Derivation(t *testing.T) {
	admin, err := GenerateAdminKey()
	require.NoError(t, err)

	// KeyID should be deterministic
	keyID1 := admin.KeyID()
	keyID2 := admin.KeyID()
	assert.Equal(t, keyID1, keyID2)

	// KeyID from public key should match
	publicKey := admin.PublicOnly()
	keyID3 := publicKey.KeyID()
	assert.Equal(t, keyID1, keyID3)

	// Different keys should have different KeyIDs
	admin2, err := GenerateAdminKey()
	require.NoError(t, err)
	keyID4 := admin2.KeyID()
	assert.NotEqual(t, keyID1, keyID4)
}

func TestKeyID_String(t *testing.T) {
	admin, err := GenerateAdminKey()
	require.NoError(t, err)

	keyID := admin.KeyID()
	keyIDStr := keyID.String()

	// Should be 16 hex characters (8 bytes)
	assert.Equal(t, 16, len(keyIDStr))

	// Should be valid hex
	parsed, err := ParseKeyID(keyIDStr)
	require.NoError(t, err)
	assert.Equal(t, keyID, parsed)
}

func TestParseKeyID(t *testing.T) {
	// Valid KeyID
	validKeyID := "0123456789abcdef"
	parsed, err := ParseKeyID(validKeyID)
	require.NoError(t, err)
	assert.Equal(t, validKeyID, parsed.String())

	// Invalid hex
	_, err = ParseKeyID("not-hex")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid KeyID hex")

	// Wrong length
	_, err = ParseKeyID("0123")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid KeyID length")
}

func TestLoadAdminIdentity(t *testing.T) {
	// Generate original key
	original, err := GenerateAdminKey()
	require.NoError(t, err)

	// Export private key
	privateKeyBytes := original.Bytes()
	assert.Equal(t, ed25519.PrivateKeySize, len(privateKeyBytes))

	// Load from bytes
	loaded, err := LoadAdminIdentity(privateKeyBytes)
	require.NoError(t, err)

	// Verify loaded key matches original
	assert.Equal(t, original.PublicKey, loaded.PublicKey)
	assert.Equal(t, original.PrivateKey, loaded.PrivateKey)
	assert.Equal(t, original.KeyID(), loaded.KeyID())

	// Test signing with loaded key
	message := []byte("test message")
	originalSig := original.Sign(message)
	loadedSig := loaded.Sign(message)

	// Signatures may differ (randomized), but both should verify
	assert.True(t, original.Verify(message, originalSig))
	assert.True(t, loaded.Verify(message, loadedSig))
	assert.True(t, original.Verify(message, loadedSig))
	assert.True(t, loaded.Verify(message, originalSig))
}

func TestLoadAdminIdentity_InvalidSize(t *testing.T) {
	// Too short
	_, err := LoadAdminIdentity([]byte{1, 2, 3})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid private key size")

	// Too long
	tooLong := make([]byte, 100)
	_, err = LoadAdminIdentity(tooLong)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid private key size")
}

func TestLoadAdminPublicKey(t *testing.T) {
	// Generate original key
	original, err := GenerateAdminKey()
	require.NoError(t, err)

	publicKeyBytes := original.PublicOnly().Bytes()
	assert.Equal(t, ed25519.PublicKeySize, len(publicKeyBytes))

	// Load from bytes
	loaded, err := LoadAdminPublicKey(publicKeyBytes)
	require.NoError(t, err)

	// Verify loaded key matches original
	assert.Equal(t, original.PublicKey, ed25519.PublicKey(loaded.Bytes()))
	assert.Equal(t, original.KeyID(), loaded.KeyID())

	// Verify signature verification works
	message := []byte("test message")
	signature := original.Sign(message)
	assert.True(t, loaded.Verify(message, signature))
}

func TestLoadAdminPublicKey_InvalidSize(t *testing.T) {
	// Too short
	_, err := LoadAdminPublicKey([]byte{1, 2, 3})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid public key size")

	// Too long
	tooLong := make([]byte, 100)
	_, err = LoadAdminPublicKey(tooLong)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid public key size")
}

func TestAdminIdentity_Determinism(t *testing.T) {
	// Use deterministic entropy source
	seed := bytes.Repeat([]byte{0x42}, 32)
	reader1 := bytes.NewReader(seed)
	reader2 := bytes.NewReader(seed)

	admin1, err := GenerateAdminKeyWithReader(reader1)
	require.NoError(t, err)

	admin2, err := GenerateAdminKeyWithReader(reader2)
	require.NoError(t, err)

	// Same seed should produce same keys
	assert.Equal(t, admin1.PublicKey, admin2.PublicKey)
	assert.Equal(t, admin1.PrivateKey, admin2.PrivateKey)
	assert.Equal(t, admin1.KeyID(), admin2.KeyID())
}

func BenchmarkGenerateAdminKey(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, err := GenerateAdminKey()
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAdminIdentity_Sign(b *testing.B) {
	admin, _ := GenerateAdminKey()
	message := []byte("benchmark message")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = admin.Sign(message)
	}
}

func BenchmarkAdminIdentity_Verify(b *testing.B) {
	admin, _ := GenerateAdminKey()
	message := []byte("benchmark message")
	signature := admin.Sign(message)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = admin.Verify(message, signature)
	}
}
