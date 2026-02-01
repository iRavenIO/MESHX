// PIV-based YubiKey integration for meshx-manager.
//
// PIVDetector and PIVSigner implement the DeviceDetector and TouchSigner
// interfaces using the go-piv library for real hardware access.
//
// Supports both ECDSA P-256 and Ed25519 signing keys. Real YubiKeys
// ship with ECDSA P-256 by default; the code scans slots dynamically
// rather than assuming a specific key type.
//
// All PIV operations are serialized through a package-level mutex to prevent
// concurrent access conflicts on the smart card reader.
//
// Signing operations run in a goroutine to support context-based timeout.
// If a context is cancelled while waiting for touch, the goroutine continues
// to run until the PIV operation completes or the hardware times out.
package yubikey

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/go-piv/piv-go/piv"
)

// pivMu serializes all PIV hardware access to prevent concurrent reader conflicts.
var pivMu sync.Mutex

// slotScanOrder defines the priority order for scanning PIV slots for a signing key.
// Try 9E first as yubikey-agent may have configured it for signing.
var slotScanOrder = []struct {
	name string
	slot piv.Slot
}{
	{"9E", piv.SlotCardAuthentication},
	{"9A", piv.SlotAuthentication},
	{"9C", piv.SlotSignature},
	{"9D", piv.SlotKeyManagement},
}

// findYubiKeyReader enumerates PCSC readers and returns the first YubiKey.
// Returns ("", nil) if no YubiKey is found — absence is not an error.
func findYubiKeyReader() (string, error) {
	cards, err := piv.Cards()
	if err != nil {
		return "", nil
	}
	for _, card := range cards {
		lower := strings.ToLower(card)
		if strings.Contains(lower, "yubico") || strings.Contains(lower, "yubikey") {
			return card, nil
		}
	}
	return "", nil
}

// scanSlotPubKey scans PIV slots in priority order and returns the first usable signing key.
// Tries attestation first (proves hardware binding), falls back to stored certificate.
// Returns the slot, slot name, public key, and algorithm name.
// Caller must hold pivMu.
func scanSlotPubKey(yk *piv.YubiKey) (piv.Slot, string, crypto.PublicKey, string, error) {
	for _, s := range slotScanOrder {
		cert, err := yk.Attest(s.slot)
		if err != nil {
			cert, err = yk.Certificate(s.slot)
			if err != nil {
				continue // slot empty or unreadable
			}
		}
		switch pub := cert.PublicKey.(type) {
		case *ecdsa.PublicKey:
			algo := "ECDSA " + pub.Curve.Params().Name
			return s.slot, s.name, pub, algo, nil
		case ed25519.PublicKey:
			return s.slot, s.name, pub, "Ed25519", nil
		default:
			continue // unsupported key type, skip to next slot
		}
	}
	return piv.Slot{}, "", nil, "", fmt.Errorf("no supported signing key found in any PIV slot")
}

// keyFingerprint returns a short hex fingerprint of a public key via PKIX marshaling.
func keyFingerprint(pub crypto.PublicKey) string {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "unknown"
	}
	h := sha256.Sum256(der)
	return hex.EncodeToString(h[:8])
}

// PIVDetector implements DeviceDetector using real PIV hardware access.
type PIVDetector struct{}

// NewPIVDetector creates a detector that enumerates PCSC readers for YubiKeys.
func NewPIVDetector() *PIVDetector {
	return &PIVDetector{}
}

// Detect probes for a connected YubiKey and reads its state.
// Returns Present=false (not an error) if no YubiKey is found.
func (d *PIVDetector) Detect() (*DeviceInfo, error) {
	pivMu.Lock()
	defer pivMu.Unlock()

	reader, err := findYubiKeyReader()
	if err != nil || reader == "" {
		return &DeviceInfo{Present: false}, nil
	}

	yk, err := piv.Open(reader)
	if err != nil {
		return &DeviceInfo{Present: false}, nil
	}
	defer yk.Close()

	v := yk.Version()
	info := &DeviceInfo{
		Present:     true,
		FirmwareVer: fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch),
		SigningKey:  KeyStateAbsent,
	}

	serial, err := yk.Serial()
	if err == nil {
		info.SerialNumber = fmt.Sprintf("%d", serial)
	}

	// Scan all slots for a supported signing key.
	_, slotName, pub, algo, scanErr := scanSlotPubKey(yk)
	if scanErr == nil {
		info.SigningKey = KeyStatePresent
		info.PublicKey = pub
		info.Fingerprint = keyFingerprint(pub)
		info.KeyAlgo = algo
		info.SlotName = slotName
	}

	return info, nil
}

// PIVSigner implements TouchSigner using real PIV hardware access.
// Each sign operation opens a fresh reader session — touch is required
// by the key's on-device policy and cannot be cached.
type PIVSigner struct{}

// NewPIVSigner creates a signer that delegates to the first populated PIV slot.
func NewPIVSigner() *PIVSigner {
	return &PIVSigner{}
}

// SignChallenge signs a random challenge for session verification.
func (s *PIVSigner) SignChallenge(ctx context.Context, challenge []byte, pin string) ([]byte, error) {
	return s.signWithContext(ctx, challenge, pin)
}

// SignPayload signs an artifact payload for authority creation.
func (s *PIVSigner) SignPayload(ctx context.Context, payload []byte, pin string) ([]byte, error) {
	return s.signWithContext(ctx, payload, pin)
}

// signWithContext runs the blocking PIV sign in a goroutine and respects context cancellation.
func (s *PIVSigner) signWithContext(ctx context.Context, msg []byte, pin string) ([]byte, error) {
	type result struct {
		sig []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		sig, err := s.doSign(msg, pin)
		ch <- result{sig, err}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.sig, r.err
	}
}

// doSign performs the actual PIV signing operation.
// Blocks until the YubiKey touch is provided or the operation fails.
// Handles both ECDSA (pre-hash with SHA-256) and Ed25519 (raw message).
func (s *PIVSigner) doSign(msg []byte, pin string) ([]byte, error) {
	pivMu.Lock()
	defer pivMu.Unlock()

	logFile, _ := os.OpenFile("/tmp/meshx-piv-debug.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if logFile != nil {
		defer logFile.Close()
	}
	log := func(msg string, args ...interface{}) {
		if logFile != nil {
			fmt.Fprintf(logFile, msg+"\n", args...)
		}
	}

	reader, err := findYubiKeyReader()
	if err != nil || reader == "" {
		log("🔴 [PIVSigner] findYubiKeyReader failed: %v", err)
		return nil, ErrNoYubiKey
	}
	log("🔵 [PIVSigner] Found reader: %s", reader)

	yk, err := piv.Open(reader)
	if err != nil {
		log("🔴 [PIVSigner] piv.Open failed: %v", err)
		return nil, fmt.Errorf("open YubiKey: %w", err)
	}
	defer yk.Close()
	log("🟢 [PIVSigner] YubiKey opened")

	// Scan for key FIRST (before PIN verification, as scan doesn't need auth)
	slot, slotName, pub, _, scanErr := scanSlotPubKey(yk)
	if scanErr != nil {
		log("🔴 [PIVSigner] scanSlotPubKey failed: %v", scanErr)
		return nil, fmt.Errorf("scan slots: %w", scanErr)
	}
	log("🔵 [PIVSigner] Found key in slot %s", slotName)

	// Get private key handle with PIN directly in KeyAuth.
	// For keys with PIN policy "ALWAYS", piv-go will verify PIN before each signing operation.
	// NOTE: PIN is provided by the caller - never log it!
	log("🔵 [PIVSigner] Getting private key handle with PIN in KeyAuth...")
	auth := piv.KeyAuth{
		PIN: pin,
	}
	privKey, err := yk.PrivateKey(slot, pub, auth)
	if err != nil {
		log("🔴 [PIVSigner] PrivateKey() failed: %v", err)
		// Check if it's a PIN error
		if strings.Contains(err.Error(), "PIN") || strings.Contains(err.Error(), "auth") {
			return nil, ErrPINInvalid
		}
		return nil, fmt.Errorf("get signing key from slot %s: %w", slotName, err)
	}
	log("🟢 [PIVSigner] Got private key handle with PIN callback")

	signer, ok := privKey.(crypto.Signer)
	if !ok {
		log("🔴 [PIVSigner] Key does not implement crypto.Signer")
		return nil, fmt.Errorf("slot %s key does not implement crypto.Signer", slotName)
	}
	log("🟢 [PIVSigner] Key implements crypto.Signer")

	// Signing strategy depends on key type:
	// - ECDSA: pre-hash with SHA-256, pass crypto.SHA256 as opts
	// - Ed25519: pass raw message, crypto.Hash(0) as opts (signs pre-image)
	var digest []byte
	var opts crypto.SignerOpts
	switch pub.(type) {
	case *ecdsa.PublicKey:
		h := sha256.Sum256(msg)
		digest = h[:]
		opts = crypto.SHA256
		log("🔵 [PIVSigner] Using ECDSA with SHA-256")
	case ed25519.PublicKey:
		digest = msg
		opts = crypto.Hash(0)
		log("🔵 [PIVSigner] Using Ed25519")
	default:
		log("🔴 [PIVSigner] Unsupported key type: %T", pub)
		return nil, fmt.Errorf("unsupported key type %T in slot %s", pub, slotName)
	}

	log("🔵 [PIVSigner] Calling signer.Sign() - WAITING FOR TOUCH...")
	sig, err := signer.Sign(rand.Reader, digest, opts)
	if err != nil {
		log("🔴 [PIVSigner] signer.Sign() FAILED: %v", err)
		// Check for PIN-related errors in signing (happens when PIN policy requires PIN per-op)
		errStr := err.Error()
		if strings.Contains(errStr, "verify pin") || strings.Contains(errStr, "verification failed") ||
			strings.Contains(errStr, "63c") || strings.Contains(errStr, "PIN") {
			return nil, ErrPINInvalid
		}
		return nil, fmt.Errorf("sign (slot %s): %w", slotName, err)
	}
	log("🟢 [PIVSigner] signer.Sign() SUCCESS (signature length: %d bytes)", len(sig))

	return sig, nil
}

// DiagnosePIV returns a diagnostic string describing the current PIV state.
// Safe to call at startup for logging. Does not block on touch.
func DiagnosePIV() string {
	pivMu.Lock()
	defer pivMu.Unlock()

	cards, err := piv.Cards()
	if err != nil {
		return fmt.Sprintf("PCSC enumeration failed: %v", err)
	}
	if len(cards) == 0 {
		return "no PCSC readers found"
	}

	var parts []string
	for _, card := range cards {
		lower := strings.ToLower(card)
		isYK := strings.Contains(lower, "yubico") || strings.Contains(lower, "yubikey")

		yk, openErr := piv.Open(card)
		if openErr != nil {
			parts = append(parts, fmt.Sprintf("reader %q: open failed: %v", card, openErr))
			continue
		}

		v := yk.Version()
		serial, _ := yk.Serial()

		if !isYK {
			yk.Close()
			parts = append(parts, fmt.Sprintf("reader %q: not a YubiKey (fw %d.%d.%d)", card, v.Major, v.Minor, v.Patch))
			continue
		}

		// Scan for signing key.
		_, slotName, _, algo, scanErr := scanSlotPubKey(yk)
		yk.Close()

		if scanErr != nil {
			parts = append(parts, fmt.Sprintf("YubiKey serial=%d fw=%d.%d.%d: no supported signing key in any slot", serial, v.Major, v.Minor, v.Patch))
		} else {
			parts = append(parts, fmt.Sprintf("YubiKey serial=%d fw=%d.%d.%d: slot %s %s key ready", serial, v.Major, v.Minor, v.Patch, slotName, algo))
		}
	}

	return strings.Join(parts, "; ")
}
