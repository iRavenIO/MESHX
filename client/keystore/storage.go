package keystore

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

	"golang.org/x/crypto/pbkdf2"
)

// KeyStore represents encrypted local storage for client identity.
// Encryption: AES-256-GCM with PBKDF2-derived key.
type KeyStore struct {
	Version          int    `json:"version"`
	KeyDerivation    string `json:"key_derivation"`     // "PBKDF2-SHA256"
	Iterations       int    `json:"iterations"`         // PBKDF2 iteration count
	Salt             string `json:"salt"`               // Base64-encoded salt (32 bytes)
	IV               string `json:"iv"`                 // Base64-encoded IV (12 bytes for GCM)
	EncryptedKey     string `json:"encrypted_key"`      // Base64-encoded ciphertext + auth tag
	EncryptedCert    string `json:"encrypted_cert"`     // Base64-encoded certificate ciphertext
	NodeID           string `json:"node_id"`            // Plaintext (used for verification)
}

// DecryptedIdentity represents the decrypted client identity.
type DecryptedIdentity struct {
	PrivateKey  ed25519.PrivateKey
	Certificate string // PEM-encoded MembershipCertificate
	NodeID      string
}

// Errors
var (
	ErrInvalidPassphrase   = errors.New("invalid passphrase (decryption failed)")
	ErrKeystoreCorrupted   = errors.New("keystore file corrupted")
	ErrKeystoreExists      = errors.New("keystore already exists (will not overwrite)")
	ErrWeakPassphrase      = errors.New("passphrase too weak (minimum 16 characters)")
	ErrInvalidKeySize      = errors.New("invalid private key size")
)

// EncryptAndStore encrypts the client identity and stores it to disk.
// passphrase: User-provided passphrase for key derivation.
// iterations: PBKDF2 iteration count (recommended: 100000).
// privateKey: Ed25519 private key (64 bytes).
// certificate: PEM-encoded MembershipCertificate.
// nodeID: Node identifier (for verification).
// keystorePath: Where to save the encrypted keystore.
func EncryptAndStore(
	passphrase string,
	iterations int,
	privateKey ed25519.PrivateKey,
	certificate string,
	nodeID string,
	keystorePath string,
) error {
	// Validate inputs
	if len(passphrase) < 16 {
		return ErrWeakPassphrase
	}
	if len(privateKey) != ed25519.PrivateKeySize {
		return fmt.Errorf("%w: got %d bytes, expected %d", ErrInvalidKeySize, len(privateKey), ed25519.PrivateKeySize)
	}
	if iterations < 10000 {
		return fmt.Errorf("iteration count too low: %d (minimum 10000)", iterations)
	}

	// Check if keystore already exists (do not overwrite)
	if _, err := os.Stat(keystorePath); err == nil {
		return ErrKeystoreExists
	}

	// Generate salt (32 bytes)
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		return fmt.Errorf("failed to generate salt: %w", err)
	}

	// Derive encryption key using PBKDF2
	encryptionKey := pbkdf2.Key([]byte(passphrase), salt, iterations, 32, sha256.New)

	// Generate IV (12 bytes for GCM)
	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		return fmt.Errorf("failed to generate IV: %w", err)
	}

	// Encrypt private key
	encryptedKey, err := encryptAESGCM(privateKey, encryptionKey, iv)
	if err != nil {
		return fmt.Errorf("failed to encrypt private key: %w", err)
	}

	// Encrypt certificate
	encryptedCert, err := encryptAESGCM([]byte(certificate), encryptionKey, iv)
	if err != nil {
		return fmt.Errorf("failed to encrypt certificate: %w", err)
	}

	// Create keystore structure
	ks := KeyStore{
		Version:       1,
		KeyDerivation: "PBKDF2-SHA256",
		Iterations:    iterations,
		Salt:          base64.StdEncoding.EncodeToString(salt),
		IV:            base64.StdEncoding.EncodeToString(iv),
		EncryptedKey:  base64.StdEncoding.EncodeToString(encryptedKey),
		EncryptedCert: base64.StdEncoding.EncodeToString(encryptedCert),
		NodeID:        nodeID,
	}

	// Marshal to JSON
	data, err := json.MarshalIndent(ks, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal keystore: %w", err)
	}

	// Write to disk with restrictive permissions (0600 = rw-------)
	if err := os.WriteFile(keystorePath, data, 0600); err != nil {
		return fmt.Errorf("failed to write keystore: %w", err)
	}

	// Zero out encryption key from memory
	zeroBytes(encryptionKey)

	return nil
}

// DecryptAndLoad decrypts the keystore and returns the client identity.
// On failure, returns ErrInvalidPassphrase (do NOT expose decryption details).
func DecryptAndLoad(keystorePath string, passphrase string) (*DecryptedIdentity, error) {
	// Read keystore file
	data, err := os.ReadFile(keystorePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read keystore: %w", err)
	}

	// Parse keystore
	var ks KeyStore
	if err := json.Unmarshal(data, &ks); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrKeystoreCorrupted, err)
	}

	// Validate keystore structure
	if ks.Version != 1 {
		return nil, fmt.Errorf("unsupported keystore version: %d", ks.Version)
	}
	if ks.KeyDerivation != "PBKDF2-SHA256" {
		return nil, fmt.Errorf("unsupported key derivation: %s", ks.KeyDerivation)
	}

	// Decode fields
	salt, err := base64.StdEncoding.DecodeString(ks.Salt)
	if err != nil {
		return nil, ErrKeystoreCorrupted
	}
	iv, err := base64.StdEncoding.DecodeString(ks.IV)
	if err != nil {
		return nil, ErrKeystoreCorrupted
	}
	encryptedKey, err := base64.StdEncoding.DecodeString(ks.EncryptedKey)
	if err != nil {
		return nil, ErrKeystoreCorrupted
	}
	encryptedCert, err := base64.StdEncoding.DecodeString(ks.EncryptedCert)
	if err != nil {
		return nil, ErrKeystoreCorrupted
	}

	// Derive encryption key using PBKDF2
	encryptionKey := pbkdf2.Key([]byte(passphrase), salt, ks.Iterations, 32, sha256.New)

	// Decrypt private key
	privateKeyBytes, err := decryptAESGCM(encryptedKey, encryptionKey, iv)
	if err != nil {
		// Do NOT expose decryption error details (side-channel leakage)
		zeroBytes(encryptionKey)
		return nil, ErrInvalidPassphrase
	}

	// Decrypt certificate
	certBytes, err := decryptAESGCM(encryptedCert, encryptionKey, iv)
	if err != nil {
		zeroBytes(encryptionKey)
		zeroBytes(privateKeyBytes)
		return nil, ErrInvalidPassphrase
	}

	// Validate private key size
	if len(privateKeyBytes) != ed25519.PrivateKeySize {
		zeroBytes(encryptionKey)
		zeroBytes(privateKeyBytes)
		return nil, ErrInvalidPassphrase
	}

	// Zero out encryption key from memory
	zeroBytes(encryptionKey)

	// Construct identity
	identity := &DecryptedIdentity{
		PrivateKey:  ed25519.PrivateKey(privateKeyBytes),
		Certificate: string(certBytes),
		NodeID:      ks.NodeID,
	}

	return identity, nil
}

// WipeKeyStore securely deletes the keystore file.
// Overwrites file contents before deletion (best-effort, not guaranteed against forensics).
func WipeKeyStore(keystorePath string) error {
	// Get file size
	info, err := os.Stat(keystorePath)
	if err != nil {
		return fmt.Errorf("failed to stat keystore: %w", err)
	}

	// Overwrite with random data
	randomData := make([]byte, info.Size())
	if _, err := rand.Read(randomData); err != nil {
		return fmt.Errorf("failed to generate random data: %w", err)
	}
	if err := os.WriteFile(keystorePath, randomData, 0600); err != nil {
		return fmt.Errorf("failed to overwrite keystore: %w", err)
	}

	// Overwrite with zeros
	zeroData := make([]byte, info.Size())
	if err := os.WriteFile(keystorePath, zeroData, 0600); err != nil {
		return fmt.Errorf("failed to zero keystore: %w", err)
	}

	// Delete file
	if err := os.Remove(keystorePath); err != nil {
		return fmt.Errorf("failed to delete keystore: %w", err)
	}

	return nil
}

// encryptAESGCM encrypts plaintext using AES-256-GCM.
// Returns: ciphertext || auth_tag (16 bytes).
func encryptAESGCM(plaintext, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	ciphertext := aesGCM.Seal(nil, iv, plaintext, nil)
	return ciphertext, nil
}

// decryptAESGCM decrypts ciphertext using AES-256-GCM.
// ciphertext format: encrypted_data || auth_tag (16 bytes).
func decryptAESGCM(ciphertext, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	plaintext, err := aesGCM.Open(nil, iv, ciphertext, nil)
	if err != nil {
		return nil, err
	}

	return plaintext, nil
}

// zeroBytes overwrites a byte slice with zeros (best-effort memory clearing).
func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
