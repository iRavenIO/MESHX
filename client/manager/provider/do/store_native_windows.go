//go:build windows

package do

// NewNativeSecretStore returns an error on Windows until DPAPI
// integration is implemented.
func NewNativeSecretStore() (SecureStore, error) {
	return NewWindowsSecretStore()
}
