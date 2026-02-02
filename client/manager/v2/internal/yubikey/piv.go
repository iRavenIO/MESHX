// Package yubikey provides YubiKey PIV authentication for MESHX Manager.
package yubikey

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/go-piv/piv-go/piv"
)

// Common errors
var (
	ErrNoYubiKey          = errors.New("no YubiKey detected")
	ErrNoSigningKey       = errors.New("no supported signing key present in slot 9C")
	ErrInvalidPIN         = errors.New("invalid PIN")
	ErrPINLocked          = errors.New("PIN is locked (too many failed attempts)")
	ErrPINBlockedCached   = errors.New("PIN state is stale - restart pcscd and reinsert YubiKey")
	ErrTouchTimeout       = errors.New("touch timeout - user did not touch YubiKey")
	ErrInvalidSignature   = errors.New("signature verification failed")
	ErrUnsupportedKeyType = errors.New("unsupported key type (only ECDSA P-256 and Ed25519 supported)")
	ErrChallengeMismatch  = errors.New("challenge mismatch")
)

// DeviceStatus represents the current state of YubiKey detection.
type DeviceStatus int

const (
	// DeviceStatusAbsent means no YubiKey is connected.
	DeviceStatusAbsent DeviceStatus = iota
	// DeviceStatusPresent means a YubiKey is connected with a valid signing key.
	DeviceStatusPresent
	// DeviceStatusNoKey means a YubiKey is connected but has no signing key in slot 9C.
	DeviceStatusNoKey
)

// String returns a human-readable description of the device status.
func (s DeviceStatus) String() string {
	switch s {
	case DeviceStatusAbsent:
		return "No YubiKey detected"
	case DeviceStatusPresent:
		return "YubiKey detected with signing key"
	case DeviceStatusNoKey:
		return "YubiKey detected but no signing key present"
	default:
		return "Unknown status"
	}
}

// KeyInfo contains information about the signing key.
type KeyInfo struct {
	// Fingerprint is the SHA-256 hash of the PKIX-encoded public key (hex).
	Fingerprint string
	// Algorithm is the key algorithm ("ECDSA-P256" or "Ed25519").
	Algorithm string
	// Serial is the YubiKey serial number.
	Serial uint32
	// Version is the YubiKey firmware version.
	Version string
}

// ChallengeResult contains the result of a challenge-response operation.
type ChallengeResult struct {
	// Success indicates if the signature was valid.
	Success bool
	// KeyInfo contains information about the key used (if successful).
	KeyInfo *KeyInfo
	// Error contains the error message (if failed).
	Error string
	// FailureReason is a machine-readable failure code.
	FailureReason string
}

// PIVAuth handles YubiKey PIV authentication.
type PIVAuth struct {
	mu sync.Mutex

	// TouchTimeout is the maximum time to wait for touch.
	TouchTimeout time.Duration

	// challengeStore maps challenge tokens to their data.
	challengeStore map[string]*pendingChallenge
	challengeMu    sync.RWMutex
}

type pendingChallenge struct {
	nonce     []byte
	createdAt time.Time
	expiresAt time.Time
}

// NewPIVAuth creates a new PIVAuth instance.
func NewPIVAuth() *PIVAuth {
	return &PIVAuth{
		TouchTimeout:   30 * time.Second,
		challengeStore: make(map[string]*pendingChallenge),
	}
}

// DetectDevice checks if a YubiKey is connected and has a signing key.
func (p *PIVAuth) DetectDevice() (DeviceStatus, *KeyInfo, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	cards, err := piv.Cards()
	if err != nil {
		return DeviceStatusAbsent, nil, fmt.Errorf("failed to list smart cards: %w", err)
	}

	if len(cards) == 0 {
		return DeviceStatusAbsent, nil, nil
	}

	// Try to open the first YubiKey
	var yk *piv.YubiKey
	for _, card := range cards {
		yk, err = piv.Open(card)
		if err == nil {
			break
		}
	}
	if yk == nil {
		return DeviceStatusAbsent, nil, nil
	}
	defer yk.Close()

	// Get device info
	serial, _ := yk.Serial()
	version := yk.Version()

	// Check for key in slot 9A (Authentication) - preferred for login
	// Fall back to slot 9C (Digital Signature) if 9A is empty
	cert, err := yk.Certificate(piv.SlotAuthentication)
	if err != nil {
		// Try slot 9C as fallback
		cert, err = yk.Certificate(piv.SlotSignature)
		if err != nil {
			// No certificate in either slot
			return DeviceStatusNoKey, nil, nil
		}
	}

	// Validate key type
	keyInfo, err := extractKeyInfo(cert.PublicKey, serial, version)
	if err != nil {
		return DeviceStatusNoKey, nil, nil
	}

	return DeviceStatusPresent, keyInfo, nil
}

// GenerateChallenge creates a new challenge for authentication.
// Returns a challenge token that must be passed to VerifyChallenge.
func (p *PIVAuth) GenerateChallenge() (token string, challenge []byte, err error) {
	// Generate 32-byte random nonce
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return "", nil, fmt.Errorf("failed to generate nonce: %w", err)
	}

	// Generate token for tracking
	tokenBytes := make([]byte, 16)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", nil, fmt.Errorf("failed to generate token: %w", err)
	}
	token = fmt.Sprintf("%x", tokenBytes)

	// Store challenge
	p.challengeMu.Lock()
	p.challengeStore[token] = &pendingChallenge{
		nonce:     nonce,
		createdAt: time.Now(),
		expiresAt: time.Now().Add(2 * time.Minute),
	}
	p.challengeMu.Unlock()

	// Clean up old challenges
	go p.cleanupChallenges()

	return token, nonce, nil
}

// VerifyChallenge verifies a signed challenge using the YubiKey.
// The PIN is required to access the signing key in slot 9C.
// This will block waiting for touch (up to TouchTimeout).
func (p *PIVAuth) VerifyChallenge(token string, pin string) (*ChallengeResult, error) {
	// Retrieve and remove the challenge
	p.challengeMu.Lock()
	pending, exists := p.challengeStore[token]
	if exists {
		delete(p.challengeStore, token)
	}
	p.challengeMu.Unlock()

	if !exists {
		return &ChallengeResult{
			Success:       false,
			Error:         "invalid or expired challenge token",
			FailureReason: "INVALID_TOKEN",
		}, nil
	}

	if time.Now().After(pending.expiresAt) {
		return &ChallengeResult{
			Success:       false,
			Error:         "challenge expired",
			FailureReason: "CHALLENGE_EXPIRED",
		}, nil
	}

	// Perform the actual YubiKey operation
	return p.signAndVerify(pending.nonce, pin)
}

// signAndVerify performs the actual signing operation on the YubiKey.
func (p *PIVAuth) signAndVerify(challenge []byte, pin string) (*ChallengeResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	// Open YubiKey
	cards, err := piv.Cards()
	if err != nil || len(cards) == 0 {
		return &ChallengeResult{
			Success:       false,
			Error:         "no YubiKey detected",
			FailureReason: "NO_DEVICE",
		}, nil
	}

	var yk *piv.YubiKey
	for _, card := range cards {
		yk, err = piv.Open(card)
		if err == nil {
			break
		}
	}
	if yk == nil {
		return &ChallengeResult{
			Success:       false,
			Error:         "failed to open YubiKey",
			FailureReason: "DEVICE_ERROR",
		}, nil
	}
	defer yk.Close()

	// Get certificate and public key from slot 9A (Authentication) or 9C (Signature)
	slot := piv.SlotAuthentication
	cert, err := yk.Certificate(slot)
	if err != nil {
		// Try slot 9C as fallback
		slot = piv.SlotSignature
		cert, err = yk.Certificate(slot)
		if err != nil {
			return &ChallengeResult{
				Success:       false,
				Error:         "no signing key in slot 9A or 9C",
				FailureReason: "NO_KEY",
			}, nil
		}
	}

	// Get device info for key info
	serial, _ := yk.Serial()
	version := yk.Version()

	keyInfo, err := extractKeyInfo(cert.PublicKey, serial, version)
	if err != nil {
		return &ChallengeResult{
			Success:       false,
			Error:         err.Error(),
			FailureReason: "UNSUPPORTED_KEY",
		}, nil
	}

	// Get private key handle with PIN
	auth := piv.KeyAuth{
		PIN: pin,
	}

	priv, err := yk.PrivateKey(slot, cert.PublicKey, auth)
	if err != nil {
		// Check for PIN errors
		if isPINError(err) {
			retries := getPINRetries(yk)

			// Check for stale cached "blocked" state (error 6983 with retries available)
			// This happens when pcscd caches an old blocked state after PIN was unlocked
			if isBlockedError(err) && retries > 0 {
				return &ChallengeResult{
					Success:       false,
					Error:         "YubiKey state is stale. Please: 1) Run 'sudo pkill pcscd' 2) Unplug and reinsert YubiKey 3) Try again",
					FailureReason: "PIN_BLOCKED_CACHED",
				}, nil
			}

			if retries == 0 {
				return &ChallengeResult{
					Success:       false,
					Error:         "PIN is locked",
					FailureReason: "PIN_LOCKED",
				}, nil
			}
			return &ChallengeResult{
				Success:       false,
				Error:         fmt.Sprintf("invalid PIN (%d attempts remaining)", retries),
				FailureReason: "PIN_INVALID",
			}, nil
		}
		return &ChallengeResult{
			Success:       false,
			Error:         "failed to access private key: " + err.Error(),
			FailureReason: "KEY_ACCESS_ERROR",
		}, nil
	}

	// Sign the challenge (this will require touch if configured)
	signer, ok := priv.(crypto.Signer)
	if !ok {
		return &ChallengeResult{
			Success:       false,
			Error:         "private key does not support signing",
			FailureReason: "KEY_ERROR",
		}, nil
	}

	// For ECDSA, we sign the hash; for Ed25519, we sign raw
	var signature []byte
	switch pub := cert.PublicKey.(type) {
	case *ecdsa.PublicKey:
		hash := sha256.Sum256(challenge)
		signature, err = signer.Sign(rand.Reader, hash[:], crypto.SHA256)
	case ed25519.PublicKey:
		signature, err = signer.Sign(rand.Reader, challenge, crypto.Hash(0))
	default:
		return &ChallengeResult{
			Success:       false,
			Error:         fmt.Sprintf("unsupported key type: %T", pub),
			FailureReason: "UNSUPPORTED_KEY",
		}, nil
	}

	if err != nil {
		// Check for touch timeout
		if isTouchTimeout(err) {
			return &ChallengeResult{
				Success:       false,
				Error:         "touch timeout - please touch your YubiKey",
				FailureReason: "TOUCH_TIMEOUT",
			}, nil
		}
		return &ChallengeResult{
			Success:       false,
			Error:         "signing failed: " + err.Error(),
			FailureReason: "SIGN_ERROR",
		}, nil
	}

	// Verify the signature
	valid := verifySignature(cert.PublicKey, challenge, signature)
	if !valid {
		return &ChallengeResult{
			Success:       false,
			Error:         "signature verification failed",
			FailureReason: "VERIFY_FAILED",
		}, nil
	}

	return &ChallengeResult{
		Success: true,
		KeyInfo: keyInfo,
	}, nil
}

// AuthorityChallenge performs a challenge-response for authority actions.
// This is similar to login but used for sensitive operations.
func (p *PIVAuth) AuthorityChallenge(pin string) (*ChallengeResult, error) {
	// Generate a fresh challenge
	challenge := make([]byte, 32)
	if _, err := rand.Read(challenge); err != nil {
		return nil, fmt.Errorf("failed to generate challenge: %w", err)
	}

	return p.signAndVerify(challenge, pin)
}

// extractKeyInfo extracts key information from a public key.
func extractKeyInfo(pub crypto.PublicKey, serial uint32, version piv.Version) (*KeyInfo, error) {
	var algorithm string

	switch pub.(type) {
	case *ecdsa.PublicKey:
		algorithm = "ECDSA-P256"
	case ed25519.PublicKey:
		algorithm = "Ed25519"
	default:
		return nil, ErrUnsupportedKeyType
	}

	// Compute fingerprint using PKIX encoding
	pkix, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal public key: %w", err)
	}
	fp := sha256.Sum256(pkix)

	return &KeyInfo{
		Fingerprint: fmt.Sprintf("%x", fp),
		Algorithm:   algorithm,
		Serial:      serial,
		Version:     fmt.Sprintf("%d.%d.%d", version.Major, version.Minor, version.Patch),
	}, nil
}

// verifySignature verifies a signature against a public key.
func verifySignature(pub crypto.PublicKey, data, signature []byte) bool {
	switch p := pub.(type) {
	case *ecdsa.PublicKey:
		// For ECDSA, verify over SHA-256(challenge)
		hash := sha256.Sum256(data)

		// Parse ASN.1 signature
		var sig struct{ R, S *big.Int }
		if _, err := asn1.Unmarshal(signature, &sig); err != nil {
			return false
		}
		return ecdsa.Verify(p, hash[:], sig.R, sig.S)

	case ed25519.PublicKey:
		// For Ed25519, verify over raw challenge
		return ed25519.Verify(p, data, signature)

	default:
		return false
	}
}

// isPINError checks if an error is a PIN-related error.
func isPINError(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return contains(errStr, "pin") || contains(errStr, "PIN") ||
		contains(errStr, "authentication") || contains(errStr, "6983") ||
		contains(errStr, "6982") || contains(errStr, "63c")
}

// isBlockedError checks if an error is specifically the "authentication method blocked" error (6983).
// This error can occur due to stale pcscd cache even when the PIN has been unlocked.
func isBlockedError(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return contains(errStr, "6983") || contains(errStr, "blocked")
}

// isTouchTimeout checks if an error is a touch timeout.
func isTouchTimeout(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return contains(errStr, "timeout") || contains(errStr, "touch") ||
		contains(errStr, "6985")
}

// getPINRetries returns the number of PIN retries remaining.
func getPINRetries(yk *piv.YubiKey) int {
	retries, _ := yk.Retries()
	return retries
}

// contains checks if s contains substr (case-insensitive would be better but keeping simple).
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsAt(s, substr, 0))
}

func containsAt(s, substr string, start int) bool {
	for i := start; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// cleanupChallenges removes expired challenges.
func (p *PIVAuth) cleanupChallenges() {
	p.challengeMu.Lock()
	defer p.challengeMu.Unlock()

	now := time.Now()
	for token, challenge := range p.challengeStore {
		if now.After(challenge.expiresAt) {
			delete(p.challengeStore, token)
		}
	}
}

// GetPINRetries returns the number of PIN retries remaining.
func (p *PIVAuth) GetPINRetries() (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	cards, err := piv.Cards()
	if err != nil || len(cards) == 0 {
		return 0, ErrNoYubiKey
	}

	var yk *piv.YubiKey
	for _, card := range cards {
		yk, err = piv.Open(card)
		if err == nil {
			break
		}
	}
	if yk == nil {
		return 0, ErrNoYubiKey
	}
	defer yk.Close()

	retries, err := yk.Retries()
	if err != nil {
		return 0, err
	}
	return retries, nil
}

// SignResult contains the result of a signing operation.
type SignResult struct {
	// Signature is the raw signature bytes.
	Signature []byte
	// KeyInfo contains information about the key used.
	KeyInfo *KeyInfo
	// Error contains the error message (if failed).
	Error string
	// FailureReason is a machine-readable failure code.
	FailureReason string
}

// SignData signs arbitrary data using the YubiKey.
// The PIN is required to access the signing key.
// This will block waiting for touch (up to TouchTimeout).
func (p *PIVAuth) SignData(data []byte, pin string) (*SignResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	// Open YubiKey
	cards, err := piv.Cards()
	if err != nil || len(cards) == 0 {
		return &SignResult{
			Error:         "no YubiKey detected",
			FailureReason: "NO_DEVICE",
		}, nil
	}

	var yk *piv.YubiKey
	for _, card := range cards {
		yk, err = piv.Open(card)
		if err == nil {
			break
		}
	}
	if yk == nil {
		return &SignResult{
			Error:         "failed to open YubiKey",
			FailureReason: "DEVICE_ERROR",
		}, nil
	}
	defer yk.Close()

	// Get certificate and public key from slot 9A (Authentication) or 9C (Signature)
	slot := piv.SlotAuthentication
	cert, err := yk.Certificate(slot)
	if err != nil {
		// Try slot 9C as fallback
		slot = piv.SlotSignature
		cert, err = yk.Certificate(slot)
		if err != nil {
			return &SignResult{
				Error:         "no signing key in slot 9A or 9C",
				FailureReason: "NO_KEY",
			}, nil
		}
	}

	// Get device info for key info
	serial, _ := yk.Serial()
	version := yk.Version()

	keyInfo, err := extractKeyInfo(cert.PublicKey, serial, version)
	if err != nil {
		return &SignResult{
			Error:         err.Error(),
			FailureReason: "UNSUPPORTED_KEY",
		}, nil
	}

	// Get private key handle with PIN
	auth := piv.KeyAuth{
		PIN: pin,
	}

	priv, err := yk.PrivateKey(slot, cert.PublicKey, auth)
	if err != nil {
		// Check for PIN errors
		if isPINError(err) {
			retries := getPINRetries(yk)

			// Check for stale cached "blocked" state (error 6983 with retries available)
			if isBlockedError(err) && retries > 0 {
				return &SignResult{
					Error:         "YubiKey state is stale. Please: 1) Run 'sudo pkill pcscd' 2) Unplug and reinsert YubiKey 3) Try again",
					FailureReason: "PIN_BLOCKED_CACHED",
				}, nil
			}

			if retries == 0 {
				return &SignResult{
					Error:         "PIN is locked",
					FailureReason: "PIN_LOCKED",
				}, nil
			}
			return &SignResult{
				Error:         fmt.Sprintf("invalid PIN (%d attempts remaining)", retries),
				FailureReason: "PIN_INVALID",
			}, nil
		}
		return &SignResult{
			Error:         "failed to access private key: " + err.Error(),
			FailureReason: "KEY_ACCESS_ERROR",
		}, nil
	}

	// Sign the data (this will require touch if configured)
	signer, ok := priv.(crypto.Signer)
	if !ok {
		return &SignResult{
			Error:         "private key does not support signing",
			FailureReason: "KEY_ERROR",
		}, nil
	}

	// For ECDSA, we sign the hash; for Ed25519, we sign raw
	var signature []byte
	switch pub := cert.PublicKey.(type) {
	case *ecdsa.PublicKey:
		hash := sha256.Sum256(data)
		signature, err = signer.Sign(rand.Reader, hash[:], crypto.SHA256)
	case ed25519.PublicKey:
		signature, err = signer.Sign(rand.Reader, data, crypto.Hash(0))
	default:
		return &SignResult{
			Error:         fmt.Sprintf("unsupported key type: %T", pub),
			FailureReason: "UNSUPPORTED_KEY",
		}, nil
	}

	if err != nil {
		// Check for touch timeout
		if isTouchTimeout(err) {
			return &SignResult{
				Error:         "touch timeout - please touch your YubiKey",
				FailureReason: "TOUCH_TIMEOUT",
			}, nil
		}
		return &SignResult{
			Error:         "signing failed: " + err.Error(),
			FailureReason: "SIGN_ERROR",
		}, nil
	}

	return &SignResult{
		Signature: signature,
		KeyInfo:   keyInfo,
	}, nil
}

// GetPublicKey retrieves the public key from the YubiKey without requiring PIN.
// This is useful for key registration without performing a signature.
func (p *PIVAuth) GetPublicKey() ([]byte, *KeyInfo, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	cards, err := piv.Cards()
	if err != nil || len(cards) == 0 {
		return nil, nil, ErrNoYubiKey
	}

	var yk *piv.YubiKey
	for _, card := range cards {
		yk, err = piv.Open(card)
		if err == nil {
			break
		}
	}
	if yk == nil {
		return nil, nil, ErrNoYubiKey
	}
	defer yk.Close()

	// Get certificate from slot 9A (Authentication) or 9C (Signature)
	cert, err := yk.Certificate(piv.SlotAuthentication)
	if err != nil {
		cert, err = yk.Certificate(piv.SlotSignature)
		if err != nil {
			return nil, nil, ErrNoSigningKey
		}
	}

	serial, _ := yk.Serial()
	version := yk.Version()

	keyInfo, err := extractKeyInfo(cert.PublicKey, serial, version)
	if err != nil {
		return nil, nil, err
	}

	// Extract raw public key bytes
	var pubKeyBytes []byte
	switch pub := cert.PublicKey.(type) {
	case *ecdsa.PublicKey:
		// For ECDSA P-256, use uncompressed point format
		pubKeyBytes = append([]byte{0x04}, pub.X.Bytes()...)
		pubKeyBytes = append(pubKeyBytes, pub.Y.Bytes()...)
	case ed25519.PublicKey:
		pubKeyBytes = []byte(pub)
	default:
		return nil, nil, ErrUnsupportedKeyType
	}

	return pubKeyBytes, keyInfo, nil
}
