package yubikey

import (
	"context"
	"crypto/ed25519"
	"testing"
	"time"
)

func makePresent() *StubDeviceDetector {
	pub, _, _ := ed25519.GenerateKey(nil)
	return &StubDeviceDetector{
		Info: &DeviceInfo{
			Present:      true,
			SerialNumber: "TEST-0001",
			FirmwareVer:  "5.4.0",
			SigningKey:   KeyStatePresent,
			PublicKey:    pub,
			Fingerprint:  "aabbccdd",
			KeyAlgo:      "Ed25519",
			SlotName:     "9A",
		},
	}
}

func makeAbsent() *StubDeviceDetector {
	return &StubDeviceDetector{
		Info: &DeviceInfo{Present: false},
	}
}

// TestDetect_Present verifies detection of a connected YubiKey.
func TestDetect_Present(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{Approved: true})

	info, err := mgr.DetectDevice()
	if err != nil {
		t.Fatalf("DetectDevice: %v", err)
	}
	if !info.Present {
		t.Error("expected Present=true")
	}
	if info.SerialNumber != "TEST-0001" {
		t.Errorf("serial = %q", info.SerialNumber)
	}
	if info.SigningKey != KeyStatePresent {
		t.Errorf("signing key state = %v", info.SigningKey)
	}
}

// TestDetect_Absent verifies NO-GO when YubiKey is missing.
func TestDetect_Absent(t *testing.T) {
	mgr := NewManager(makeAbsent(), &StubTouchSigner{})

	info, err := mgr.DetectDevice()
	if err != nil {
		t.Fatalf("DetectDevice: %v", err)
	}
	if info.Present {
		t.Error("expected Present=false for absent device")
	}
}

// TestUnlock_Success verifies successful unlock session creation.
func TestUnlock_Success(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{Approved: true})

	session, err := mgr.Unlock(context.Background(), "123456")
	if err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	if session.Token == "" {
		t.Error("session token should not be empty")
	}
	if !session.IsValid() {
		t.Error("new session should be valid")
	}
	if !mgr.IsUnlocked() {
		t.Error("manager should report unlocked after successful Unlock")
	}
}

// TestUnlock_NoYubiKey verifies unlock fails without hardware.
func TestUnlock_NoYubiKey(t *testing.T) {
	mgr := NewManager(makeAbsent(), &StubTouchSigner{Approved: true})

	_, err := mgr.Unlock(context.Background(), "123456")
	if err == nil {
		t.Fatal("expected error for absent YubiKey")
	}
	if err != ErrNoYubiKey {
		t.Errorf("expected ErrNoYubiKey, got: %v", err)
	}
	if mgr.IsUnlocked() {
		t.Error("should not be unlocked after failed attempt")
	}
}

// TestUnlock_TouchDenied verifies unlock fails when touch is denied.
func TestUnlock_TouchDenied(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{Approved: false})

	_, err := mgr.Unlock(context.Background(), "123456")
	if err == nil {
		t.Fatal("expected error for denied touch")
	}
	if err != ErrTouchDenied {
		t.Errorf("expected ErrTouchDenied, got: %v", err)
	}
}

// TestUnlock_TouchTimeout verifies unlock fails on timeout.
func TestUnlock_TouchTimeout(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{
		Approved: true,
		Delay:    5 * time.Second, // Longer than test context
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := mgr.Unlock(ctx, "123456")
	if err == nil {
		t.Fatal("expected error for timeout")
	}
	if err != ErrTouchTimeout {
		t.Errorf("expected ErrTouchTimeout, got: %v", err)
	}
}

// TestSign_RequiresOperatorIdentity verifies signing without operator fails.
func TestSign_RequiresOperatorIdentity(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{Approved: true})

	_, err := mgr.Sign(context.Background(), SignRequest{
		ArtifactType: "enrollment",
		Payload:      []byte("test payload"),
		Operator:     "", // Missing
		PIN:          "123456",
	})
	if err == nil {
		t.Fatal("expected error for missing operator identity")
	}
}

// TestSign_Success verifies successful per-action signing.
func TestSign_Success(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{Approved: true})

	result, err := mgr.Sign(context.Background(), SignRequest{
		ArtifactType: "enrollment",
		Payload:      []byte("artifact data to sign"),
		Operator:     "operator-alice",
		PIN:          "123456",
	})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if len(result.Signature) == 0 {
		t.Error("signature should not be empty")
	}
	if result.SignedAt.IsZero() {
		t.Error("SignedAt should be set")
	}
}

// TestSign_NoYubiKey verifies signing fails without hardware.
func TestSign_NoYubiKey(t *testing.T) {
	mgr := NewManager(makeAbsent(), &StubTouchSigner{Approved: true})

	_, err := mgr.Sign(context.Background(), SignRequest{
		ArtifactType: "revoke",
		Payload:      []byte("revocation data"),
		Operator:     "operator-bob",
		PIN:          "123456",
	})
	if err == nil {
		t.Fatal("expected error for absent YubiKey")
	}
	if err != ErrNoYubiKey {
		t.Errorf("expected ErrNoYubiKey, got: %v", err)
	}
}

// TestSign_TouchDenied verifies signing fails when touch is denied.
func TestSign_TouchDenied(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{Approved: false})

	_, err := mgr.Sign(context.Background(), SignRequest{
		ArtifactType: "rotate",
		Payload:      []byte("rotation data"),
		Operator:     "operator-charlie",
		PIN:          "123456",
	})
	if err == nil {
		t.Fatal("expected error for denied touch")
	}
	if err != ErrSignFailed {
		t.Errorf("expected ErrSignFailed, got: %v", err)
	}
}

// TestSign_TouchTimeout verifies signing fails on timeout.
func TestSign_TouchTimeout(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{
		Approved: true,
		Delay:    5 * time.Second,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := mgr.Sign(ctx, SignRequest{
		ArtifactType: "enrollment",
		Payload:      []byte("timed out payload"),
		Operator:     "operator-dave",
		PIN:          "123456",
	})
	if err == nil {
		t.Fatal("expected error for touch timeout")
	}
	if err != ErrTouchTimeout {
		t.Errorf("expected ErrTouchTimeout, got: %v", err)
	}
}

// TestSign_IndependentOfUnlock verifies signing requires fresh touch, not session.
func TestSign_IndependentOfUnlock(t *testing.T) {
	signer := &StubTouchSigner{Approved: true}
	mgr := NewManager(makePresent(), signer)

	// Unlock session.
	_, err := mgr.Unlock(context.Background(), "123456")
	if err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	if !mgr.IsUnlocked() {
		t.Fatal("should be unlocked")
	}

	// Now deny touch — signing should fail even though session is valid.
	signer.Approved = false

	_, err = mgr.Sign(context.Background(), SignRequest{
		ArtifactType: "enrollment",
		Payload:      []byte("data"),
		Operator:     "operator-eve",
		PIN:          "123456",
	})
	if err == nil {
		t.Fatal("expected sign to fail when touch denied, regardless of unlock session")
	}
}

// TestLogout_InvalidatesSession verifies logout ends the session.
func TestLogout_InvalidatesSession(t *testing.T) {
	mgr := NewManager(makePresent(), &StubTouchSigner{Approved: true})

	mgr.Unlock(context.Background(), "123456")
	if !mgr.IsUnlocked() {
		t.Fatal("should be unlocked before logout")
	}

	mgr.Logout()
	if mgr.IsUnlocked() {
		t.Error("should not be unlocked after logout")
	}
}

// TestSession_Expiry verifies session expiration detection.
func TestSession_Expiry(t *testing.T) {
	// Create an already-expired session.
	session := &Session{
		Token:     "expired-token",
		CreatedAt: time.Now().Add(-20 * time.Minute),
		ExpiresAt: time.Now().Add(-5 * time.Minute),
	}

	if session.IsValid() {
		t.Error("expired session should not be valid")
	}

	// Create a future session.
	fresh := &Session{
		Token:     "fresh-token",
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(SessionDuration),
	}
	if !fresh.IsValid() {
		t.Error("fresh session should be valid")
	}
}

// TestKeyState_Strings verifies KeyState string representations.
func TestKeyState_Strings(t *testing.T) {
	tests := []struct {
		state KeyState
		want  string
	}{
		{KeyStatePresent, "active"},
		{KeyStateAbsent, "absent"},
		{KeyStateRetired, "retired"},
		{KeyStateUnknown, "unknown"},
	}
	for _, tt := range tests {
		if tt.state.String() != tt.want {
			t.Errorf("KeyState(%d).String() = %q, want %q", tt.state, tt.state.String(), tt.want)
		}
	}
}
