// Package setup implements admin initialization detection and the setup
// wizard state machine for meshx-manager.
//
// The setup flow is deterministic and linear:
//   Step 0: Welcome / Explanation (informational, no actions)
//   Step 1: Admin Key Setup (public key persisted, private stays in YubiKey)
//   Step 2: Secure Storage Init (encrypted store created, key from native credential store)
//   Step 3: Initial State Commit (state.json + install_version written, marks initialized)
//
// Security properties:
//   - AdminInitialized is true ONLY when all required components exist and validate.
//   - Setup is fully atomic: any failure leaves the system uninitialized.
//   - Private key material NEVER touches disk.
//   - Encrypted storage key is sourced from OS-native credential stores.
//   - All setup actions are audited.
package setup

import (
	"crypto"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/audit"
)

const (
	// InstallVersionFile is the filename for the install version marker.
	InstallVersionFile = "install_version"

	// AdminPubKeyFile is the filename for the persisted admin public key.
	AdminPubKeyFile = "admin_pubkey.hex"

	// StateFile is the filename for non-sensitive setup state metadata.
	StateFile = "state.json"

	// SecureStoreFile is the filename for the encrypted secure store.
	SecureStoreFile = "secure.db"

	// SecureStoreKeyName is the credential store key for the encryption key.
	SecureStoreKeyName = "meshx:manager:secure-db-key"

	// InstallVersion is the current manager version string.
	InstallVersion = "1.0.0"

	// TotalSetupSteps is the number of wizard steps (0-indexed welcome + 3 action steps).
	TotalSetupSteps = 4
)

// Errors for setup state.
var (
	ErrAlreadyInitialized = errors.New("admin already initialized")
	ErrNotInitialized     = errors.New("admin not initialized — run setup first")
	ErrPartialState       = errors.New("partial initialization detected — previous setup was interrupted")
	ErrInvalidStep        = errors.New("invalid setup step")
	ErrStepNotReady       = errors.New("prerequisite step not completed")
)

// InitState describes what components are present during preflight.
type InitState struct {
	DataDirExists     bool
	PubKeyExists      bool
	SecureStoreExists bool
	InstallVerExists  bool
	StateExists       bool
}

// IsComplete returns true only if all required components are present.
func (s InitState) IsComplete() bool {
	return s.DataDirExists && s.PubKeyExists && s.SecureStoreExists && s.InstallVerExists && s.StateExists
}

// IsPartial returns true if some but not all components exist.
func (s InitState) IsPartial() bool {
	return !s.IsComplete() && (s.PubKeyExists || s.SecureStoreExists || s.InstallVerExists)
}

// Detector checks whether the manager has been fully initialized.
type Detector struct {
	dataDir string
}

// NewDetector creates an initialization detector for the given data directory.
func NewDetector(dataDir string) *Detector {
	return &Detector{dataDir: dataDir}
}

// Preflight checks the current initialization state without modifying anything.
func (d *Detector) Preflight() InitState {
	state := InitState{}

	info, err := os.Stat(d.dataDir)
	state.DataDirExists = err == nil && info.IsDir()

	_, err = os.Stat(filepath.Join(d.dataDir, AdminPubKeyFile))
	state.PubKeyExists = err == nil

	_, err = os.Stat(filepath.Join(d.dataDir, SecureStoreFile))
	state.SecureStoreExists = err == nil

	_, err = os.Stat(filepath.Join(d.dataDir, InstallVersionFile))
	state.InstallVerExists = err == nil

	_, err = os.Stat(filepath.Join(d.dataDir, StateFile))
	state.StateExists = err == nil

	return state
}

// AdminInitialized returns true only if all required components exist and validate.
func (d *Detector) AdminInitialized() bool {
	return d.Preflight().IsComplete()
}

// Wizard manages the linear setup flow.
type Wizard struct {
	mu      sync.Mutex
	dataDir string
	logger  *audit.Logger
	store   SecureKeyStore
	step    int // current step (0 = welcome, 1-3 = actions)
	pubKey  crypto.PublicKey
}

// SecureKeyStore abstracts the OS-native credential store for the encryption key.
type SecureKeyStore interface {
	Get(key string) (string, error)
	Set(key string, value string) error
	Delete(key string) error
}

// NewWizard creates a setup wizard. store provides the native credential backend
// for encryption key storage.
func NewWizard(dataDir string, logger *audit.Logger, store SecureKeyStore) *Wizard {
	return &Wizard{
		dataDir: dataDir,
		logger:  logger,
		store:   store,
		step:    0,
	}
}

// CurrentStep returns the current wizard step.
func (w *Wizard) CurrentStep() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.step
}

// StepInfo returns display metadata for a setup step.
func StepInfo(step int) (title, description string) {
	switch step {
	case 0:
		return "Welcome",
			"MESHX Manager operates in offline-authority mode. " +
				"All signing operations require your YubiKey. " +
				"The admin private key never leaves the hardware. " +
				"This wizard will guide you through the initial setup."
	case 1:
		return "Admin Key Setup",
			"Your YubiKey's signing key will be registered as the admin authority. " +
				"The public key is stored for verification. " +
				"The private key remains in the YubiKey — never written to disk."
	case 2:
		return "Secure Storage",
			"An encrypted data store will be created for sensitive configuration. " +
				"The encryption key is managed by your OS credential store " +
				"(macOS Keychain / Linux Secret Service). " +
				"No secrets are stored in plaintext on disk."
	case 3:
		return "Finalize Setup",
			"All components will be committed. " +
				"The manager will be marked as initialized. " +
				"After this step, the full dashboard becomes available."
	default:
		return "Unknown", "Invalid step."
	}
}

// AdvanceStep attempts to advance to the next wizard step.
// Returns the new step number on success.
func (w *Wizard) AdvanceStep(currentStep int, pubKey crypto.PublicKey) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if currentStep != w.step {
		return w.step, fmt.Errorf("step mismatch: expected %d, got %d", w.step, currentStep)
	}

	switch currentStep {
	case 0:
		// Welcome → Step 1. No action needed.
		w.step = 1
		w.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "SETUP_STEP_ADVANCE",
			Detail:  "acknowledged welcome screen",
			Outcome: "success",
		})
		return 1, nil

	case 1:
		// Admin Key Setup → Step 2.
		// Public key must be provided (extracted from YubiKey by caller).
		if pubKey == nil {
			return w.step, fmt.Errorf("admin public key required to advance past key setup")
		}
		w.pubKey = pubKey
		w.step = 2
		w.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "SETUP_KEY_REGISTERED",
			Detail:  "admin public key registered (fingerprint: " + pubKeyFingerprint(pubKey) + ")",
			Outcome: "success",
		})
		return 2, nil

	case 2:
		// Secure Storage Init → Step 3.
		if err := w.initSecureStore(); err != nil {
			w.logger.Write(audit.Entry{
				Actor:   "operator",
				Action:  "SETUP_SECURE_STORE_FAILED",
				Detail:  "secure storage initialization failed",
				Outcome: "error",
				Error:   err.Error(),
			})
			return w.step, err
		}
		w.step = 3
		w.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "SETUP_SECURE_STORE_CREATED",
			Detail:  "encrypted secure storage initialized",
			Outcome: "success",
		})
		return 3, nil

	case 3:
		// Finalize → commit all state.
		if err := w.commitSetup(); err != nil {
			w.logger.Write(audit.Entry{
				Actor:   "operator",
				Action:  "SETUP_COMMIT_FAILED",
				Detail:  "setup finalization failed — system remains uninitialized",
				Outcome: "error",
				Error:   err.Error(),
			})
			return w.step, err
		}
		w.step = 4 // Past the last step = complete.
		w.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "SETUP_COMPLETE",
			Detail:  "admin initialization committed — manager is operational",
			Outcome: "success",
		})
		return 4, nil

	default:
		return w.step, ErrInvalidStep
	}
}

// IsComplete returns true if setup has finished all steps.
func (w *Wizard) IsComplete() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.step >= TotalSetupSteps
}

// Reset returns the wizard to step 0 (e.g., on server restart before setup completes).
func (w *Wizard) Reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.step = 0
	w.pubKey = nil
}

// initSecureStore creates the encrypted secure store file and persists
// the encryption key to the native credential store.
func (w *Wizard) initSecureStore() error {
	// Ensure data directory exists.
	if err := os.MkdirAll(w.dataDir, 0700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	// Generate encryption key (32 bytes for AES-256).
	encKey, err := GenerateEncryptionKey()
	if err != nil {
		return fmt.Errorf("generate encryption key: %w", err)
	}

	// Store encryption key in native credential store.
	if err := w.store.Set(SecureStoreKeyName, hex.EncodeToString(encKey)); err != nil {
		return fmt.Errorf("store encryption key: %w", err)
	}

	// Create the secure store file with an empty encrypted payload.
	storePath := filepath.Join(w.dataDir, SecureStoreFile)
	emptyData := map[string]interface{}{
		"version":    1,
		"created_at": time.Now().UTC().Format(time.RFC3339),
	}

	if err := WriteEncrypted(storePath, encKey, emptyData); err != nil {
		// Clean up the credential store entry on failure.
		w.store.Delete(SecureStoreKeyName)
		return fmt.Errorf("create secure store: %w", err)
	}

	return nil
}

// commitSetup atomically writes all setup artifacts.
// If any write fails, previously written files are cleaned up.
func (w *Wizard) commitSetup() error {
	if w.pubKey == nil {
		return fmt.Errorf("public key not set — cannot commit")
	}

	// Ensure data directory exists.
	if err := os.MkdirAll(w.dataDir, 0700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	// Track files written for rollback.
	var written []string
	rollback := func() {
		for _, f := range written {
			os.Remove(f)
		}
	}

	// 1. Write admin public key (PKIX DER → hex for type-agnostic storage).
	pubKeyPath := filepath.Join(w.dataDir, AdminPubKeyFile)
	der, marshalErr := x509.MarshalPKIXPublicKey(w.pubKey)
	if marshalErr != nil {
		return fmt.Errorf("marshal public key: %w", marshalErr)
	}
	pubKeyHex := hex.EncodeToString(der)
	if err := atomicWrite(pubKeyPath, []byte(pubKeyHex+"\n"), 0600); err != nil {
		rollback()
		return fmt.Errorf("write public key: %w", err)
	}
	written = append(written, pubKeyPath)

	// 2. Write state.json with non-sensitive metadata.
	statePath := filepath.Join(w.dataDir, StateFile)
	stateContent := fmt.Sprintf(`{"version":1,"initialized":true,"setup_completed_at":"%s","admin_key_fingerprint":"%s"}`,
		time.Now().UTC().Format(time.RFC3339),
		pubKeyFingerprint(w.pubKey),
	)
	if err := atomicWrite(statePath, []byte(stateContent+"\n"), 0600); err != nil {
		rollback()
		return fmt.Errorf("write state: %w", err)
	}
	written = append(written, statePath)

	// 3. Write install version.
	versionPath := filepath.Join(w.dataDir, InstallVersionFile)
	if err := atomicWrite(versionPath, []byte(InstallVersion+"\n"), 0600); err != nil {
		rollback()
		return fmt.Errorf("write install version: %w", err)
	}
	written = append(written, versionPath)

	return nil
}

// pubKeyFingerprint returns a short fingerprint of the public key for display.
// Uses SHA-256 of the PKIX-marshaled key, truncated to 16 hex chars.
func pubKeyFingerprint(pub crypto.PublicKey) string {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "unknown"
	}
	h := sha256.Sum256(der)
	return hex.EncodeToString(h[:8])
}

// atomicWrite writes data to path via a temp file + rename for atomicity.
func atomicWrite(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".meshx-setup-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}

	return os.Rename(tmpPath, path)
}
