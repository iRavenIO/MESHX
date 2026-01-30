package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// CredentialStore manages encrypted credential storage.
// For production, this should be replaced with OS keychain integration.
type CredentialStore struct {
	mu      sync.RWMutex
	dataDir string
	key     []byte
}

// NewCredentialStore creates a new credential store.
func NewCredentialStore(dataDir string) (*CredentialStore, error) {
	credDir := filepath.Join(dataDir, "credentials")
	if err := os.MkdirAll(credDir, 0700); err != nil {
		return nil, fmt.Errorf("create credentials dir: %w", err)
	}

	// Derive encryption key from machine-specific info
	// In production, use a proper key management system
	key := deriveKey(dataDir)

	return &CredentialStore{
		dataDir: credDir,
		key:     key,
	}, nil
}

// deriveKey derives an encryption key from machine-specific data.
func deriveKey(dataDir string) []byte {
	// Use data directory path as seed (not secure, but works for local-only access)
	// In production, use a proper key derivation from secure storage
	h := sha256.Sum256([]byte(dataDir + "-meshx-credentials"))
	return h[:]
}

// Credentials represents stored credentials for a provider.
type Credentials struct {
	Token     string `json:"token,omitempty"`
	AccessKey string `json:"access_key,omitempty"`
	SecretKey string `json:"secret_key,omitempty"`
	Region    string `json:"region,omitempty"`
	Extra     string `json:"extra,omitempty"` // For GCP JSON credentials
}

// Store stores credentials for a provider account.
func (s *CredentialStore) Store(accountID string, creds Credentials) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.Marshal(creds)
	if err != nil {
		return fmt.Errorf("marshal credentials: %w", err)
	}

	encrypted, err := s.encrypt(data)
	if err != nil {
		return fmt.Errorf("encrypt credentials: %w", err)
	}

	path := filepath.Join(s.dataDir, accountID+".enc")
	if err := os.WriteFile(path, encrypted, 0600); err != nil {
		return fmt.Errorf("write credentials: %w", err)
	}

	return nil
}

// Get retrieves credentials for a provider account.
func (s *CredentialStore) Get(accountID string) (*Credentials, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	path := filepath.Join(s.dataDir, accountID+".enc")
	encrypted, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read credentials: %w", err)
	}

	data, err := s.decrypt(encrypted)
	if err != nil {
		return nil, fmt.Errorf("decrypt credentials: %w", err)
	}

	var creds Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("unmarshal credentials: %w", err)
	}

	return &creds, nil
}

// Delete deletes credentials for a provider account.
func (s *CredentialStore) Delete(accountID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := filepath.Join(s.dataDir, accountID+".enc")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete credentials: %w", err)
	}

	return nil
}

// encrypt encrypts data using AES-GCM.
func (s *CredentialStore) encrypt(plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

// decrypt decrypts data using AES-GCM.
func (s *CredentialStore) decrypt(ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, errors.New("ciphertext too short")
	}

	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}

	return plaintext, nil
}

// GetToken returns a simple token string for providers that use single token auth.
func (s *CredentialStore) GetToken(accountID string) (string, error) {
	creds, err := s.Get(accountID)
	if err != nil {
		return "", err
	}
	if creds == nil {
		return "", nil
	}

	// For AWS, combine access key and secret key
	if creds.AccessKey != "" && creds.SecretKey != "" {
		return creds.AccessKey + ":" + creds.SecretKey, nil
	}

	return creds.Token, nil
}

// StoreToken stores a simple token for providers that use single token auth.
func (s *CredentialStore) StoreToken(accountID, token string) error {
	return s.Store(accountID, Credentials{Token: token})
}

// StoreAWSCredentials stores AWS credentials.
func (s *CredentialStore) StoreAWSCredentials(accountID, accessKey, secretKey, region string) error {
	return s.Store(accountID, Credentials{
		AccessKey: accessKey,
		SecretKey: secretKey,
		Region:    region,
	})
}

// GetAWSCredentials retrieves AWS credentials.
func (s *CredentialStore) GetAWSCredentials(accountID string) (accessKey, secretKey, region string, err error) {
	creds, err := s.Get(accountID)
	if err != nil {
		return "", "", "", err
	}
	if creds == nil {
		return "", "", "", nil
	}
	return creds.AccessKey, creds.SecretKey, creds.Region, nil
}

// MaskToken returns a masked version of a token for display.
func MaskToken(token string) string {
	if len(token) <= 8 {
		return "****"
	}
	return token[:4] + "..." + token[len(token)-4:]
}

// GenerateToken generates a random token.
func GenerateToken(length int) (string, error) {
	bytes := make([]byte, length)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}
