package admin

import (
	"context"
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/cert"
	"github.com/iRavenIO/MESHX/client/runtime"
)

// ============================================================
// Test 1: Action rejected without physical confirmation
// ============================================================

func TestAction_RejectedWithoutConfirmation(t *testing.T) {
	// Gate denies confirmation
	gate := NewTestConfirmationGate(false)
	signer := NewTestActionSigner()
	pipeline := NewActionPipeline(gate, signer)

	intent := &CertIssuanceIntent{
		NodeID:      "node-test-001",
		Role:        "client",
		Platform:    "linux",
		ExpiresAt:   time.Now().Add(30 * 24 * time.Hour),
		Rationale:   "Testing confirmation gate",
		OperatorID:  "test-operator",
		RequestedAt: time.Now(),
	}

	_, err := pipeline.Execute(context.Background(), intent)
	if err == nil {
		t.Fatal("action should be rejected when confirmation is denied")
	}

	// Verify audit logged the denial
	audit := pipeline.AuditLog()
	if len(audit) != 1 {
		t.Fatalf("expected 1 audit entry, got %d", len(audit))
	}
	if audit[0].Outcome != "CONFIRMATION_DENIED" {
		t.Fatalf("expected CONFIRMATION_DENIED, got %s", audit[0].Outcome)
	}
}

// All three action types are rejected without confirmation
func TestAction_AllTypesRejectedWithoutConfirmation(t *testing.T) {
	gate := NewTestConfirmationGate(false)
	signer := NewTestActionSigner()

	t.Run("cert_issuance", func(t *testing.T) {
		pipeline := NewActionPipeline(gate, signer)
		_, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
		if err == nil {
			t.Fatal("cert issuance should fail without confirmation")
		}
	})

	t.Run("cert_revocation", func(t *testing.T) {
		pipeline := NewActionPipeline(gate, signer)
		_, err := pipeline.Execute(context.Background(), validCertRevocationIntent())
		if err == nil {
			t.Fatal("cert revocation should fail without confirmation")
		}
	})

	t.Run("profile_signing", func(t *testing.T) {
		pipeline := NewActionPipeline(gate, signer)
		_, err := pipeline.Execute(context.Background(), validProfileSigningIntent())
		if err == nil {
			t.Fatal("profile signing should fail without confirmation")
		}
	})
}

// ============================================================
// Test 2: Action rejected without valid signature
// ============================================================

func TestAction_RejectedWithoutValidSignature(t *testing.T) {
	gate := NewTestConfirmationGate(true)
	// Signer with no key (will fail to sign)
	signer := &TestActionSigner{} // Zero-value = no key
	pipeline := NewActionPipeline(gate, signer)

	_, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
	if err == nil {
		t.Fatal("action should fail when signing key is unavailable")
	}

	// Verify audit logged the signing failure
	audit := pipeline.AuditLog()
	if len(audit) != 1 {
		t.Fatalf("expected 1 audit entry, got %d", len(audit))
	}
	if audit[0].Outcome != "SIGNING_FAILED" {
		t.Fatalf("expected SIGNING_FAILED, got %s", audit[0].Outcome)
	}
}

// ============================================================
// Test 3: Invalid or partial input rejected
// ============================================================

func TestAction_InvalidInputRejected(t *testing.T) {
	gate := NewTestConfirmationGate(true)
	signer := NewTestActionSigner()
	pipeline := NewActionPipeline(gate, signer)

	t.Run("missing_node_id", func(t *testing.T) {
		intent := &CertIssuanceIntent{
			Role:        "client",
			Platform:    "linux",
			ExpiresAt:   time.Now().Add(30 * 24 * time.Hour),
			Rationale:   "test",
			OperatorID:  "op",
			RequestedAt: time.Now(),
		}
		_, err := pipeline.Execute(context.Background(), intent)
		if err == nil {
			t.Fatal("should reject missing node ID")
		}
	})

	t.Run("invalid_role", func(t *testing.T) {
		intent := &CertIssuanceIntent{
			NodeID:      "node-001",
			Role:        "admin", // invalid
			Platform:    "linux",
			ExpiresAt:   time.Now().Add(30 * 24 * time.Hour),
			Rationale:   "test",
			OperatorID:  "op",
			RequestedAt: time.Now(),
		}
		_, err := pipeline.Execute(context.Background(), intent)
		if err == nil {
			t.Fatal("should reject invalid role")
		}
	})

	t.Run("expiry_in_past", func(t *testing.T) {
		intent := &CertIssuanceIntent{
			NodeID:      "node-001",
			Role:        "client",
			Platform:    "linux",
			ExpiresAt:   time.Now().Add(-24 * time.Hour), // Past
			Rationale:   "test",
			OperatorID:  "op",
			RequestedAt: time.Now(),
		}
		_, err := pipeline.Execute(context.Background(), intent)
		if err == nil {
			t.Fatal("should reject expiry in past")
		}
	})

	t.Run("missing_rationale", func(t *testing.T) {
		intent := &CertIssuanceIntent{
			NodeID:      "node-001",
			Role:        "relay",
			Platform:    "darwin",
			ExpiresAt:   time.Now().Add(30 * 24 * time.Hour),
			OperatorID:  "op",
			RequestedAt: time.Now(),
		}
		_, err := pipeline.Execute(context.Background(), intent)
		if err == nil {
			t.Fatal("should reject missing rationale")
		}
	})

	t.Run("revocation_wrong_acknowledgment", func(t *testing.T) {
		intent := &CertRevocationIntent{
			CertFingerprint: "abcdef0123456789",
			Rationale:       "compromised",
			OperatorID:      "op",
			Acknowledgment:  "yes", // Wrong phrase
			RequestedAt:     time.Now(),
		}
		_, err := pipeline.Execute(context.Background(), intent)
		if err == nil {
			t.Fatal("should reject wrong acknowledgment phrase")
		}
	})

	t.Run("revocation_invalid_fingerprint_length", func(t *testing.T) {
		intent := &CertRevocationIntent{
			CertFingerprint: "short",
			Rationale:       "test",
			OperatorID:      "op",
			Acknowledgment:  AcknowledgmentPhrase,
			RequestedAt:     time.Now(),
		}
		_, err := pipeline.Execute(context.Background(), intent)
		if err == nil {
			t.Fatal("should reject invalid fingerprint length")
		}
	})

	t.Run("profile_missing_data", func(t *testing.T) {
		intent := &ProfileSigningIntent{
			ProfileID:   "test-profile",
			ProfileJSON: nil, // Missing
			OperatorID:  "op",
			Rationale:   "test",
			RequestedAt: time.Now(),
		}
		_, err := pipeline.Execute(context.Background(), intent)
		if err == nil {
			t.Fatal("should reject missing profile data")
		}
	})

	// Verify ALL validation failures are logged
	audit := pipeline.AuditLog()
	validationFailures := 0
	for _, entry := range audit {
		if entry.Outcome == "VALIDATION_FAILED" {
			validationFailures++
		}
	}
	if validationFailures != 7 {
		t.Fatalf("expected 7 validation failures logged, got %d", validationFailures)
	}
}

// ============================================================
// Test 4: Signed artifacts validate correctly
// ============================================================

func TestAction_SignedArtifactsValidate(t *testing.T) {
	gate := NewTestConfirmationGate(true)
	signer := NewTestActionSigner()
	pipeline := NewActionPipeline(gate, signer)

	t.Run("cert_issuance_artifact", func(t *testing.T) {
		artifact, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
		if err != nil {
			t.Fatalf("pipeline failed: %v", err)
		}
		if err := VerifyArtifact(artifact, signer.PublicKey()); err != nil {
			t.Fatalf("artifact verification failed: %v", err)
		}
	})

	t.Run("revocation_artifact", func(t *testing.T) {
		artifact, err := pipeline.Execute(context.Background(), validCertRevocationIntent())
		if err != nil {
			t.Fatalf("pipeline failed: %v", err)
		}
		if err := VerifyArtifact(artifact, signer.PublicKey()); err != nil {
			t.Fatalf("artifact verification failed: %v", err)
		}
	})

	t.Run("profile_signing_artifact", func(t *testing.T) {
		artifact, err := pipeline.Execute(context.Background(), validProfileSigningIntent())
		if err != nil {
			t.Fatalf("pipeline failed: %v", err)
		}
		if err := VerifyArtifact(artifact, signer.PublicKey()); err != nil {
			t.Fatalf("artifact verification failed: %v", err)
		}
	})

	t.Run("tampered_payload_detected", func(t *testing.T) {
		artifact, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
		if err != nil {
			t.Fatalf("pipeline failed: %v", err)
		}
		// Tamper with payload
		artifact.Payload = []byte(`{"tampered": true}`)
		// Verification should fail
		err = VerifyArtifact(artifact, signer.PublicKey())
		if err == nil {
			t.Fatal("tampered artifact should fail verification")
		}
	})

	t.Run("wrong_key_rejected", func(t *testing.T) {
		artifact, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
		if err != nil {
			t.Fatalf("pipeline failed: %v", err)
		}
		// Verify with a different key
		wrongSigner := NewTestActionSigner()
		err = VerifyArtifact(artifact, wrongSigner.PublicKey())
		if err == nil {
			t.Fatal("artifact should fail verification with wrong key")
		}
	})
}

// ============================================================
// Test 5: No runtime mutation during admin actions
// ============================================================

func TestAction_NoRuntimeMutation(t *testing.T) {
	profile := runtime.CreateDefaultProfile()
	now := time.Now()
	c := &cert.MembershipCertificate{
		NodeID:    "no-mutation-test",
		PublicKey: make([]byte, 32),
		Role:     "client",
		Platform: "linux",
		NotBefore: now.Add(-1 * time.Hour),
		NotAfter:  now.Add(30 * 24 * time.Hour),
		AdminSig: []byte("sig"),
	}
	adapter := NewReadOnlyAdapter(nil, c, profile)

	// Take snapshot before action
	snapBefore := adapter.TakeSnapshot()

	// Execute admin action
	gate := NewTestConfirmationGate(true)
	signer := NewTestActionSigner()
	pipeline := NewActionPipeline(gate, signer)

	_, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
	if err != nil {
		t.Fatalf("pipeline failed: %v", err)
	}

	// Take snapshot after action
	snapAfter := adapter.TakeSnapshot()

	// Verify runtime state unchanged
	if snapBefore.Certificate.NodeID != snapAfter.Certificate.NodeID {
		t.Fatal("certificate state mutated by admin action")
	}
	if snapBefore.Certificate.Role != snapAfter.Certificate.Role {
		t.Fatal("certificate role mutated by admin action")
	}
	if snapBefore.Profile.ProfileID != snapAfter.Profile.ProfileID {
		t.Fatal("profile mutated by admin action")
	}
	if snapBefore.Runtime.State != snapAfter.Runtime.State {
		t.Fatal("runtime state mutated by admin action")
	}
}

// ============================================================
// Test 6: Panel failure does not affect runtime
// ============================================================

func TestAction_PanelFailureIsolated(t *testing.T) {
	profile := runtime.CreateDefaultProfile()
	adapter := NewReadOnlyAdapter(nil, nil, profile)

	gate := NewTestConfirmationGate(false) // Will deny
	signer := NewTestActionSigner()
	pipeline := NewActionPipeline(gate, signer)

	// Execute action that will fail
	_, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
	if err == nil {
		t.Fatal("expected action to fail")
	}

	// Verify adapter still functional
	snap := adapter.TakeSnapshot()
	if snap.Profile.ProfileID != "default_normal" {
		t.Fatal("profile corrupted by failed action")
	}

	// Verify pipeline recovers after failure
	gate.SetApproval(true)
	artifact, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
	if err != nil {
		t.Fatalf("pipeline should recover after previous failure: %v", err)
	}
	if artifact == nil {
		t.Fatal("artifact should be non-nil on success")
	}
}

// ============================================================
// Test 7: Audit log correctness and immutability
// ============================================================

func TestAction_AuditLogCorrectAndImmutable(t *testing.T) {
	gate := NewTestConfirmationGate(true)
	signer := NewTestActionSigner()
	pipeline := NewActionPipeline(gate, signer)

	// Execute multiple actions
	pipeline.Execute(context.Background(), validCertIssuanceIntent())
	pipeline.Execute(context.Background(), validCertRevocationIntent())

	// Deny next action
	gate.SetApproval(false)
	pipeline.Execute(context.Background(), validProfileSigningIntent())

	audit := pipeline.AuditLog()

	// Verify count
	if len(audit) != 3 {
		t.Fatalf("expected 3 audit entries, got %d", len(audit))
	}

	// Verify ordering
	if audit[0].ActionType != "CERT_ISSUANCE" {
		t.Fatalf("expected first entry CERT_ISSUANCE, got %s", audit[0].ActionType)
	}
	if audit[1].ActionType != "CERT_REVOCATION" {
		t.Fatalf("expected second entry CERT_REVOCATION, got %s", audit[1].ActionType)
	}
	if audit[2].ActionType != "PROFILE_SIGNING" {
		t.Fatalf("expected third entry PROFILE_SIGNING, got %s", audit[2].ActionType)
	}

	// Verify outcomes
	if audit[0].Outcome != "SUCCESS" {
		t.Fatalf("expected first SUCCESS, got %s", audit[0].Outcome)
	}
	if audit[1].Outcome != "SUCCESS" {
		t.Fatalf("expected second SUCCESS, got %s", audit[1].Outcome)
	}
	if audit[2].Outcome != "CONFIRMATION_DENIED" {
		t.Fatalf("expected third CONFIRMATION_DENIED, got %s", audit[2].Outcome)
	}

	// Verify successful entries have signature IDs
	if audit[0].SignatureID == "" {
		t.Fatal("successful action should have signature ID")
	}

	// Verify immutability: modify returned slice
	audit[0].Outcome = "TAMPERED"
	audit2 := pipeline.AuditLog()
	if audit2[0].Outcome == "TAMPERED" {
		t.Fatal("audit log returned a reference — mutation leaked")
	}
	if audit2[0].Outcome != "SUCCESS" {
		t.Fatal("original audit entry corrupted")
	}
}

// ============================================================
// Test 8: Deterministic behavior for same inputs
// ============================================================

func TestAction_DeterministicBehavior(t *testing.T) {
	// Use a fixed key for deterministic signing.
	// Ed25519 signing is deterministic: same key + same message = same signature.
	seed := make([]byte, 32) // All zeros = deterministic seed
	privKey := ed25519.NewKeyFromSeed(seed)
	signer := NewTestActionSignerFromKey(privKey)
	gate := NewTestConfirmationGate(true)

	// Create identical intents with fixed timestamps
	fixedTime := time.Date(2026, 1, 28, 12, 0, 0, 0, time.UTC)
	intent1 := &CertIssuanceIntent{
		NodeID:      "deterministic-node",
		Role:        "client",
		Platform:    "linux",
		ExpiresAt:   fixedTime.Add(30 * 24 * time.Hour),
		Rationale:   "determinism test",
		OperatorID:  "test-op",
		RequestedAt: fixedTime,
	}
	intent2 := &CertIssuanceIntent{
		NodeID:      "deterministic-node",
		Role:        "client",
		Platform:    "linux",
		ExpiresAt:   fixedTime.Add(30 * 24 * time.Hour),
		Rationale:   "determinism test",
		OperatorID:  "test-op",
		RequestedAt: fixedTime,
	}

	pipeline1 := NewActionPipeline(gate, signer)
	pipeline2 := NewActionPipeline(gate, signer)

	artifact1, err1 := pipeline1.Execute(context.Background(), intent1)
	artifact2, err2 := pipeline2.Execute(context.Background(), intent2)

	if err1 != nil || err2 != nil {
		t.Fatalf("pipelines failed: %v / %v", err1, err2)
	}

	// Signatures MUST be identical (Ed25519 is deterministic)
	if artifact1.Signature != artifact2.Signature {
		t.Fatal("Ed25519 signing is not deterministic — same input produced different signatures")
	}

	// Intent hashes MUST be identical
	if artifact1.IntentHash != artifact2.IntentHash {
		t.Fatal("intent hash is not deterministic — same input produced different hashes")
	}

	// Payload MUST be identical
	if string(artifact1.Payload) != string(artifact2.Payload) {
		t.Fatal("payload serialization is not deterministic")
	}
}

// ============================================================
// Integration: Full pipeline with verification
// ============================================================

func TestAction_FullPipelineIntegration(t *testing.T) {
	gate := NewTestConfirmationGate(true)
	signer := NewTestActionSigner()
	pipeline := NewActionPipeline(gate, signer)

	// Issue certificate
	issuanceArtifact, err := pipeline.Execute(context.Background(), validCertIssuanceIntent())
	if err != nil {
		t.Fatalf("cert issuance failed: %v", err)
	}
	if err := VerifyArtifact(issuanceArtifact, signer.PublicKey()); err != nil {
		t.Fatalf("issuance artifact verification failed: %v", err)
	}

	// Revoke certificate
	revocationArtifact, err := pipeline.Execute(context.Background(), validCertRevocationIntent())
	if err != nil {
		t.Fatalf("cert revocation failed: %v", err)
	}
	if err := VerifyArtifact(revocationArtifact, signer.PublicKey()); err != nil {
		t.Fatalf("revocation artifact verification failed: %v", err)
	}

	// Sign profile
	profileArtifact, err := pipeline.Execute(context.Background(), validProfileSigningIntent())
	if err != nil {
		t.Fatalf("profile signing failed: %v", err)
	}
	if err := VerifyArtifact(profileArtifact, signer.PublicKey()); err != nil {
		t.Fatalf("profile artifact verification failed: %v", err)
	}

	// Verify audit completeness
	audit := pipeline.AuditLog()
	if len(audit) != 3 {
		t.Fatalf("expected 3 audit entries, got %d", len(audit))
	}
	for _, entry := range audit {
		if entry.Outcome != "SUCCESS" {
			t.Fatalf("expected all entries SUCCESS, got %s for %s", entry.Outcome, entry.ActionType)
		}
		if entry.IntentHash == "" {
			t.Fatal("missing intent hash in audit entry")
		}
		if entry.SignatureID == "" {
			t.Fatal("missing signature ID in audit entry")
		}
	}
}

// ============================================================
// Helper: Valid intent constructors for tests
// ============================================================

func validCertIssuanceIntent() *CertIssuanceIntent {
	return &CertIssuanceIntent{
		NodeID:      "test-node-001",
		Role:        "client",
		Platform:    "linux",
		ExpiresAt:   time.Now().Add(30 * 24 * time.Hour),
		Rationale:   "test issuance for automated verification",
		OperatorID:  "test-operator",
		RequestedAt: time.Now(),
	}
}

func validCertRevocationIntent() *CertRevocationIntent {
	return &CertRevocationIntent{
		CertFingerprint: "abcdef0123456789",
		Rationale:       "test revocation for automated verification",
		OperatorID:      "test-operator",
		Acknowledgment:  AcknowledgmentPhrase,
		RequestedAt:     time.Now(),
	}
}

func validProfileSigningIntent() *ProfileSigningIntent {
	return &ProfileSigningIntent{
		ProfileID:   "test-profile-v1",
		ProfileJSON: []byte(`{"profile_id":"test-profile-v1","version":1,"gossip":{"fanout":3}}`),
		OperatorID:  "test-operator",
		Rationale:   "test profile signing for automated verification",
		RequestedAt: time.Now(),
	}
}
