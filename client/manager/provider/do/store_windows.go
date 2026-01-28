//go:build windows

package do

import (
	"context"
	"errors"
)

// WindowsSecretStore is a placeholder for DPAPI-backed credential
// storage on Windows. Full implementation deferred to Sprint 3.
type WindowsSecretStore struct{}

// NewWindowsSecretStore returns an error on Windows until DPAPI
// integration is implemented.
func NewWindowsSecretStore() (*WindowsSecretStore, error) {
	return nil, errors.New("windows DPAPI secret store not yet implemented — use InMemoryStore for testing")
}

func (s *WindowsSecretStore) GetSecret(_ context.Context, _ string) (string, error) {
	return "", errors.New("not implemented")
}

func (s *WindowsSecretStore) SetSecret(_ context.Context, _, _ string) error {
	return errors.New("not implemented")
}

func (s *WindowsSecretStore) DeleteSecret(_ context.Context, _ string) error {
	return errors.New("not implemented")
}
