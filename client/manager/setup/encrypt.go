package setup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	// AES key size in bytes (256-bit).
	keySize = 32

	// GCM nonce size in bytes.
	nonceSize = 12
)

// GenerateEncryptionKey produces a cryptographically random 256-bit key.
func GenerateEncryptionKey() ([]byte, error) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	return key, nil
}

// WriteEncrypted serializes data as JSON, encrypts with AES-256-GCM, and writes
// to path atomically (temp file + rename).
func WriteEncrypted(path string, key []byte, data interface{}) error {
	plaintext, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}

	ciphertext, err := encryptAESGCM(key, plaintext)
	if err != nil {
		return err
	}

	return atomicWrite(path, ciphertext, 0600)
}

// ReadEncrypted reads an encrypted file, decrypts with AES-256-GCM, and
// unmarshals into dest.
func ReadEncrypted(path string, key []byte, dest interface{}) error {
	ciphertext, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read file: %w", err)
	}

	plaintext, err := decryptAESGCM(key, ciphertext)
	if err != nil {
		return err
	}

	return json.Unmarshal(plaintext, dest)
}

// AppendEncrypted reads existing encrypted data, merges new key-value pairs,
// and writes back encrypted. This provides a simple key-value store on top of
// encrypted JSON.
func AppendEncrypted(path string, key []byte, updates map[string]interface{}) error {
	// Read existing data (or start empty if file doesn't exist).
	existing := make(map[string]interface{})
	if _, err := os.Stat(path); err == nil {
		if readErr := ReadEncrypted(path, key, &existing); readErr != nil {
			return fmt.Errorf("read existing store: %w", readErr)
		}
	}

	// Merge updates.
	for k, v := range updates {
		existing[k] = v
	}

	return WriteEncrypted(path, key, existing)
}

// encryptAESGCM encrypts plaintext with AES-256-GCM.
// Output format: nonce (12 bytes) || ciphertext+tag.
func encryptAESGCM(key, plaintext []byte) ([]byte, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("invalid key size: %d (want %d)", len(key), keySize)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("new GCM: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

// decryptAESGCM decrypts ciphertext produced by encryptAESGCM.
func decryptAESGCM(key, ciphertext []byte) ([]byte, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("invalid key size: %d (want %d)", len(key), keySize)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("new GCM: %w", err)
	}

	if len(ciphertext) < gcm.NonceSize() {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce, sealed := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}

	return plaintext, nil
}

// SecureDB provides a simple encrypted key-value store backed by a single
// AES-GCM encrypted JSON file. All reads and writes are atomic.
type SecureDB struct {
	path    string
	encKey  []byte
}

// NewSecureDB opens or creates an encrypted database at path.
// encKey must be exactly 32 bytes (AES-256).
func NewSecureDB(path string, encKey []byte) (*SecureDB, error) {
	if len(encKey) != keySize {
		return nil, fmt.Errorf("encryption key must be %d bytes", keySize)
	}

	db := &SecureDB{path: path, encKey: encKey}

	// If the file exists, verify it's readable (integrity check).
	if _, err := os.Stat(path); err == nil {
		var check map[string]interface{}
		if readErr := ReadEncrypted(path, encKey, &check); readErr != nil {
			return nil, fmt.Errorf("secure store integrity check failed: %w", readErr)
		}
	}

	return db, nil
}

// Get retrieves a value by key. Returns ("", false) if not found.
func (db *SecureDB) Get(key string) (string, bool, error) {
	data := make(map[string]interface{})
	if err := ReadEncrypted(db.path, db.encKey, &data); err != nil {
		return "", false, err
	}

	val, ok := data[key]
	if !ok {
		return "", false, nil
	}

	str, ok := val.(string)
	if !ok {
		return "", false, fmt.Errorf("value for %q is not a string", key)
	}

	return str, true, nil
}

// Set stores a key-value pair, encrypting the entire store.
func (db *SecureDB) Set(key, value string) error {
	return AppendEncrypted(db.path, db.encKey, map[string]interface{}{key: value})
}

// Delete removes a key from the store.
func (db *SecureDB) Delete(key string) error {
	data := make(map[string]interface{})

	// Read existing (allow missing file → empty store).
	if _, err := os.Stat(db.path); err == nil {
		if readErr := ReadEncrypted(db.path, db.encKey, &data); readErr != nil {
			return readErr
		}
	}

	delete(data, key)
	return WriteEncrypted(db.path, db.encKey, data)
}

// Path returns the file path of the secure database.
func (db *SecureDB) Path() string {
	return db.path
}

// Verify checks that the encrypted store can be read and decrypted successfully.
func (db *SecureDB) Verify() error {
	var data map[string]interface{}
	return ReadEncrypted(db.path, db.encKey, &data)
}

// WriteEncryptedTo is a helper that writes encrypted data to a path, creating
// parent directories as needed.
func WriteEncryptedTo(path string, key []byte, data interface{}) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create dir %s: %w", dir, err)
	}
	return WriteEncrypted(path, key, data)
}
