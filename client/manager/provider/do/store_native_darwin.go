//go:build darwin

package do

// NewNativeSecretStore returns the macOS Keychain-backed SecureStore.
func NewNativeSecretStore() (SecureStore, error) {
	return NewKeychainStore(), nil
}
