//go:build !darwin && !linux && !windows

package do

import "errors"

// NewNativeSecretStore returns an error on unsupported platforms.
func NewNativeSecretStore() (SecureStore, error) {
	return nil, errors.New("no native secret store for this platform — use InMemoryStore for testing")
}
