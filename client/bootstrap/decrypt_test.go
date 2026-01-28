package bootstrap

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

// encryptTestKey encrypts an Ed25519 private key in bundle format.
// Format: base64(IV[12] || ciphertext || auth_tag[16])
func encryptTestKey(t *testing.T, privateKey ed25519.PrivateKey, passphrase string, salt []byte, iterations int) string {
	t.Helper()

	derivedKey := pbkdf2.Key([]byte(passphrase), salt, iterations, 32, sha256.New)

	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		t.Fatalf("failed to generate IV: %v", err)
	}

	block, err := aes.NewCipher(derivedKey)
	if err != nil {
		t.Fatalf("failed to create cipher: %v", err)
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("failed to create GCM: %v", err)
	}

	ciphertextAndTag := aesGCM.Seal(nil, iv, []byte(privateKey), nil)
	raw := append(iv, ciphertextAndTag...)
	return base64.StdEncoding.EncodeToString(raw)
}

// createDecryptTestBundle creates a valid bundle with a properly encrypted private key.
func createDecryptTestBundle(t *testing.T, passphrase string) (*EnrollmentBundle, ed25519.PrivateKey) {
	t.Helper()

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		t.Fatalf("failed to generate salt: %v", err)
	}

	iterations := 100000
	encrypted := encryptTestKey(t, privateKey, passphrase, salt, iterations)

	bundle := &EnrollmentBundle{
		Version: 1,
		Identity: IdentityPayload{
			NodeID:               "test_node_decrypt",
			Certificate:          "-----BEGIN CERTIFICATE-----\ntest\n-----END CERTIFICATE-----",
			PrivateKeyEncrypted:  encrypted,
			EncryptionSalt:       base64.StdEncoding.EncodeToString(salt),
			EncryptionIterations: iterations,
		},
		Seeds: []string{"192.0.2.1:9000"},
	}

	return bundle, privateKey
}

func TestDecryptBundlePrivateKey_Valid(t *testing.T) {
	passphrase := "this-is-a-test-passphrase-16chars"
	bundle, expectedKey := createDecryptTestBundle(t, passphrase)

	got, err := decryptBundlePrivateKey(bundle, passphrase)
	if err != nil {
		t.Fatalf("decryptBundlePrivateKey failed: %v", err)
	}
	if len(got) != ed25519.PrivateKeySize {
		t.Fatalf("key size mismatch: got %d, want %d", len(got), ed25519.PrivateKeySize)
	}
	if string(got) != string(expectedKey) {
		t.Error("decrypted key does not match original")
	}
}

func TestDecryptBundlePrivateKey_WrongPassphrase(t *testing.T) {
	bundle, _ := createDecryptTestBundle(t, "correct-passphrase-here-long")

	_, err := decryptBundlePrivateKey(bundle, "wrong-passphrase-here-long-xx")
	if err == nil {
		t.Fatal("expected error for wrong passphrase, got nil")
	}
	if err.Error() != "invalid passphrase or corrupted data" {
		t.Errorf("expected opaque error, got: %v", err)
	}
}

func TestDecryptBundlePrivateKey_WeakPassphrase(t *testing.T) {
	bundle, _ := createDecryptTestBundle(t, "correct-passphrase-here-long")

	_, err := decryptBundlePrivateKey(bundle, "short")
	if err == nil {
		t.Fatal("expected error for weak passphrase, got nil")
	}
}

func TestDecryptBundlePrivateKey_CorruptedCiphertext(t *testing.T) {
	passphrase := "correct-passphrase-here-long-xx"
	bundle, _ := createDecryptTestBundle(t, passphrase)

	// Corrupt a byte in the ciphertext portion (after IV)
	raw, _ := base64.StdEncoding.DecodeString(bundle.Identity.PrivateKeyEncrypted)
	raw[20] ^= 0xFF
	bundle.Identity.PrivateKeyEncrypted = base64.StdEncoding.EncodeToString(raw)

	_, err := decryptBundlePrivateKey(bundle, passphrase)
	if err == nil {
		t.Fatal("expected error for corrupted ciphertext, got nil")
	}
	if err.Error() != "invalid passphrase or corrupted data" {
		t.Errorf("expected opaque error, got: %v", err)
	}
}

func TestDecryptBundlePrivateKey_InvalidSaltEncoding(t *testing.T) {
	passphrase := "correct-passphrase-here-long-xx"
	bundle, _ := createDecryptTestBundle(t, passphrase)

	bundle.Identity.EncryptionSalt = "!!!not-valid-base64!!!"

	_, err := decryptBundlePrivateKey(bundle, passphrase)
	if err == nil {
		t.Fatal("expected error for invalid salt encoding, got nil")
	}
	if err.Error() != "invalid passphrase or corrupted data" {
		t.Errorf("expected opaque error, got: %v", err)
	}
}

func TestDecryptBundlePrivateKey_TruncatedPayload(t *testing.T) {
	passphrase := "correct-passphrase-here-long-xx"
	bundle, _ := createDecryptTestBundle(t, passphrase)

	// Truncate to just a few bytes (less than IV + block size minimum)
	bundle.Identity.PrivateKeyEncrypted = base64.StdEncoding.EncodeToString([]byte("tiny"))

	_, err := decryptBundlePrivateKey(bundle, passphrase)
	if err == nil {
		t.Fatal("expected error for truncated payload, got nil")
	}
	if err.Error() != "invalid passphrase or corrupted data" {
		t.Errorf("expected opaque error, got: %v", err)
	}
}

func TestDecryptBundlePrivateKey_WrongKeySize(t *testing.T) {
	passphrase := "correct-passphrase-here-long-xx"

	// Encrypt a payload that is NOT 64 bytes (32 bytes instead)
	salt := make([]byte, 32)
	rand.Read(salt)
	iterations := 100000
	derivedKey := pbkdf2.Key([]byte(passphrase), salt, iterations, 32, sha256.New)

	iv := make([]byte, 12)
	rand.Read(iv)
	block, _ := aes.NewCipher(derivedKey)
	aesGCM, _ := cipher.NewGCM(block)

	wrongSizePayload := make([]byte, 32)
	rand.Read(wrongSizePayload)
	ciphertextAndTag := aesGCM.Seal(nil, iv, wrongSizePayload, nil)
	raw := append(iv, ciphertextAndTag...)

	bundle := &EnrollmentBundle{
		Version: 1,
		Identity: IdentityPayload{
			NodeID:               "test_wrong_size",
			Certificate:          "-----BEGIN CERTIFICATE-----\ntest\n-----END CERTIFICATE-----",
			PrivateKeyEncrypted:  base64.StdEncoding.EncodeToString(raw),
			EncryptionSalt:       base64.StdEncoding.EncodeToString(salt),
			EncryptionIterations: iterations,
		},
		Seeds: []string{"192.0.2.1:9000"},
	}

	_, err := decryptBundlePrivateKey(bundle, passphrase)
	if err == nil {
		t.Fatal("expected error for wrong key size, got nil")
	}
}

func TestDecryptBundlePrivateKey_InvalidBase64Payload(t *testing.T) {
	passphrase := "correct-passphrase-here-long-xx"

	bundle := &EnrollmentBundle{
		Version: 1,
		Identity: IdentityPayload{
			NodeID:               "test_bad_b64",
			Certificate:          "-----BEGIN CERTIFICATE-----\ntest\n-----END CERTIFICATE-----",
			PrivateKeyEncrypted:  "!!!not-valid-base64!!!",
			EncryptionSalt:       base64.StdEncoding.EncodeToString([]byte("valid_salt_32_bytes_padding_here!")),
			EncryptionIterations: 100000,
		},
		Seeds: []string{"192.0.2.1:9000"},
	}

	_, err := decryptBundlePrivateKey(bundle, passphrase)
	if err == nil {
		t.Fatal("expected error for invalid base64 payload, got nil")
	}
	if err.Error() != "invalid passphrase or corrupted data" {
		t.Errorf("expected opaque error, got: %v", err)
	}
}
