package yubikey

import (
	"testing"
	"time"
)

// TestDeviceStatusString tests the string representation of device status.
func TestDeviceStatusString(t *testing.T) {
	tests := []struct {
		status   DeviceStatus
		expected string
	}{
		{DeviceStatusAbsent, "No YubiKey detected"},
		{DeviceStatusPresent, "YubiKey detected with signing key"},
		{DeviceStatusNoKey, "YubiKey detected but no signing key present"},
		{DeviceStatus(99), "Unknown status"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if got := tt.status.String(); got != tt.expected {
				t.Errorf("DeviceStatus.String() = %v, want %v", got, tt.expected)
			}
		})
	}
}

// TestChallengeGeneration tests challenge token generation and expiration.
func TestChallengeGeneration(t *testing.T) {
	piv := NewPIVAuth()

	// Generate challenge
	token1, challenge1, err := piv.GenerateChallenge()
	if err != nil {
		t.Fatalf("GenerateChallenge() error = %v", err)
	}

	if token1 == "" {
		t.Error("GenerateChallenge() returned empty token")
	}
	if len(challenge1) != 32 {
		t.Errorf("GenerateChallenge() challenge length = %d, want 32", len(challenge1))
	}

	// Generate another challenge - should be different
	token2, challenge2, err := piv.GenerateChallenge()
	if err != nil {
		t.Fatalf("GenerateChallenge() error = %v", err)
	}

	if token1 == token2 {
		t.Error("GenerateChallenge() returned same token twice")
	}
	if string(challenge1) == string(challenge2) {
		t.Error("GenerateChallenge() returned same challenge twice")
	}
}

// TestChallengeExpiration tests that challenges expire correctly.
func TestChallengeExpiration(t *testing.T) {
	piv := NewPIVAuth()

	// Create an expired challenge directly
	piv.challengeMu.Lock()
	piv.challengeStore["expired-token"] = &pendingChallenge{
		nonce:     []byte("test-nonce"),
		createdAt: time.Now().Add(-3 * time.Minute),
		expiresAt: time.Now().Add(-1 * time.Minute), // Already expired
	}
	piv.challengeMu.Unlock()

	// Try to verify expired challenge
	result, err := piv.VerifyChallenge("expired-token", "123456")
	if err != nil {
		t.Fatalf("VerifyChallenge() error = %v", err)
	}

	if result.Success {
		t.Error("VerifyChallenge() should fail for expired token")
	}
	if result.FailureReason != "CHALLENGE_EXPIRED" {
		t.Errorf("VerifyChallenge() failure reason = %v, want CHALLENGE_EXPIRED", result.FailureReason)
	}
}

// TestInvalidChallengeToken tests verification with invalid token.
func TestInvalidChallengeToken(t *testing.T) {
	piv := NewPIVAuth()

	// Try to verify with non-existent token
	result, err := piv.VerifyChallenge("nonexistent-token", "123456")
	if err != nil {
		t.Fatalf("VerifyChallenge() error = %v", err)
	}

	if result.Success {
		t.Error("VerifyChallenge() should fail for invalid token")
	}
	if result.FailureReason != "INVALID_TOKEN" {
		t.Errorf("VerifyChallenge() failure reason = %v, want INVALID_TOKEN", result.FailureReason)
	}
}

// TestChallengeCleanup tests that old challenges are cleaned up.
func TestChallengeCleanup(t *testing.T) {
	piv := NewPIVAuth()

	// Add some expired challenges
	piv.challengeMu.Lock()
	piv.challengeStore["old1"] = &pendingChallenge{
		nonce:     []byte("test"),
		expiresAt: time.Now().Add(-10 * time.Minute),
	}
	piv.challengeStore["old2"] = &pendingChallenge{
		nonce:     []byte("test"),
		expiresAt: time.Now().Add(-5 * time.Minute),
	}
	piv.challengeStore["valid"] = &pendingChallenge{
		nonce:     []byte("test"),
		expiresAt: time.Now().Add(5 * time.Minute),
	}
	piv.challengeMu.Unlock()

	// Run cleanup
	piv.cleanupChallenges()

	// Check results
	piv.challengeMu.RLock()
	defer piv.challengeMu.RUnlock()

	if _, exists := piv.challengeStore["old1"]; exists {
		t.Error("cleanupChallenges() did not remove expired challenge 'old1'")
	}
	if _, exists := piv.challengeStore["old2"]; exists {
		t.Error("cleanupChallenges() did not remove expired challenge 'old2'")
	}
	if _, exists := piv.challengeStore["valid"]; !exists {
		t.Error("cleanupChallenges() incorrectly removed valid challenge")
	}
}

// TestErrorMessages tests that error messages are consistent.
func TestErrorMessages(t *testing.T) {
	tests := []struct {
		err      error
		expected string
	}{
		{ErrNoYubiKey, "no YubiKey detected"},
		{ErrNoSigningKey, "no supported signing key present in slot 9C"},
		{ErrInvalidPIN, "invalid PIN"},
		{ErrPINLocked, "PIN is locked (too many failed attempts)"},
		{ErrTouchTimeout, "touch timeout - user did not touch YubiKey"},
		{ErrInvalidSignature, "signature verification failed"},
		{ErrUnsupportedKeyType, "unsupported key type (only ECDSA P-256 and Ed25519 supported)"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.expected {
				t.Errorf("error.Error() = %v, want %v", got, tt.expected)
			}
		})
	}
}

// TestIsPINError tests PIN error detection.
func TestIsPINError(t *testing.T) {
	tests := []struct {
		errStr   string
		expected bool
	}{
		{"invalid PIN", true},
		{"PIN incorrect", true},
		{"authentication failed", true},
		{"error code 6983", true},
		{"error code 6982", true},
		{"63c0", true},
		{"connection timeout", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.errStr, func(t *testing.T) {
			if got := isPINError(&testError{tt.errStr}); got != tt.expected {
				t.Errorf("isPINError(%q) = %v, want %v", tt.errStr, got, tt.expected)
			}
		})
	}
}

// TestIsBlockedError tests blocked error detection (error 6983).
func TestIsBlockedError(t *testing.T) {
	tests := []struct {
		errStr   string
		expected bool
	}{
		{"smart card error 6983: authentication method blocked", true},
		{"error code 6983", true},
		{"authentication method blocked", true},
		{"blocked", true},
		{"invalid PIN", false},
		{"connection timeout", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.errStr, func(t *testing.T) {
			if got := isBlockedError(&testError{tt.errStr}); got != tt.expected {
				t.Errorf("isBlockedError(%q) = %v, want %v", tt.errStr, got, tt.expected)
			}
		})
	}
}

// TestIsTouchTimeout tests touch timeout detection.
func TestIsTouchTimeout(t *testing.T) {
	tests := []struct {
		errStr   string
		expected bool
	}{
		{"operation timeout", true},
		{"touch required", true},
		{"error code 6985", true},
		{"invalid PIN", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.errStr, func(t *testing.T) {
			if got := isTouchTimeout(&testError{tt.errStr}); got != tt.expected {
				t.Errorf("isTouchTimeout(%q) = %v, want %v", tt.errStr, got, tt.expected)
			}
		})
	}
}

// testError is a simple error for testing.
type testError struct {
	msg string
}

func (e *testError) Error() string {
	return e.msg
}

// TestContains tests the contains helper function.
func TestContains(t *testing.T) {
	tests := []struct {
		s      string
		substr string
		want   bool
	}{
		{"hello world", "world", true},
		{"hello world", "foo", false},
		{"", "foo", false},
		{"foo", "", true},
		{"pin error", "pin", true},
	}

	for _, tt := range tests {
		if got := contains(tt.s, tt.substr); got != tt.want {
			t.Errorf("contains(%q, %q) = %v, want %v", tt.s, tt.substr, got, tt.want)
		}
	}
}

// TestSignData_NoDevice tests SignData when no YubiKey is present.
// This test passes in CI environments without YubiKey hardware.
func TestSignData_NoDevice(t *testing.T) {
	piv := NewPIVAuth()

	result, err := piv.SignData([]byte("test data to sign"), "123456")
	if err != nil {
		t.Fatalf("SignData() unexpected error: %v", err)
	}

	// Without a YubiKey, should return failure result (not nil)
	if result == nil {
		t.Fatal("expected non-nil SignResult")
	}

	// Either signature is nil (no device) or valid (device present)
	if result.Signature != nil {
		t.Log("YubiKey present - signature was produced")
		if result.KeyInfo == nil {
			t.Error("expected KeyInfo when signature is produced")
		}
		return
	}

	// No device case - should have failure reason
	if result.FailureReason == "" && result.Error == "" {
		t.Error("expected failure info when no YubiKey present")
	}
}

// TestGetPublicKey_NoDevice tests GetPublicKey when no YubiKey is present.
func TestGetPublicKey_NoDevice(t *testing.T) {
	piv := NewPIVAuth()

	pubKey, keyInfo, err := piv.GetPublicKey()

	// Without a YubiKey, should return error
	if err == nil && pubKey != nil {
		t.Log("YubiKey present - public key retrieved")
		if keyInfo == nil {
			t.Error("expected KeyInfo when public key is retrieved")
		}
		return
	}

	// Expected errors when no device
	if err != ErrNoYubiKey && err != ErrNoSigningKey {
		// Might get a different error depending on system configuration
		t.Logf("GetPublicKey returned error: %v", err)
	}
}

// TestDetectDevice_NoDevice tests DetectDevice when no YubiKey is present.
func TestDetectDevice_NoDevice(t *testing.T) {
	piv := NewPIVAuth()

	status, keyInfo, err := piv.DetectDevice()

	// May return error on systems without pcscd
	if err != nil {
		t.Logf("DetectDevice returned error (expected in some CI environments): %v", err)
		return
	}

	// Check status is one of the valid values
	switch status {
	case DeviceStatusAbsent:
		// Expected in CI
		if keyInfo != nil {
			t.Error("expected nil KeyInfo when device is absent")
		}
	case DeviceStatusPresent:
		t.Log("YubiKey detected with signing key")
		if keyInfo == nil {
			t.Error("expected KeyInfo when device is present with key")
		}
	case DeviceStatusNoKey:
		t.Log("YubiKey detected but no signing key")
	default:
		t.Errorf("unexpected status: %d", status)
	}
}

// TestGetPINRetries_NoDevice tests GetPINRetries when no YubiKey is present.
func TestGetPINRetries_NoDevice(t *testing.T) {
	piv := NewPIVAuth()

	retries, err := piv.GetPINRetries()

	if err == nil {
		t.Logf("YubiKey present - PIN retries: %d", retries)
		return
	}

	// Expected to fail without YubiKey
	if err != ErrNoYubiKey {
		t.Logf("GetPINRetries returned: %v", err)
	}
}

// TestAuthorityChallenge_NoDevice tests AuthorityChallenge when no device present.
func TestAuthorityChallenge_NoDevice(t *testing.T) {
	piv := NewPIVAuth()

	result, err := piv.AuthorityChallenge("123456")
	if err != nil {
		t.Fatalf("AuthorityChallenge() unexpected error: %v", err)
	}

	if result == nil {
		t.Fatal("expected non-nil ChallengeResult")
	}

	// Without a YubiKey, should fail
	if result.Success {
		t.Log("YubiKey present - authority challenge succeeded")
		if result.KeyInfo == nil {
			t.Error("expected KeyInfo on success")
		}
		return
	}

	// No device case
	if result.FailureReason == "" {
		t.Error("expected failure reason when no device")
	}
}

// TestNewPIVAuth tests initialization of PIVAuth.
func TestNewPIVAuth(t *testing.T) {
	piv := NewPIVAuth()

	if piv == nil {
		t.Fatal("NewPIVAuth() returned nil")
	}

	if piv.TouchTimeout != 30*time.Second {
		t.Errorf("default TouchTimeout = %v, want 30s", piv.TouchTimeout)
	}

	if piv.challengeStore == nil {
		t.Error("challengeStore not initialized")
	}
}

// TestKeyInfo_Fields tests KeyInfo structure.
func TestKeyInfo_Fields(t *testing.T) {
	ki := &KeyInfo{
		Fingerprint: "abc123def456",
		Algorithm:   "ECDSA-P256",
		Serial:      12345678,
		Version:     "5.4.3",
	}

	if ki.Fingerprint != "abc123def456" {
		t.Errorf("Fingerprint = %s, want abc123def456", ki.Fingerprint)
	}
	if ki.Algorithm != "ECDSA-P256" {
		t.Errorf("Algorithm = %s, want ECDSA-P256", ki.Algorithm)
	}
	if ki.Serial != 12345678 {
		t.Errorf("Serial = %d, want 12345678", ki.Serial)
	}
	if ki.Version != "5.4.3" {
		t.Errorf("Version = %s, want 5.4.3", ki.Version)
	}
}

// TestChallengeResult_Fields tests ChallengeResult structure.
func TestChallengeResult_Fields(t *testing.T) {
	// Success case
	success := &ChallengeResult{
		Success: true,
		KeyInfo: &KeyInfo{Fingerprint: "fp123"},
	}

	if !success.Success {
		t.Error("expected Success=true")
	}
	if success.KeyInfo == nil {
		t.Error("expected non-nil KeyInfo")
	}

	// Failure case
	failure := &ChallengeResult{
		Success:       false,
		Error:         "test error",
		FailureReason: "TEST_FAIL",
	}

	if failure.Success {
		t.Error("expected Success=false")
	}
	if failure.Error != "test error" {
		t.Errorf("Error = %s, want 'test error'", failure.Error)
	}
	if failure.FailureReason != "TEST_FAIL" {
		t.Errorf("FailureReason = %s, want TEST_FAIL", failure.FailureReason)
	}
}

// TestSignResult_Fields tests SignResult structure.
func TestSignResult_Fields(t *testing.T) {
	// Success case
	success := &SignResult{
		Signature: []byte("signature-bytes"),
		KeyInfo:   &KeyInfo{Algorithm: "Ed25519"},
	}

	if success.Signature == nil {
		t.Error("expected non-nil Signature")
	}
	if success.KeyInfo == nil {
		t.Error("expected non-nil KeyInfo")
	}

	// Failure case
	failure := &SignResult{
		Error:         "signing failed",
		FailureReason: "SIGN_ERROR",
	}

	if failure.Error != "signing failed" {
		t.Errorf("Error = %s, want 'signing failed'", failure.Error)
	}
	if failure.FailureReason != "SIGN_ERROR" {
		t.Errorf("FailureReason = %s, want SIGN_ERROR", failure.FailureReason)
	}
}
