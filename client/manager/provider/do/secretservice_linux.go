//go:build linux

package do

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// LinuxSecretStore implements SecureStore using a file-based fallback
// with restricted permissions (0600). A full Secret Service (D-Bus)
// integration is deferred to a future sprint; this provides the
// correct interface and security posture for non-keychain platforms.
type LinuxSecretStore struct {
	mu   sync.Mutex
	dir  string // e.g. ~/.config/meshx-manager/secrets
}

// NewLinuxSecretStore returns a LinuxSecretStore writing to
// $XDG_CONFIG_HOME/meshx-manager/secrets (or ~/.config/... fallback).
func NewLinuxSecretStore() (*LinuxSecretStore, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home: %w", err)
		}
		base = filepath.Join(home, ".config")
	}
	dir := filepath.Join(base, "meshx-manager", "secrets")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create secret dir: %w", err)
	}
	return &LinuxSecretStore{dir: dir}, nil
}

func (s *LinuxSecretStore) keyPath(key string) string {
	// Sanitize key to a safe filename (replace : and / with _).
	safe := strings.NewReplacer(":", "_", "/", "_").Replace(key)
	return filepath.Join(s.dir, safe)
}

func (s *LinuxSecretStore) GetSecret(_ context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.keyPath(key))
	if os.IsNotExist(err) {
		return "", nil // not found → empty
	}
	if err != nil {
		return "", fmt.Errorf("read secret %s: %w", key, err)
	}
	return string(data), nil
}

func (s *LinuxSecretStore) SetSecret(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return os.WriteFile(s.keyPath(key), []byte(value), 0600)
}

func (s *LinuxSecretStore) DeleteSecret(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := os.Remove(s.keyPath(key))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
