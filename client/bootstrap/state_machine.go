package bootstrap

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/client/cert"
	"github.com/iRavenIO/MESHX/client/keystore"
)

// BootstrapState represents the current state of the bootstrap process.
type BootstrapState int

const (
	StateInit BootstrapState = iota
	StateDecryptKeystore
	StateVerifyBundle
	StateValidateCertificate
	StateJoinNetwork
	StateReady
	StateFailed
)

func (s BootstrapState) String() string {
	switch s {
	case StateInit:
		return "INIT"
	case StateDecryptKeystore:
		return "DECRYPT_KEYSTORE"
	case StateVerifyBundle:
		return "VERIFY_BUNDLE"
	case StateValidateCertificate:
		return "VALIDATE_CERTIFICATE"
	case StateJoinNetwork:
		return "JOIN_NETWORK"
	case StateReady:
		return "READY"
	case StateFailed:
		return "FAILED"
	default:
		return "UNKNOWN"
	}
}

// BootstrapConfig contains configuration for the bootstrap process.
type BootstrapConfig struct {
	BundlePath       string              // Path to enrollment bundle
	KeystorePath     string              // Path to encrypted keystore
	Passphrase       string              // Keystore passphrase
	AdminPublicKey   ed25519.PublicKey   // Admin public key for signature verification
	ExpectedRole     string              // Expected certificate role (e.g., "client")
	ExpectedPlatform string              // Expected platform (e.g., "linux")
	JoinTimeout      time.Duration       // Timeout for network join (default: 30s)
	MaxJoinAttempts  int                 // Max attempts to join network (default: 3)
}

// BootstrapResult contains the outcome of the bootstrap process.
type BootstrapResult struct {
	Identity      *keystore.DecryptedIdentity
	Certificate   *cert.MembershipCertificate
	Seeds         []string
	State         BootstrapState
	Error         error
	FailureReason string
}

// BootstrapStateMachine orchestrates the client bootstrap process.
type BootstrapStateMachine struct {
	config       BootstrapConfig
	currentState BootstrapState
	bundle       *EnrollmentBundle
	identity     *keystore.DecryptedIdentity
	certificate  *cert.MembershipCertificate
	lastError    error
}

// Errors
var (
	ErrBootstrapFailed      = errors.New("bootstrap failed")
	ErrInvalidState         = errors.New("invalid state transition")
	ErrKeystoreAlreadyExists = errors.New("keystore already exists (cannot initialize from bundle)")
	ErrMaxAttemptsExceeded  = errors.New("maximum join attempts exceeded")
)

// NewBootstrapStateMachine creates a new bootstrap state machine.
func NewBootstrapStateMachine(config BootstrapConfig) *BootstrapStateMachine {
	// Set defaults
	if config.JoinTimeout == 0 {
		config.JoinTimeout = 30 * time.Second
	}
	if config.MaxJoinAttempts == 0 {
		config.MaxJoinAttempts = 3
	}

	return &BootstrapStateMachine{
		config:       config,
		currentState: StateInit,
	}
}

// Run executes the bootstrap state machine.
// Returns BootstrapResult with final state and identity (if successful).
func (bsm *BootstrapStateMachine) Run() *BootstrapResult {
	for {
		switch bsm.currentState {
		case StateInit:
			bsm.transitionToVerifyBundle()

		case StateVerifyBundle:
			if err := bsm.verifyBundle(); err != nil {
				return bsm.fail(err, "bundle verification failed")
			}
			bsm.transitionToDecryptKeystore()

		case StateDecryptKeystore:
			if err := bsm.decryptKeystore(); err != nil {
				return bsm.fail(err, "keystore decryption failed")
			}
			bsm.transitionToValidateCertificate()

		case StateValidateCertificate:
			if err := bsm.validateCertificate(); err != nil {
				return bsm.fail(err, "certificate validation failed")
			}
			bsm.transitionToJoinNetwork()

		case StateJoinNetwork:
			if err := bsm.joinNetwork(); err != nil {
				return bsm.fail(err, "network join failed")
			}
			bsm.transitionToReady()

		case StateReady:
			return &BootstrapResult{
				Identity:    bsm.identity,
				Certificate: bsm.certificate,
				Seeds:       bsm.bundle.Seeds,
				State:       StateReady,
				Error:       nil,
			}

		case StateFailed:
			return &BootstrapResult{
				State:         StateFailed,
				Error:         bsm.lastError,
				FailureReason: bsm.lastError.Error(),
			}

		default:
			return bsm.fail(ErrInvalidState, "invalid state")
		}
	}
}

// transitionToVerifyBundle transitions to bundle verification state.
func (bsm *BootstrapStateMachine) transitionToVerifyBundle() {
	bsm.currentState = StateVerifyBundle
}

// transitionToDecryptKeystore transitions to keystore decryption state.
func (bsm *BootstrapStateMachine) transitionToDecryptKeystore() {
	bsm.currentState = StateDecryptKeystore
}

// transitionToValidateCertificate transitions to certificate validation state.
func (bsm *BootstrapStateMachine) transitionToValidateCertificate() {
	bsm.currentState = StateValidateCertificate
}

// transitionToJoinNetwork transitions to network join state.
func (bsm *BootstrapStateMachine) transitionToJoinNetwork() {
	bsm.currentState = StateJoinNetwork
}

// transitionToReady transitions to ready state.
func (bsm *BootstrapStateMachine) transitionToReady() {
	bsm.currentState = StateReady
}

// fail transitions to failed state with error.
func (bsm *BootstrapStateMachine) fail(err error, reason string) *BootstrapResult {
	bsm.currentState = StateFailed
	bsm.lastError = fmt.Errorf("%s: %w", reason, err)

	return &BootstrapResult{
		State:         StateFailed,
		Error:         bsm.lastError,
		FailureReason: reason,
	}
}

// verifyBundle parses and verifies the enrollment bundle.
func (bsm *BootstrapStateMachine) verifyBundle() error {
	// Parse bundle
	bundle, err := ParseBundle(bsm.config.BundlePath)
	if err != nil {
		return fmt.Errorf("failed to parse bundle: %w", err)
	}

	// Verify admin signature
	if err := VerifyBundleSignature(bundle, bsm.config.AdminPublicKey); err != nil {
		return fmt.Errorf("invalid admin signature: %w", err)
	}

	bsm.bundle = bundle
	return nil
}

// decryptKeystore decrypts the keystore or initializes from bundle.
func (bsm *BootstrapStateMachine) decryptKeystore() error {
	// Check if keystore exists
	identity, err := keystore.DecryptAndLoad(bsm.config.KeystorePath, bsm.config.Passphrase)
	if err == nil {
		// Keystore exists and decryption succeeded
		bsm.identity = identity
		return nil
	}

	// Keystore does not exist — initialize from bundle
	if bsm.bundle == nil {
		return fmt.Errorf("no bundle available for keystore initialization")
	}

	// Decrypt private key from bundle
	privateKey, err := decryptBundlePrivateKey(bsm.bundle, bsm.config.Passphrase)
	if err != nil {
		return fmt.Errorf("failed to decrypt bundle private key: %w", err)
	}

	// Create keystore from bundle
	if err := keystore.EncryptAndStore(
		bsm.config.Passphrase,
		bsm.bundle.Identity.EncryptionIterations,
		privateKey,
		bsm.bundle.Identity.Certificate,
		bsm.bundle.Identity.NodeID,
		bsm.config.KeystorePath,
	); err != nil {
		return fmt.Errorf("failed to create keystore: %w", err)
	}

	// Mark bundle as used (one-time use)
	if err := BundleOneTimeUse(bsm.config.BundlePath); err != nil {
		// Non-fatal: log warning but continue
		fmt.Printf("WARNING: failed to mark bundle as used: %v\n", err)
	}

	// Load newly created keystore
	identity, err = keystore.DecryptAndLoad(bsm.config.KeystorePath, bsm.config.Passphrase)
	if err != nil {
		return fmt.Errorf("failed to load keystore: %w", err)
	}

	bsm.identity = identity
	return nil
}

// validateCertificate parses and validates the certificate.
func (bsm *BootstrapStateMachine) validateCertificate() error {
	if bsm.identity == nil {
		return fmt.Errorf("no identity loaded")
	}

	// Parse certificate
	certificate, err := cert.ParseCertificate(bsm.identity.Certificate)
	if err != nil {
		return fmt.Errorf("failed to parse certificate: %w", err)
	}

	// Validate certificate
	if err := cert.ValidateCertificate(
		certificate,
		bsm.config.ExpectedRole,
		bsm.config.ExpectedPlatform,
		bsm.config.AdminPublicKey,
	); err != nil {
		return fmt.Errorf("certificate validation failed: %w", err)
	}

	// Check certificate status
	status := cert.CheckCertificateStatus(certificate)
	if status == cert.CertExpired {
		return cert.ErrCertificateExpired
	}
	if status == cert.CertNotYetValid {
		return cert.ErrCertificateNotYetValid
	}

	// Warn if expiring soon
	if status == cert.CertExpiringSoon {
		fmt.Printf("WARNING: Certificate expires in %v\n", cert.TimeUntilExpiry(certificate))
	}

	bsm.certificate = certificate
	return nil
}

// joinNetwork attempts to join the MESHX network using Phase 8 API.
func (bsm *BootstrapStateMachine) joinNetwork() error {
	if bsm.bundle == nil {
		return fmt.Errorf("no bundle available for network join")
	}
	if bsm.identity == nil {
		return fmt.Errorf("no identity loaded")
	}

	// Attempt to connect to seeds with bounded retries
	var lastErr error
	for attempt := 1; attempt <= bsm.config.MaxJoinAttempts; attempt++ {
		if err := ConnectToSeeds(
			bsm.bundle.Seeds,
			bsm.identity,
			bsm.config.JoinTimeout,
		); err != nil {
			lastErr = err
			fmt.Printf("Join attempt %d/%d failed: %v\n", attempt, bsm.config.MaxJoinAttempts, err)
			time.Sleep(5 * time.Second) // Backoff between attempts
			continue
		}

		// Join succeeded
		return nil
	}

	// All attempts failed
	return fmt.Errorf("%w: %v", ErrMaxAttemptsExceeded, lastErr)
}

// decryptBundlePrivateKey decrypts the private key from the enrollment bundle.
// Uses the same AES-256-GCM + PBKDF2 scheme as keystore.
func decryptBundlePrivateKey(bundle *EnrollmentBundle, passphrase string) (ed25519.PrivateKey, error) {
	// This is a simplified version — in reality, use keystore decryption logic
	// For now, assume bundle contains encrypted key in same format as keystore

	// Placeholder: In production, implement actual decryption
	// This would use the same AES-256-GCM + PBKDF2 logic from keystore package

	return nil, fmt.Errorf("bundle private key decryption not yet implemented")
}
