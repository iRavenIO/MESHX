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
