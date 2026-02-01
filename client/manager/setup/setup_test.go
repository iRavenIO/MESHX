package setup

import (
	"crypto/ed25519"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/audit"
)

// testStore is a simple in-memory SecureKeyStore for tests.
type testStore struct {
	data map[string]string
}

func newTestStore() *testStore {
	return &testStore{data: make(map[string]string)}
}

func (s *testStore) Get(key string) (string, error) {
	v, ok := s.data[key]
	if !ok {
		return "", fmt.Errorf("key %q not found", key)
	}
	return v, nil
}

func (s *testStore) Set(key, value string) error {
	s.data[key] = value
	return nil
}

func (s *testStore) Delete(key string) error {
	delete(s.data, key)
	return nil
}

// newTestAuditLogger creates an audit logger in a temp dir for testing.
func newTestAuditLogger(t *testing.T) *audit.Logger {
	t.Helper()
	logger, err := audit.NewLogger(t.TempDir())
	if err != nil {
		t.Fatalf("audit logger: %v", err)
	}
	return logger
}

// TestDetector_FreshDirectory reports not initialized on empty dir.
func TestDetector_FreshDirectory(t *testing.T) {
	d := NewDetector(t.TempDir())
	if d.AdminInitialized() {
		t.Error("fresh directory should not be initialized")
	}
	state := d.Preflight()
	if state.IsComplete() {
		t.Error("preflight should not be complete on fresh dir")
	}
}

// TestDetector_CompleteState reports initialized when all markers exist.
func TestDetector_CompleteState(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, AdminPubKeyFile), []byte("deadbeef\n"), 0600)
	os.WriteFile(filepath.Join(dir, SecureStoreFile), []byte("data"), 0600)
	os.WriteFile(filepath.Join(dir, InstallVersionFile), []byte("1.0.0\n"), 0600)
	os.WriteFile(filepath.Join(dir, StateFile), []byte(`{"initialized":true}`), 0600)

	d := NewDetector(dir)
	if !d.AdminInitialized() {
		t.Error("all markers present should report initialized")
	}
	state := d.Preflight()
	if !state.IsComplete() {
		t.Errorf("preflight incomplete: %+v", state)
	}
}

// TestDetector_PartialState detects some but not all markers.
func TestDetector_PartialState(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, AdminPubKeyFile), []byte("key\n"), 0600)

	d := NewDetector(dir)
	if d.AdminInitialized() {
		t.Error("partial markers should not report initialized")
	}
	state := d.Preflight()
	if !state.IsPartial() {
		t.Error("should be partial when some markers present")
	}
}

// TestWizard_FullFlow executes all setup steps successfully.
func TestWizard_FullFlow(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore()

	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}

	w := NewWizard(dir, newTestAuditLogger(t), store)

	// Step 0 → 1.
	next, err := w.AdvanceStep(0, nil)
	if err != nil {
		t.Fatalf("step 0→1: %v", err)
	}
	if next != 1 {
		t.Errorf("expected step 1, got %d", next)
	}

	// Step 1 → 2.
	next, err = w.AdvanceStep(1, pub)
	if err != nil {
		t.Fatalf("step 1→2: %v", err)
	}
	if next != 2 {
		t.Errorf("expected step 2, got %d", next)
	}

	// Step 2 → 3.
	next, err = w.AdvanceStep(2, nil)
	if err != nil {
		t.Fatalf("step 2→3: %v", err)
	}
	if next != 3 {
		t.Errorf("expected step 3, got %d", next)
	}

	// Verify encryption key stored.
	_, getErr := store.Get(SecureStoreKeyName)
	if getErr != nil {
		t.Error("encryption key should be in credential store after step 2→3")
	}

	// Step 3 → 4.
	next, err = w.AdvanceStep(3, nil)
	if err != nil {
		t.Fatalf("step 3→4: %v", err)
	}
	if next != 4 {
		t.Errorf("expected step 4, got %d", next)
	}

	if !w.IsComplete() {
		t.Error("wizard should be complete after step 4")
	}

	// All marker files should exist.
	d := NewDetector(dir)
	if !d.AdminInitialized() {
		t.Error("detector should report initialized after full wizard")
	}
}

// TestWizard_StepMismatch rejects out-of-order step advance.
func TestWizard_StepMismatch(t *testing.T) {
	w := NewWizard(t.TempDir(), newTestAuditLogger(t), newTestStore())

	_, err := w.AdvanceStep(2, nil)
	if err == nil {
		t.Error("expected error for step mismatch")
	}
}

// TestWizard_NoPubKeyRejected rejects step 1→2 without a public key.
func TestWizard_NoPubKeyRejected(t *testing.T) {
	w := NewWizard(t.TempDir(), newTestAuditLogger(t), newTestStore())

	w.AdvanceStep(0, nil)

	_, err := w.AdvanceStep(1, nil)
	if err == nil {
		t.Error("expected error when public key is missing")
	}
}

// TestWizard_ResetClearsState returns wizard to step 0.
func TestWizard_ResetClearsState(t *testing.T) {
	w := NewWizard(t.TempDir(), newTestAuditLogger(t), newTestStore())
	w.AdvanceStep(0, nil) // step 1

	w.Reset()
	if w.CurrentStep() != 0 {
		t.Errorf("after reset, step = %d, want 0", w.CurrentStep())
	}
}

// TestEncryptRoundtrip verifies encrypt→decrypt produces original data.
func TestEncryptRoundtrip(t *testing.T) {
	key, err := GenerateEncryptionKey()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}

	data := map[string]interface{}{"hello": "world", "num": float64(42)}
	path := filepath.Join(t.TempDir(), "test.enc")

	if err := WriteEncrypted(path, key, data); err != nil {
		t.Fatalf("write: %v", err)
	}

	var result map[string]interface{}
	if err := ReadEncrypted(path, key, &result); err != nil {
		t.Fatalf("read: %v", err)
	}

	if result["hello"] != "world" {
		t.Errorf("hello = %v, want world", result["hello"])
	}
	if result["num"] != float64(42) {
		t.Errorf("num = %v, want 42", result["num"])
	}
}

// TestEncrypt_WrongKeyFails detects tampering with wrong key.
func TestEncrypt_WrongKeyFails(t *testing.T) {
	key1, _ := GenerateEncryptionKey()
	key2, _ := GenerateEncryptionKey()

	path := filepath.Join(t.TempDir(), "test.enc")
	WriteEncrypted(path, key1, map[string]string{"a": "b"})

	var result map[string]string
	err := ReadEncrypted(path, key2, &result)
	if err == nil {
		t.Error("expected error when decrypting with wrong key")
	}
}

// TestSecureDB_Operations exercises the encrypted key-value store.
func TestSecureDB_Operations(t *testing.T) {
	key, _ := GenerateEncryptionKey()
	path := filepath.Join(t.TempDir(), "db.enc")

	WriteEncryptedTo(path, key, map[string]interface{}{"version": 1})

	db, err := NewSecureDB(path, key)
	if err != nil {
		t.Fatalf("new db: %v", err)
	}

	// Set and Get.
	if err := db.Set("foo", "bar"); err != nil {
		t.Fatalf("set: %v", err)
	}
	val, found, err := db.Get("foo")
	if err != nil || !found || val != "bar" {
		t.Errorf("get foo: val=%q found=%v err=%v", val, found, err)
	}

	// Missing key.
	_, found, err = db.Get("missing")
	if err != nil || found {
		t.Error("missing key should return found=false")
	}

	// Delete.
	if err := db.Delete("foo"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, found, _ = db.Get("foo")
	if found {
		t.Error("deleted key should not be found")
	}
}

// TestAtomicWrite_Integrity verifies write via temp + rename pattern.
func TestAtomicWrite_Integrity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atomic-test.txt")

	atomicWrite(path, []byte("original"), 0600)
	content, _ := os.ReadFile(path)
	if string(content) != "original" {
		t.Errorf("expected 'original', got %q", content)
	}

	atomicWrite(path, []byte("updated"), 0600)
	content, _ = os.ReadFile(path)
	if string(content) != "updated" {
		t.Errorf("expected 'updated', got %q", content)
	}
}
