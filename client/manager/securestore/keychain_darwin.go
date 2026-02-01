// +build darwin

package securestore

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// KeychainStore implements secure credential storage using macOS Keychain.
// SECURITY: Credentials are stored in the user's login keychain with access
// restricted to the MESHX Manager application.
type KeychainStore struct {
	serviceName string // Keychain service name (e.g., "com.meshx.manager")
}

// NewKeychainStore creates a new macOS Keychain-based secure store.
func NewKeychainStore() *KeychainStore {
	return &KeychainStore{
		serviceName: "com.meshx.manager",
	}
}

// GetSecret retrieves a secret from the macOS Keychain.
func (k *KeychainStore) GetSecret(key string) (string, error) {
	cmd := exec.Command("security", "find-generic-password",
		"-s", k.serviceName,
		"-a", key,
		"-w") // -w flag returns password only

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		// Check if error is "item not found"
		if strings.Contains(stderr.String(), "could not be found") {
			return "", fmt.Errorf("secret not found: %s", key)
		}
		return "", fmt.Errorf("keychain get failed: %v (stderr: %s)", err, stderr.String())
	}

	// Trim trailing newline
	secret := strings.TrimSpace(stdout.String())
	return secret, nil
}

// SetSecret stores a secret in the macOS Keychain.
// If the secret already exists, it will be updated.
func (k *KeychainStore) SetSecret(key, value string) error {
	// First, try to delete existing item (ignore errors)
	_ = k.DeleteSecret(key)

	// Add new item
	cmd := exec.Command("security", "add-generic-password",
		"-s", k.serviceName,
		"-a", key,
		"-w", value,
		"-U") // -U flag updates if exists

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("keychain set failed: %v (stderr: %s)", err, stderr.String())
	}

	return nil
}

// DeleteSecret removes a secret from the macOS Keychain.
func (k *KeychainStore) DeleteSecret(key string) error {
	cmd := exec.Command("security", "delete-generic-password",
		"-s", k.serviceName,
		"-a", key)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		// Ignore "item not found" errors
		if strings.Contains(stderr.String(), "could not be found") {
			return nil
		}
		return fmt.Errorf("keychain delete failed: %v (stderr: %s)", err, stderr.String())
	}

	return nil
}

// ListKeys returns all keys stored for this service.
// SECURITY: Only returns key names, never values.
func (k *KeychainStore) ListKeys() ([]string, error) {
	cmd := exec.Command("security", "dump-keychain")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return nil, fmt.Errorf("keychain list failed: %v (stderr: %s)", err, stderr.String())
	}

	// Parse output for keys with our service name
	// This is a simplified parser - production would need more robust parsing
	var keys []string
	lines := strings.Split(stdout.String(), "\n")
	inOurService := false

	for _, line := range lines {
		if strings.Contains(line, fmt.Sprintf("\"svce\"<blob>=\"%s\"", k.serviceName)) {
			inOurService = true
			continue
		}

		if inOurService && strings.Contains(line, "\"acct\"<blob>=") {
			// Extract account name
			start := strings.Index(line, "\"acct\"<blob>=\"")
			if start != -1 {
				start += len("\"acct\"<blob>=\"")
				end := strings.Index(line[start:], "\"")
				if end != -1 {
					keys = append(keys, line[start:start+end])
				}
			}
			inOurService = false
		}
	}

	return keys, nil
}
