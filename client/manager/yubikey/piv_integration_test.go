//go:build integration

// Integration tests for real YubiKey hardware.
// Run with: YUBIKEY_PRESENT=1 go test -tags integration -v -run TestPIV ./manager/yubikey/
package yubikey

import (
	"context"
	"os"
	"testing"
	"time"
)

func skipUnlessHardware(t *testing.T) {
	t.Helper()
	if os.Getenv("YUBIKEY_PRESENT") != "1" {
		t.Skip("YUBIKEY_PRESENT=1 not set — skipping hardware test")
	}
}

// TestPIV_Detect verifies that a connected YubiKey is detected with a signing key.
func TestPIV_Detect(t *testing.T) {
	skipUnlessHardware(t)

	d := NewPIVDetector()
	info, err := d.Detect()
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if !info.Present {
		t.Fatal("YubiKey not detected — ensure device is connected and PCSC is available")
	}
	if info.SerialNumber == "" {
		t.Error("serial number should be populated")
	}
	if info.FirmwareVer == "" {
		t.Error("firmware version should be populated")
	}
	if info.SigningKey != KeyStatePresent {
		t.Fatalf("signing key state = %s, want present — check that a key is provisioned in slot 9A/9C/9E", info.SigningKey)
	}
	if info.PublicKey == nil {
		t.Fatal("PublicKey should be populated when SigningKey is present")
	}
	if info.KeyAlgo == "" {
		t.Error("KeyAlgo should be populated (e.g. 'ECDSA P-256' or 'Ed25519')")
	}
	if info.SlotName == "" {
		t.Error("SlotName should be populated (e.g. '9A')")
	}
	if info.Fingerprint == "" || info.Fingerprint == "unknown" {
		t.Error("Fingerprint should be a valid hex string")
	}

	t.Logf("Detected: serial=%s fw=%s slot=%s algo=%s fp=%s",
		info.SerialNumber, info.FirmwareVer, info.SlotName, info.KeyAlgo, info.Fingerprint)
}

// TestPIV_DiagnosePIV verifies that DiagnosePIV returns useful info.
func TestPIV_DiagnosePIV(t *testing.T) {
	skipUnlessHardware(t)

	diag := DiagnosePIV()
	if diag == "" {
		t.Fatal("DiagnosePIV returned empty string")
	}
	t.Logf("Diagnosis: %s", diag)
}

// TestPIV_Sign verifies that signing a challenge succeeds with touch.
// WARNING: This test requires physical touch on the YubiKey within 30 seconds.
func TestPIV_Sign(t *testing.T) {
	skipUnlessHardware(t)

	t.Log("Touch your YubiKey now...")

	s := NewPIVSigner()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	challenge := []byte("meshx-integration-test-challenge-2024")
	sig, err := s.SignChallenge(ctx, challenge)
	if err != nil {
		t.Fatalf("SignChallenge: %v", err)
	}
	if len(sig) == 0 {
		t.Fatal("signature should be non-empty")
	}

	t.Logf("Signature (%d bytes) produced successfully", len(sig))
}
