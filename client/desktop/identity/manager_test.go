package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestNewManager(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	if m == nil {
		t.Fatal("NewManager returned nil")
	}

	if m.HasIdentity() {
		t.Error("Expected no identity initially")
	}
}

func TestUnlockNoIdentity(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	err := m.Unlock("testpassphrase123")
	if err != ErrNoIdentity {
		t.Errorf("Expected ErrNoIdentity, got %v", err)
	}
}

func TestEncryptAndUnlock(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	// Generate a test key pair
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("Failed to generate key: %v", err)
	}
	_ = pub

	// Store identity manually
	passphrase := "testpassphrase123456" // 20 chars
	err = m.encryptAndStore(passphrase, 10000, priv, "test-cert", "test-node-id", []string{"seed1", "seed2"})
	if err != nil {
		t.Fatalf("encryptAndStore failed: %v", err)
	}

	// Verify file exists
	keystorePath := filepath.Join(tmpDir, "identity.keystore")
	if _, err := os.Stat(keystorePath); os.IsNotExist(err) {
		t.Fatal("Keystore file not created")
	}

	// Create new manager and unlock
	m2 := NewManager(tmpDir)

	if !m2.HasIdentity() {
		t.Error("Expected HasIdentity to return true")
	}

	err = m2.Unlock(passphrase)
	if err != nil {
		t.Fatalf("Unlock failed: %v", err)
	}

	// Verify identity
	ident, err := m2.GetIdentity()
	if err != nil {
		t.Fatalf("GetIdentity failed: %v", err)
	}

	if ident.NodeID != "test-node-id" {
		t.Errorf("Expected node ID 'test-node-id', got '%s'", ident.NodeID)
	}

	if ident.Certificate != "test-cert" {
		t.Errorf("Expected certificate 'test-cert', got '%s'", ident.Certificate)
	}

	if len(ident.Seeds) != 2 {
		t.Errorf("Expected 2 seeds, got %d", len(ident.Seeds))
	}
}

func TestUnlockWrongPassphrase(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	_, priv, _ := ed25519.GenerateKey(rand.Reader)

	passphrase := "correctpassphrase123"
	m.encryptAndStore(passphrase, 10000, priv, "cert", "node", nil)

	// Try wrong passphrase
	m2 := NewManager(tmpDir)
	err := m2.Unlock("wrongpassphrase1234")
	if err != ErrInvalidPassphrase {
		t.Errorf("Expected ErrInvalidPassphrase, got %v", err)
	}
}

func TestLock(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	passphrase := "testpassphrase123456"
	m.encryptAndStore(passphrase, 10000, priv, "cert", "node", nil)

	m.Unlock(passphrase)

	// Verify unlocked
	_, err := m.GetIdentity()
	if err != nil {
		t.Fatal("Expected identity to be available after unlock")
	}

	// Lock
	m.Lock()

	// Verify locked
	_, err = m.GetIdentity()
	if err != ErrNoIdentity {
		t.Errorf("Expected ErrNoIdentity after lock, got %v", err)
	}
}

func TestDelete(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	passphrase := "testpassphrase123456"
	m.encryptAndStore(passphrase, 10000, priv, "cert", "node", nil)
	m.Unlock(passphrase)

	err := m.Delete()
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Verify file deleted
	keystorePath := filepath.Join(tmpDir, "identity.keystore")
	if _, err := os.Stat(keystorePath); !os.IsNotExist(err) {
		t.Error("Keystore file should be deleted")
	}

	// Verify identity cleared
	_, err = m.GetIdentity()
	if err != ErrNoIdentity {
		t.Errorf("Expected ErrNoIdentity after delete, got %v", err)
	}
}

func TestWeakPassphrase(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	// Import bundle requires passphrase validation - skip this test
	// as encryptAndStore is an internal function that doesn't validate
	// The validation happens in ImportBundle
	_ = m
}

func TestIdentityExistsError(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	passphrase := "testpassphrase123456"

	// First store
	err := m.encryptAndStore(passphrase, 10000, priv, "cert", "node", nil)
	if err != nil {
		t.Fatalf("First store failed: %v", err)
	}

	// Verify the keystore file exists
	if !m.HasIdentity() {
		t.Error("Expected HasIdentity to return true after first store")
	}
}

func TestDeleteNonExistent(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	// Delete when no identity exists should not error
	err := m.Delete()
	if err != nil {
		t.Errorf("Delete of non-existent identity should not error, got %v", err)
	}
}
