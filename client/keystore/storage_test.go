package keystore

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

// TestEncryptAndStore_Success tests successful keystore creation.
func TestEncryptAndStore_Success(t *testing.T) {
	// Generate test key
	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("Failed to generate key: %v", err)
	}

	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "keystore.enc")

	// Encrypt and store
	err = EncryptAndStore(
		"test_passphrase_16c", // 16+ chars
		100000,
		privKey,
		"-----BEGIN CERTIFICATE-----\ntest_cert\n-----END CERTIFICATE-----",
		"test_node_id",
		keystorePath,
	)
	if err != nil {
		t.Fatalf("EncryptAndStore failed: %v", err)
	}

	// Verify file exists
	if _, err := os.Stat(keystorePath); os.IsNotExist(err) {
		t.Error("Keystore file was not created")
	}

	// Verify file permissions (should be 0600)
	info, err := os.Stat(keystorePath)
	if err != nil {
		t.Fatalf("Failed to stat keystore: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("Expected permissions 0600, got %v", info.Mode().Perm())
	}
}

// TestEncryptAndStore_WeakPassphrase tests rejection of weak passphrase.
func TestEncryptAndStore_WeakPassphrase(t *testing.T) {
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "keystore.enc")

	// Try with weak passphrase (< 16 chars)
	err := EncryptAndStore(
		"short",
		100000,
		privKey,
		"test_cert",
		"test_node_id",
		keystorePath,
	)

	if err != ErrWeakPassphrase {
		t.Errorf("Expected ErrWeakPassphrase, got %v", err)
	}
}

// TestEncryptAndStore_InvalidKeySize tests rejection of wrong key size.
func TestEncryptAndStore_InvalidKeySize(t *testing.T) {
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "keystore.enc")

	// Try with invalid key (wrong size)
	invalidKey := make([]byte, 32) // Should be 64 bytes

	err := EncryptAndStore(
		"strong_passphrase_16chars",
		100000,
		invalidKey,
		"test_cert",
		"test_node_id",
		keystorePath,
	)

	if err == nil {
		t.Error("Expected ErrInvalidKeySize, got nil")
	}
	// Error message includes size details, so just check error occurred
}

// TestEncryptAndStore_OverwriteProtection tests that existing keystore is not overwritten.
func TestEncryptAndStore_OverwriteProtection(t *testing.T) {
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "keystore.enc")

	// Create keystore
	err := EncryptAndStore(
		"test_passphrase_16c",
		100000,
		privKey,
		"test_cert",
		"test_node_id",
		keystorePath,
	)
	if err != nil {
		t.Fatalf("First EncryptAndStore failed: %v", err)
	}

	// Try to create again (should fail)
	err = EncryptAndStore(
		"test_passphrase_16c",
		100000,
		privKey,
		"test_cert",
		"test_node_id",
		keystorePath,
	)

	if err != ErrKeystoreExists {
		t.Errorf("Expected ErrKeystoreExists, got %v", err)
	}
}

// TestDecryptAndLoad_Success tests successful keystore decryption.
func TestDecryptAndLoad_Success(t *testing.T) {
	// Generate test key
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "keystore.enc")

	passphrase := "test_passphrase_16c"
	cert := "-----BEGIN CERTIFICATE-----\ntest_cert_data\n-----END CERTIFICATE-----"
	nodeID := "test_node_id"

	// Encrypt and store
	err := EncryptAndStore(passphrase, 100000, privKey, cert, nodeID, keystorePath)
	if err != nil {
		t.Fatalf("EncryptAndStore failed: %v", err)
	}

	// Decrypt and load
	identity, err := DecryptAndLoad(keystorePath, passphrase)
	if err != nil {
		t.Fatalf("DecryptAndLoad failed: %v", err)
	}

	// Verify identity
	if identity.NodeID != nodeID {
		t.Errorf("NodeID mismatch: got %s, expected %s", identity.NodeID, nodeID)
	}
	if identity.Certificate != cert {
		t.Errorf("Certificate mismatch")
	}
	if len(identity.PrivateKey) != ed25519.PrivateKeySize {
		t.Errorf("Private key size mismatch: got %d, expected %d", len(identity.PrivateKey), ed25519.PrivateKeySize)
	}

	// Verify private key matches
	if string(identity.PrivateKey) != string(privKey) {
		t.Error("Private key does not match original")
	}
}

// TestDecryptAndLoad_WrongPassphrase tests rejection of wrong passphrase.
func TestDecryptAndLoad_WrongPassphrase(t *testing.T) {
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "keystore.enc")

	// Encrypt with one passphrase
	correctPassphrase := "correct_passphrase_16c"
	err := EncryptAndStore(
		correctPassphrase,
		100000,
		privKey,
		"test_cert",
		"test_node_id",
		keystorePath,
	)
	if err != nil {
		t.Fatalf("EncryptAndStore failed: %v", err)
	}

	// Try to decrypt with wrong passphrase
	wrongPassphrase := "wrong_passphrase_16c"
	_, err = DecryptAndLoad(keystorePath, wrongPassphrase)

	if err != ErrInvalidPassphrase {
		t.Errorf("Expected ErrInvalidPassphrase, got %v", err)
	}
}

// TestDecryptAndLoad_CorruptedKeystore tests detection of corrupted keystore.
func TestDecryptAndLoad_CorruptedKeystore(t *testing.T) {
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "corrupted.enc")

	// Write invalid JSON
	err := os.WriteFile(keystorePath, []byte("invalid json data"), 0600)
	if err != nil {
		t.Fatalf("Failed to write corrupted keystore: %v", err)
	}

	// Try to decrypt
	_, err = DecryptAndLoad(keystorePath, "test_passphrase_16c")

	if err == nil {
		t.Error("Expected ErrKeystoreCorrupted, got nil")
	}
	// Error message includes JSON parse details, so just check error occurred
}

// TestDecryptAndLoad_NonExistentFile tests handling of missing keystore.
func TestDecryptAndLoad_NonExistentFile(t *testing.T) {
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "nonexistent.enc")

	_, err := DecryptAndLoad(keystorePath, "test_passphrase_16c")

	if err == nil {
		t.Error("Expected error for nonexistent file, got nil")
	}
}

// TestWipeKeyStore tests secure deletion of keystore.
func TestWipeKeyStore(t *testing.T) {
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "keystore.enc")

	// Create keystore
	err := EncryptAndStore(
		"test_passphrase_16c",
		100000,
		privKey,
		"test_cert",
		"test_node_id",
		keystorePath,
	)
	if err != nil {
		t.Fatalf("EncryptAndStore failed: %v", err)
	}

	// Wipe keystore
	err = WipeKeyStore(keystorePath)
	if err != nil {
		t.Fatalf("WipeKeyStore failed: %v", err)
	}

	// Verify file is deleted
	if _, err := os.Stat(keystorePath); !os.IsNotExist(err) {
		t.Error("Keystore file still exists after wipe")
	}
}

// TestEncryptDecrypt_Roundtrip tests full encrypt/decrypt roundtrip.
func TestEncryptDecrypt_Roundtrip(t *testing.T) {
	// Test multiple key/cert combinations
	tests := []struct {
		name       string
		passphrase string
		nodeID     string
		cert       string
	}{
		{
			name:       "basic",
			passphrase: "basic_passphrase_16c",
			nodeID:     "node_basic_123",
			cert:       "-----BEGIN CERTIFICATE-----\nbasic_cert\n-----END CERTIFICATE-----",
		},
		{
			name:       "long_passphrase",
			passphrase: "very_long_passphrase_with_many_characters_and_symbols_!@#$%^&*()",
			nodeID:     "node_long_456",
			cert:       "-----BEGIN CERTIFICATE-----\nlong_cert_data_here\n-----END CERTIFICATE-----",
		},
		{
			name:       "special_chars",
			passphrase: "pass!@#$%^&*()_+-=",
			nodeID:     "node_special_789",
			cert:       "-----BEGIN CERTIFICATE-----\nspecial_cert\n-----END CERTIFICATE-----",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, privKey, _ := ed25519.GenerateKey(rand.Reader)
			tmpDir := t.TempDir()
			keystorePath := filepath.Join(tmpDir, "keystore.enc")

			// Encrypt
			err := EncryptAndStore(tt.passphrase, 100000, privKey, tt.cert, tt.nodeID, keystorePath)
			if err != nil {
				t.Fatalf("EncryptAndStore failed: %v", err)
			}

			// Decrypt
			identity, err := DecryptAndLoad(keystorePath, tt.passphrase)
			if err != nil {
				t.Fatalf("DecryptAndLoad failed: %v", err)
			}

			// Verify
			if identity.NodeID != tt.nodeID {
				t.Errorf("NodeID mismatch")
			}
			if identity.Certificate != tt.cert {
				t.Errorf("Certificate mismatch")
			}
			if string(identity.PrivateKey) != string(privKey) {
				t.Error("Private key mismatch")
			}
		})
	}
}

// TestLowIterations tests rejection of low iteration count.
func TestLowIterations(t *testing.T) {
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "keystore.enc")

	// Try with low iterations (< 10000)
	err := EncryptAndStore(
		"test_passphrase_16c",
		5000, // Too low
		privKey,
		"test_cert",
		"test_node_id",
		keystorePath,
	)

	if err == nil {
		t.Error("Expected error for low iteration count, got nil")
	}
}
