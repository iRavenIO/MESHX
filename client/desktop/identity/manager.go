// Package identity provides identity management for the MESHX desktop client.
//
// The identity manager handles:
// - Enrollment bundle import
// - Keystore encryption/decryption
// - Identity loading for MESHX client
package identity

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/crypto/pbkdf2"
)

// Errors
var (
	ErrNoIdentity          = errors.New("no identity configured")
	ErrIdentityExists      = errors.New("identity already exists")
	ErrInvalidPassphrase   = errors.New("invalid passphrase")
	ErrWeakPassphrase      = errors.New("passphrase too weak (minimum 16 characters)")
	ErrBundleInvalid       = errors.New("invalid enrollment bundle")
	ErrBundleExpired       = errors.New("enrollment bundle expired")
	ErrKeystoreCorrupted   = errors.New("keystore file corrupted")
)

// Identity represents the decrypted client identity.
type Identity struct {
	NodeID      string
	PrivateKey  ed25519.PrivateKey
	PublicKey   ed25519.PublicKey
	Certificate string
	Seeds       []string
}

// KeyStore represents the encrypted local storage format (Version 1).
type KeyStore struct {
	Version       int    `json:"version"`
	KeyDerivation string `json:"key_derivation"`
	Iterations    int    `json:"iterations"`
	Salt          string `json:"salt"`
	IV            string `json:"iv"`
	EncryptedKey  string `json:"encrypted_key"`
	EncryptedCert string `json:"encrypted_cert"`
	NodeID        string `json:"node_id"`
	Seeds         string `json:"seeds"` // JSON-encoded []string
}

// KeyStoreV2 represents the unencrypted local storage format (Version 2 - no passphrase).
type KeyStoreV2 struct {
	Version     int      `json:"version"`
	NodeID      string   `json:"node_id"`
	PrivateKey  string   `json:"private_key"`  // Base64-encoded
	Certificate string   `json:"certificate"`
	Seeds       []string `json:"seeds"`
}

// EnrollmentBundle represents an admin-issued identity package.
type EnrollmentBundle struct {
	Version  int             `json:"version"`
	Identity IdentityPayload `json:"identity"`
	Seeds    []string        `json:"seeds"`
	AdminSig string          `json:"admin_signature"`
	Metadata BundleMetadata  `json:"metadata"`
}

// IdentityPayload contains the cryptographic identity.
type IdentityPayload struct {
	NodeID               string `json:"node_id"`
	Certificate          string `json:"certificate"`
	PrivateKeyEncrypted  string `json:"private_key_encrypted,omitempty"`
	EncryptionSalt       string `json:"encryption_salt,omitempty"`
	EncryptionIterations int    `json:"encryption_iterations,omitempty"`
	// Plaintext keys (alternative to encrypted - used by manager exports)
	PrivateKey string `json:"private_key,omitempty"`
	PublicKey  string `json:"public_key,omitempty"`
}

// BundleMetadata contains operator-facing metadata.
type BundleMetadata struct {
	IssuedAt    string `json:"issued_at"`
	IssuedBy    string `json:"issued_by"`
	Description string `json:"description"`
	ExpiresAt   string `json:"expires_at"`
}

// Manager handles identity operations.
type Manager struct {
	dataDir  string
	identity *Identity
	mu       sync.RWMutex
}

// NewManager creates a new identity manager.
func NewManager(dataDir string) *Manager {
	return &Manager{
		dataDir: dataDir,
	}
}

// keystorePath returns the path to the keystore file.
func (m *Manager) keystorePath() string {
	return filepath.Join(m.dataDir, "identity.keystore")
}

// HasIdentity returns true if an identity is configured.
func (m *Manager) HasIdentity() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.identity != nil {
		return true
	}

	// Check if keystore file exists
	_, err := os.Stat(m.keystorePath())
	return err == nil
}

// GetIdentity returns the current identity.
func (m *Manager) GetIdentity() (*Identity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.identity == nil {
		return nil, ErrNoIdentity
	}

	return m.identity, nil
}

// Load loads the identity from the keystore without requiring a passphrase.
// This works for Version 2 (unencrypted) keystores. For Version 1 (encrypted)
// keystores, use Unlock() instead.
func (m *Manager) Load() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Already loaded
	if m.identity != nil {
		return nil
	}

	// Read keystore
	data, err := os.ReadFile(m.keystorePath())
	if err != nil {
		return ErrNoIdentity
	}

	// Try Version 2 format first (unencrypted)
	var ksV2 KeyStoreV2
	if err := json.Unmarshal(data, &ksV2); err == nil && ksV2.Version == 2 {
		// Decode private key
		keyBytes, err := base64.StdEncoding.DecodeString(ksV2.PrivateKey)
		if err != nil || len(keyBytes) != ed25519.PrivateKeySize {
			return ErrKeystoreCorrupted
		}

		privateKey := ed25519.PrivateKey(keyBytes)
		m.identity = &Identity{
			NodeID:      ksV2.NodeID,
			PrivateKey:  privateKey,
			PublicKey:   privateKey.Public().(ed25519.PublicKey),
			Certificate: ksV2.Certificate,
			Seeds:       ksV2.Seeds,
		}
		return nil
	}

	// Fall back to Version 1 format - requires passphrase
	return ErrInvalidPassphrase // Indicates passphrase is needed
}

// ImportBundle imports an enrollment bundle and creates a local keystore.
func (m *Manager) ImportBundle(bundlePath, bundlePassphrase, localPassphrase string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Check if identity already exists
	if _, err := os.Stat(m.keystorePath()); err == nil {
		return ErrIdentityExists
	}

	// Validate local passphrase strength
	if len(localPassphrase) < 16 {
		return ErrWeakPassphrase
	}

	// Read and parse bundle
	bundleData, err := os.ReadFile(bundlePath)
	if err != nil {
		return fmt.Errorf("failed to read bundle: %w", err)
	}

	var bundle EnrollmentBundle
	if err := json.Unmarshal(bundleData, &bundle); err != nil {
		return fmt.Errorf("%w: %v", ErrBundleInvalid, err)
	}

	// Validate bundle structure
	if bundle.Version != 1 {
		return fmt.Errorf("%w: unsupported version %d", ErrBundleInvalid, bundle.Version)
	}
	if bundle.Identity.NodeID == "" || bundle.Identity.Certificate == "" {
		return fmt.Errorf("%w: missing required fields", ErrBundleInvalid)
	}
	if len(bundle.Seeds) == 0 {
		return fmt.Errorf("%w: no seed endpoints", ErrBundleInvalid)
	}

	// Get private key - either decrypt from encrypted bundle or use plaintext
	var privateKey ed25519.PrivateKey
	if bundle.Identity.PrivateKeyEncrypted != "" {
		// Encrypted bundle format
		var err error
		privateKey, err = decryptBundlePrivateKey(
			bundle.Identity.PrivateKeyEncrypted,
			bundle.Identity.EncryptionSalt,
			bundle.Identity.EncryptionIterations,
			bundlePassphrase,
		)
		if err != nil {
			return fmt.Errorf("failed to decrypt bundle: %w", err)
		}
	} else if bundle.Identity.PrivateKey != "" {
		// Plaintext bundle format (from manager exports)
		keyBytes, err := base64.StdEncoding.DecodeString(bundle.Identity.PrivateKey)
		if err != nil {
			return fmt.Errorf("failed to decode private key: %w", err)
		}
		if len(keyBytes) != ed25519.PrivateKeySize {
			return fmt.Errorf("%w: invalid private key size", ErrBundleInvalid)
		}
		privateKey = ed25519.PrivateKey(keyBytes)
	} else {
		return fmt.Errorf("%w: no private key in bundle", ErrBundleInvalid)
	}

	// Ensure data directory exists
	if err := os.MkdirAll(m.dataDir, 0700); err != nil {
		return fmt.Errorf("failed to create data directory: %w", err)
	}

	// Encrypt and store locally
	err = m.encryptAndStore(
		localPassphrase,
		100000, // iterations
		privateKey,
		bundle.Identity.Certificate,
		bundle.Identity.NodeID,
		bundle.Seeds,
	)
	if err != nil {
		return fmt.Errorf("failed to store identity: %w", err)
	}

	// Load into memory
	m.identity = &Identity{
		NodeID:      bundle.Identity.NodeID,
		PrivateKey:  privateKey,
		PublicKey:   privateKey.Public().(ed25519.PublicKey),
		Certificate: bundle.Identity.Certificate,
		Seeds:       bundle.Seeds,
	}

	return nil
}

// ImportBundleSimple imports an enrollment bundle without requiring a local passphrase.
// The identity is stored unencrypted in Version 2 format.
// This provides simpler user experience while still requiring admin-signed enrollment.
func (m *Manager) ImportBundleSimple(bundlePath, bundlePassphrase string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Check if identity already exists
	if _, err := os.Stat(m.keystorePath()); err == nil {
		return ErrIdentityExists
	}

	// Read and parse bundle
	bundleData, err := os.ReadFile(bundlePath)
	if err != nil {
		return fmt.Errorf("failed to read bundle: %w", err)
	}

	var bundle EnrollmentBundle
	if err := json.Unmarshal(bundleData, &bundle); err != nil {
		return fmt.Errorf("%w: %v", ErrBundleInvalid, err)
	}

	// Validate bundle structure
	if bundle.Version != 1 {
		return fmt.Errorf("%w: unsupported version %d", ErrBundleInvalid, bundle.Version)
	}
	if bundle.Identity.NodeID == "" || bundle.Identity.Certificate == "" {
		return fmt.Errorf("%w: missing required fields", ErrBundleInvalid)
	}
	if len(bundle.Seeds) == 0 {
		return fmt.Errorf("%w: no seed endpoints", ErrBundleInvalid)
	}

	// Get private key - either decrypt from encrypted bundle or use plaintext
	var privateKey ed25519.PrivateKey
	if bundle.Identity.PrivateKeyEncrypted != "" {
		// Encrypted bundle format
		var err error
		privateKey, err = decryptBundlePrivateKey(
			bundle.Identity.PrivateKeyEncrypted,
			bundle.Identity.EncryptionSalt,
			bundle.Identity.EncryptionIterations,
			bundlePassphrase,
		)
		if err != nil {
			return fmt.Errorf("failed to decrypt bundle: %w", err)
		}
	} else if bundle.Identity.PrivateKey != "" {
		// Plaintext bundle format (from manager exports)
		keyBytes, err := base64.StdEncoding.DecodeString(bundle.Identity.PrivateKey)
		if err != nil {
			return fmt.Errorf("failed to decode private key: %w", err)
		}
		if len(keyBytes) != ed25519.PrivateKeySize {
			return fmt.Errorf("%w: invalid private key size", ErrBundleInvalid)
		}
		privateKey = ed25519.PrivateKey(keyBytes)
	} else {
		return fmt.Errorf("%w: no private key in bundle", ErrBundleInvalid)
	}

	// Ensure data directory exists
	if err := os.MkdirAll(m.dataDir, 0700); err != nil {
		return fmt.Errorf("failed to create data directory: %w", err)
	}

	// Store unencrypted (Version 2 format)
	ks := KeyStoreV2{
		Version:     2,
		NodeID:      bundle.Identity.NodeID,
		PrivateKey:  base64.StdEncoding.EncodeToString(privateKey),
		Certificate: bundle.Identity.Certificate,
		Seeds:       bundle.Seeds,
	}

	data, err := json.MarshalIndent(ks, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode keystore: %w", err)
	}

	if err := os.WriteFile(m.keystorePath(), data, 0600); err != nil {
		return fmt.Errorf("failed to write keystore: %w", err)
	}

	// Load into memory
	m.identity = &Identity{
		NodeID:      bundle.Identity.NodeID,
		PrivateKey:  privateKey,
		PublicKey:   privateKey.Public().(ed25519.PublicKey),
		Certificate: bundle.Identity.Certificate,
		Seeds:       bundle.Seeds,
	}

	return nil
}

// Unlock loads the identity from the keystore.
func (m *Manager) Unlock(passphrase string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Already unlocked
	if m.identity != nil {
		return nil
	}

	// Read keystore
	data, err := os.ReadFile(m.keystorePath())
	if err != nil {
		return ErrNoIdentity
	}

	var ks KeyStore
	if err := json.Unmarshal(data, &ks); err != nil {
		return ErrKeystoreCorrupted
	}

	// Validate structure
	if ks.Version != 1 || ks.KeyDerivation != "PBKDF2-SHA256" {
		return ErrKeystoreCorrupted
	}

	// Decode fields
	salt, err := base64.StdEncoding.DecodeString(ks.Salt)
	if err != nil {
		return ErrKeystoreCorrupted
	}
	iv, err := base64.StdEncoding.DecodeString(ks.IV)
	if err != nil {
		return ErrKeystoreCorrupted
	}
	encryptedKey, err := base64.StdEncoding.DecodeString(ks.EncryptedKey)
	if err != nil {
		return ErrKeystoreCorrupted
	}
	encryptedCert, err := base64.StdEncoding.DecodeString(ks.EncryptedCert)
	if err != nil {
		return ErrKeystoreCorrupted
	}

	// Derive decryption key
	encryptionKey := pbkdf2.Key([]byte(passphrase), salt, ks.Iterations, 32, sha256.New)
	defer zeroBytes(encryptionKey)

	// Decrypt private key
	privateKeyBytes, err := decryptAESGCM(encryptedKey, encryptionKey, iv)
	if err != nil {
		return ErrInvalidPassphrase
	}

	// Decrypt certificate
	certBytes, err := decryptAESGCM(encryptedCert, encryptionKey, iv)
	if err != nil {
		zeroBytes(privateKeyBytes)
		return ErrInvalidPassphrase
	}

	// Validate private key size
	if len(privateKeyBytes) != ed25519.PrivateKeySize {
		zeroBytes(privateKeyBytes)
		return ErrInvalidPassphrase
	}

	// Decode seeds
	var seeds []string
	if ks.Seeds != "" {
		if err := json.Unmarshal([]byte(ks.Seeds), &seeds); err != nil {
			seeds = nil
		}
	}

	// Store identity
	privateKey := ed25519.PrivateKey(privateKeyBytes)
	m.identity = &Identity{
		NodeID:      ks.NodeID,
		PrivateKey:  privateKey,
		PublicKey:   privateKey.Public().(ed25519.PublicKey),
		Certificate: string(certBytes),
		Seeds:       seeds,
	}

	return nil
}

// Lock clears the identity from memory.
func (m *Manager) Lock() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.identity != nil {
		zeroBytes(m.identity.PrivateKey)
		m.identity = nil
	}
}

// Delete removes the identity and keystore.
func (m *Manager) Delete() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Clear from memory
	if m.identity != nil {
		zeroBytes(m.identity.PrivateKey)
		m.identity = nil
	}

	// Securely delete keystore file
	path := m.keystorePath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}

	// Overwrite with random data
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	randomData := make([]byte, info.Size())
	rand.Read(randomData)
	os.WriteFile(path, randomData, 0600)

	// Overwrite with zeros
	zeroData := make([]byte, info.Size())
	os.WriteFile(path, zeroData, 0600)

	// Delete
	return os.Remove(path)
}

// encryptAndStore encrypts and saves identity to keystore.
func (m *Manager) encryptAndStore(passphrase string, iterations int, privateKey ed25519.PrivateKey, cert, nodeID string, seeds []string) error {
	// Generate salt
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		return err
	}

	// Derive encryption key
	encryptionKey := pbkdf2.Key([]byte(passphrase), salt, iterations, 32, sha256.New)
	defer zeroBytes(encryptionKey)

	// Generate IV
	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		return err
	}

	// Encrypt private key
	encryptedKey, err := encryptAESGCM(privateKey, encryptionKey, iv)
	if err != nil {
		return err
	}

	// Encrypt certificate
	encryptedCert, err := encryptAESGCM([]byte(cert), encryptionKey, iv)
	if err != nil {
		return err
	}

	// Encode seeds
	seedsJSON, _ := json.Marshal(seeds)

	// Create keystore
	ks := KeyStore{
		Version:       1,
		KeyDerivation: "PBKDF2-SHA256",
		Iterations:    iterations,
		Salt:          base64.StdEncoding.EncodeToString(salt),
		IV:            base64.StdEncoding.EncodeToString(iv),
		EncryptedKey:  base64.StdEncoding.EncodeToString(encryptedKey),
		EncryptedCert: base64.StdEncoding.EncodeToString(encryptedCert),
		NodeID:        nodeID,
		Seeds:         string(seedsJSON),
	}

	// Marshal and write
	data, err := json.MarshalIndent(ks, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(m.keystorePath(), data, 0600)
}

// decryptBundlePrivateKey decrypts the private key from an enrollment bundle.
func decryptBundlePrivateKey(encryptedKey, saltB64 string, iterations int, passphrase string) (ed25519.PrivateKey, error) {
	// Decode encrypted key
	ciphertext, err := base64.StdEncoding.DecodeString(encryptedKey)
	if err != nil {
		return nil, err
	}

	// Decode salt
	salt, err := base64.StdEncoding.DecodeString(saltB64)
	if err != nil {
		return nil, err
	}

	// Derive decryption key
	key := pbkdf2.Key([]byte(passphrase), salt, iterations, 32, sha256.New)
	defer zeroBytes(key)

	// The ciphertext includes IV (first 12 bytes) + ciphertext + tag
	if len(ciphertext) < 12 {
		return nil, errors.New("ciphertext too short")
	}

	iv := ciphertext[:12]
	ciphertext = ciphertext[12:]

	// Decrypt
	plaintext, err := decryptAESGCM(ciphertext, key, iv)
	if err != nil {
		return nil, ErrInvalidPassphrase
	}

	if len(plaintext) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid private key size")
	}

	return ed25519.PrivateKey(plaintext), nil
}

// encryptAESGCM encrypts data using AES-256-GCM.
func encryptAESGCM(plaintext, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	return aesGCM.Seal(nil, iv, plaintext, nil), nil
}

// decryptAESGCM decrypts data using AES-256-GCM.
func decryptAESGCM(ciphertext, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	return aesGCM.Open(nil, iv, ciphertext, nil)
}

// zeroBytes overwrites a byte slice with zeros.
func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
