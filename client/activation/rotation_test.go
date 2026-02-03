package activation

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/admin"
)

// --- KeyRotationIntent validation tests ---

func TestRotationIntent_ValidatesAllFields(t *testing.T) {
	oldPub, _ := testKey("rot-old")
	newPub, _ := testKey("rot-new")

	valid := &KeyRotationIntent{
		OldKeyHex:   hex.EncodeToString(oldPub),
		NewKeyHex:   hex.EncodeToString(newPub),
		OperatorID:  "operator-rotation",
		Rationale:   "Scheduled annual key rotation per security policy",
		GracePeriod: 72 * time.Hour,
		RequestedAt: time.Now(),
	}

	if err := valid.Validate(); err != nil {
		t.Fatalf("valid intent should pass: %v", err)
	}
}

func TestRotationIntent_MissingFieldsRejected(t *testing.T) {
	oldPub, _ := testKey("rot-val-old")
	newPub, _ := testKey("rot-val-new")

	tests := []struct {
		name    string
		mutate  func(i *KeyRotationIntent)
		wantErr error
	}{
		{"missing old key", func(i *KeyRotationIntent) { i.OldKeyHex = "" }, ErrMissingOldKey},
		{"missing new key", func(i *KeyRotationIntent) { i.NewKeyHex = "" }, ErrMissingNewKey},
		{"missing operator", func(i *KeyRotationIntent) { i.OperatorID = "" }, ErrMissingRotateOp},
		{"missing rationale", func(i *KeyRotationIntent) { i.Rationale = "" }, ErrMissingRotateReason},
		{"old key too short", func(i *KeyRotationIntent) { i.OldKeyHex = "deadbeef" }, ErrOldKeyTooShort},
		{"new key too short", func(i *KeyRotationIntent) { i.NewKeyHex = "cafebabe" }, ErrNewKeyTooShort},
		{"same key", func(i *KeyRotationIntent) { i.NewKeyHex = i.OldKeyHex }, ErrSameKey},
		{"zero grace period", func(i *KeyRotationIntent) { i.GracePeriod = 0 }, ErrGracePeriodInvalid},
		{"negative grace period", func(i *KeyRotationIntent) { i.GracePeriod = -1 * time.Hour }, ErrGracePeriodInvalid},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			intent := &KeyRotationIntent{
				OldKeyHex:   hex.EncodeToString(oldPub),
				NewKeyHex:   hex.EncodeToString(newPub),
				OperatorID:  "test-op",
				Rationale:   "test rotation",
				GracePeriod: 24 * time.Hour,
				RequestedAt: time.Now(),
			}
			tt.mutate(intent)

			err := intent.Validate()
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("expected %v, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestRotationIntent_ImplementsActionIntent(t *testing.T) {
	oldPub, _ := testKey("rot-iface-old")
	newPub, _ := testKey("rot-iface-new")

	intent := &KeyRotationIntent{
		OldKeyHex:   hex.EncodeToString(oldPub),
		NewKeyHex:   hex.EncodeToString(newPub),
		OperatorID:  "operator-alice",
		Rationale:   "interface compliance test",
		GracePeriod: 24 * time.Hour,
		RequestedAt: time.Now(),
	}

	// Compile-time check via interface assignment
	var _ admin.ActionIntent = intent

	if intent.ActionType() != "KEY_ROTATION" {
		t.Fatalf("expected KEY_ROTATION, got %s", intent.ActionType())
	}
	if intent.Operator() != "operator-alice" {
		t.Fatalf("expected operator-alice, got %s", intent.Operator())
	}
	if intent.Summary() == "" {
		t.Fatal("Summary should not be empty")
	}
}

// --- Dual-signature bridge tests ---

func TestDualSignatureBridge_ValidRoundtrip(t *testing.T) {
	oldPub, oldPriv := testKey("bridge-old")
	newPub, newPriv := testKey("bridge-new")

	// Build a base artifact signed by old key (simulates ActionPipeline output)
	payload := json.RawMessage(`{"old_key_hex":"` + hex.EncodeToString(oldPub) + `","new_key_hex":"` + hex.EncodeToString(newPub) + `"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	// Create dual-signature bridge
	bridge, err := SignWithNewKey(base, newPriv, 72*time.Hour, "test-op")
	if err != nil {
		t.Fatalf("SignWithNewKey failed: %v", err)
	}

	// Verify bridge with old key as trusted
	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)

	if err := VerifyDualSignatureBridge(bridge, trusted); err != nil {
		t.Fatalf("valid bridge should verify: %v", err)
	}
}

func TestDualSignatureBridge_WrongNewKeyRejected(t *testing.T) {
	oldPub, oldPriv := testKey("bridge-wrong-new-old")
	_, wrongPriv := testKey("bridge-wrong-new-wrong")

	payload := json.RawMessage(`{"rotation":"test"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	// Sign with wrong key but declare a different new key
	wrongSig := ed25519.Sign(wrongPriv, h[:])
	rightNewPub, _ := testKey("bridge-wrong-new-right")

	bridge := &DualSignatureBridge{
		Base:            base,
		NewKeySignature: hex.EncodeToString(wrongSig),
		NewKeyPub:       hex.EncodeToString(rightNewPub), // Declares right key but signed with wrong
		GracePeriodNS:   (24 * time.Hour).Nanoseconds(),
		CreatedAt:       time.Now(),
		OperatorID:      "test-op",
	}

	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)

	err := VerifyDualSignatureBridge(bridge, trusted)
	if err == nil {
		t.Fatal("bridge with wrong new key signature should be rejected")
	}
	if !errors.Is(err, ErrNewSignatureInvalid) {
		t.Fatalf("expected ErrNewSignatureInvalid, got: %v", err)
	}
}

func TestDualSignatureBridge_UntrustedOldKeyRejected(t *testing.T) {
	oldPub, oldPriv := testKey("bridge-untrusted-old")
	newPub, newPriv := testKey("bridge-untrusted-new")
	otherPub, _ := testKey("bridge-untrusted-other")

	payload := json.RawMessage(`{"rotation":"test"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	bridge, err := SignWithNewKey(base, newPriv, 24*time.Hour, "test-op")
	if err != nil {
		t.Fatalf("SignWithNewKey failed: %v", err)
	}

	// Trusted set contains otherPub, NOT oldPub
	trusted := NewTrustedSignerSet()
	otherAdminKey, _ := core.NewAdminPublicKey(otherPub, core.KeyAlgorithmEd25519)
	trusted.Add(otherAdminKey)
	_ = newPub // used indirectly via bridge

	err = VerifyDualSignatureBridge(bridge, trusted)
	if err == nil {
		t.Fatal("bridge with untrusted old key should be rejected")
	}
	if !errors.Is(err, ErrRotationUntrusted) {
		t.Fatalf("expected ErrRotationUntrusted, got: %v", err)
	}
}

func TestDualSignatureBridge_ExpiredBridgeRejected(t *testing.T) {
	oldPub, oldPriv := testKey("bridge-expired-old")
	newPub, newPriv := testKey("bridge-expired-new")

	payload := json.RawMessage(`{"rotation":"test"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	bridge, err := SignWithNewKey(base, newPriv, 1*time.Hour, "test-op")
	if err != nil {
		t.Fatalf("SignWithNewKey failed: %v", err)
	}

	// Set bridge CreatedAt to 2 hours ago so it's expired
	bridge.CreatedAt = time.Now().Add(-2 * time.Hour)
	_ = newPub

	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)

	err = VerifyDualSignatureBridge(bridge, trusted)
	if err == nil {
		t.Fatal("expired bridge should be rejected")
	}
	if !errors.Is(err, ErrBridgeExpired) {
		t.Fatalf("expected ErrBridgeExpired, got: %v", err)
	}
}

func TestDualSignatureBridge_MissingNewSignatureRejected(t *testing.T) {
	oldPub, oldPriv := testKey("bridge-missing-sig-old")

	payload := json.RawMessage(`{"rotation":"test"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	// Bridge with empty new key signature
	bridge := &DualSignatureBridge{
		Base:            base,
		NewKeySignature: "", // Missing!
		NewKeyPub:       hex.EncodeToString(oldPub),
		GracePeriodNS:   (24 * time.Hour).Nanoseconds(),
		CreatedAt:       time.Now(),
		OperatorID:      "test-op",
	}

	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)

	err := VerifyDualSignatureBridge(bridge, trusted)
	if err == nil {
		t.Fatal("bridge without new key signature should be rejected")
	}
	if !errors.Is(err, ErrMissingNewSignature) {
		t.Fatalf("expected ErrMissingNewSignature, got: %v", err)
	}
}

// --- ApplyRotation tests ---

func TestApplyRotation_AddsNewKeyToTrustedSet(t *testing.T) {
	oldPub, oldPriv := testKey("apply-old")
	newPub, newPriv := testKey("apply-new")

	payload := json.RawMessage(`{"rotation":"apply-test"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	bridge, _ := SignWithNewKey(base, newPriv, 72*time.Hour, "test-op")

	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)

	record, err := ApplyRotation(bridge, trusted)
	if err != nil {
		t.Fatalf("ApplyRotation failed: %v", err)
	}

	// New key should now be trusted
	if !trusted.Contains(hex.EncodeToString(newPub)) {
		t.Fatal("new key should be in trusted set after rotation")
	}

	// Old key should STILL be trusted (grace period)
	if !trusted.Contains(hex.EncodeToString(oldPub)) {
		t.Fatal("old key should remain trusted during grace period")
	}

	if trusted.Size() != 2 {
		t.Fatalf("expected 2 trusted keys, got %d", trusted.Size())
	}

	if record.NewKeyHex != hex.EncodeToString(newPub) {
		t.Fatal("rotation record should capture new key")
	}
	if record.OldKeyHex != hex.EncodeToString(oldPub) {
		t.Fatal("rotation record should capture old key")
	}
}

func TestApplyRotation_RejectsAlreadyTrustedNewKey(t *testing.T) {
	oldPub, oldPriv := testKey("apply-dup-old")
	newPub, newPriv := testKey("apply-dup-new")

	payload := json.RawMessage(`{"rotation":"dup-test"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	bridge, _ := SignWithNewKey(base, newPriv, 24*time.Hour, "test-op")

	// Both keys already trusted
	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	newAdminKey, _ := core.NewAdminPublicKey(newPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)
	trusted.Add(newAdminKey)

	_, err := ApplyRotation(bridge, trusted)
	if err == nil {
		t.Fatal("rotation to already-trusted key should be rejected")
	}
	if !errors.Is(err, ErrNewKeyAlreadyTrusted) {
		t.Fatalf("expected ErrNewKeyAlreadyTrusted, got: %v", err)
	}
}

// --- RemoveOldKey tests ---

func TestRemoveOldKey_ExplicitlyRemovesKey(t *testing.T) {
	pub, _ := testKey("remove-key")
	trusted := NewTrustedSignerSet()
	adminKey, _ := core.NewAdminPublicKey(pub, core.KeyAlgorithmEd25519)
	trusted.Add(adminKey)

	hexPub := hex.EncodeToString(pub)
	if err := RemoveOldKey(hexPub, trusted); err != nil {
		t.Fatalf("removal should succeed: %v", err)
	}

	if trusted.Contains(hexPub) {
		t.Fatal("key should be removed from trusted set")
	}
	if trusted.Size() != 0 {
		t.Fatalf("trusted set should be empty, got size %d", trusted.Size())
	}
}

func TestRemoveOldKey_AbsentKeyRejected(t *testing.T) {
	trusted := NewTrustedSignerSet()

	err := RemoveOldKey("0000000000000000000000000000000000000000000000000000000000000000", trusted)
	if err == nil {
		t.Fatal("removing a non-existent key should fail")
	}
}

// --- Downgrade attack prevention ---

func TestRotation_DowngradeAttackPrevented(t *testing.T) {
	// Scenario: attacker tries to rotate TO a weaker/known key
	// The dual-signature requirement prevents this: attacker must control BOTH keys

	oldPub, oldPriv := testKey("downgrade-old")
	// Attacker doesn't have oldPriv, so can't produce valid old signature
	attackerPub, attackerPriv := testKey("downgrade-attacker")

	payload := json.RawMessage(`{"rotation":"downgrade-attempt"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])

	// Attacker signs with their own key, declares oldPub as the source
	attackerSig := ed25519.Sign(attackerPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "attacker",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(attackerSig), // Wrong key!
		SignerPub:  hex.EncodeToString(oldPub),      // Claims to be old key
	}

	// Attacker also signs as "new key"
	newSig := ed25519.Sign(attackerPriv, h[:])

	bridge := &DualSignatureBridge{
		Base:            base,
		NewKeySignature: hex.EncodeToString(newSig),
		NewKeyPub:       hex.EncodeToString(attackerPub),
		GracePeriodNS:   (24 * time.Hour).Nanoseconds(),
		CreatedAt:       time.Now(),
		OperatorID:      "attacker",
	}

	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)
	_ = oldPriv // attacker doesn't have this

	err := VerifyDualSignatureBridge(bridge, trusted)
	if err == nil {
		t.Fatal("downgrade attack should be detected and rejected")
	}
	// Should fail at old key signature verification (attacker can't sign as old key)
	if !errors.Is(err, ErrOldSignatureInvalid) {
		t.Fatalf("expected ErrOldSignatureInvalid, got: %v", err)
	}
}

// --- Replay attack prevention ---

func TestRotation_ReplayAttackPrevented(t *testing.T) {
	// Scenario: attacker replays an old, legitimate bridge after the grace period
	oldPub, oldPriv := testKey("replay-old")
	newPub, newPriv := testKey("replay-new")

	payload := json.RawMessage(`{"rotation":"replay-test"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	bridge, _ := SignWithNewKey(base, newPriv, 1*time.Hour, "test-op")
	_ = newPub

	// Simulate replay: bridge was created 2 hours ago
	bridge.CreatedAt = time.Now().Add(-2 * time.Hour)

	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)

	err := VerifyDualSignatureBridge(bridge, trusted)
	if err == nil {
		t.Fatal("replayed expired bridge should be rejected")
	}
	if !errors.Is(err, ErrBridgeExpired) {
		t.Fatalf("expected ErrBridgeExpired for replay, got: %v", err)
	}
}

// --- Full rotation lifecycle test ---

func TestRotation_FullLifecycle(t *testing.T) {
	oldPub, oldPriv := testKey("lifecycle-old")
	newPub, newPriv := testKey("lifecycle-new")

	// Step 1: Create rotation intent
	intent := &KeyRotationIntent{
		OldKeyHex:   hex.EncodeToString(oldPub),
		NewKeyHex:   hex.EncodeToString(newPub),
		OperatorID:  "operator-lifecycle",
		Rationale:   "Full lifecycle test rotation",
		GracePeriod: 48 * time.Hour,
		RequestedAt: time.Now(),
	}

	if err := intent.Validate(); err != nil {
		t.Fatalf("intent validation failed: %v", err)
	}

	// Step 2: Simulate ActionPipeline signing with old key
	payload := json.RawMessage(`{"lifecycle":"rotation"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])
	oldSig := ed25519.Sign(oldPriv, h[:])

	base := &admin.SignedArtifact{
		Version:    1,
		ActionType: "KEY_ROTATION",
		CreatedAt:  time.Now(),
		Operator:   "operator-lifecycle",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(oldSig),
		SignerPub:  hex.EncodeToString(oldPub),
	}

	// Step 3: Create dual-signature bridge
	bridge, err := SignWithNewKey(base, newPriv, intent.GracePeriod, intent.OperatorID)
	if err != nil {
		t.Fatalf("bridge creation failed: %v", err)
	}

	// Step 4: Verify bridge
	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)

	if err := VerifyDualSignatureBridge(bridge, trusted); err != nil {
		t.Fatalf("bridge verification failed: %v", err)
	}

	// Step 5: Apply rotation
	record, err := ApplyRotation(bridge, trusted)
	if err != nil {
		t.Fatalf("rotation application failed: %v", err)
	}

	// Step 6: Verify post-rotation state
	if !trusted.Contains(hex.EncodeToString(newPub)) {
		t.Fatal("new key should be trusted after rotation")
	}
	if !trusted.Contains(hex.EncodeToString(oldPub)) {
		t.Fatal("old key should still be trusted during grace period")
	}
	if trusted.Size() != 2 {
		t.Fatalf("expected 2 trusted keys during grace, got %d", trusted.Size())
	}

	// Step 7: Simulate grace period expiry — operator removes old key
	if err := RemoveOldKey(record.OldKeyHex, trusted); err != nil {
		t.Fatalf("old key removal failed: %v", err)
	}

	if trusted.Contains(hex.EncodeToString(oldPub)) {
		t.Fatal("old key should be removed after grace period")
	}
	if !trusted.Contains(hex.EncodeToString(newPub)) {
		t.Fatal("new key should remain trusted")
	}
	if trusted.Size() != 1 {
		t.Fatalf("expected 1 trusted key after grace, got %d", trusted.Size())
	}
}
