//go:build linux

package do

// NewNativeSecretStore returns the Linux file-based SecureStore
// (Secret Service D-Bus integration deferred to future sprint).
func NewNativeSecretStore() (SecureStore, error) {
	return NewLinuxSecretStore()
}
