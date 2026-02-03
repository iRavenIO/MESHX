package activation

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/admin"
)

// --- End-to-end smoke tests ---
// These tests validate the FULL operator lifecycle:
// bootstrap → issue artifact → distribute (ingest) → stage → activate → verify
//
// Each test simulates a complete operational scenario as an operator would
// perform it in production.

// testPipeline creates a full ActionPipeline with test gate and signer.
func testPipeline(privKey ed25519.PrivateKey) *admin.ActionPipeline {
	gate := admin.NewTestConfirmationGate(true)
	signer := admin.NewTestActionSignerFromKey(privKey)
	return admin.NewActionPipeline(gate, signer)
}

// --- Smoke Test 1: Full lifecycle — bootstrap → issue → ingest → stage → activate ---

func TestE2E_FullLifecycle_BootstrapIssueIngestStageActivate(t *testing.T) {
	// Step 1: Bootstrap — establish trusted signer
	adminPub, adminPriv := testKey("e2e-admin")
	trusted := NewTrustedSignerSet()
	adminKey, _ := core.NewAdminPublicKey(adminPub, core.KeyAlgorithmEd25519)
	trusted.Add(adminKey)

	store := NewStagingStore()
	pipeline := NewIngestionPipeline(trusted, store, 0)

	// Step 2: Produce issuance artifact via ActionPipeline
	actionPipeline := testPipeline(adminPriv)

	intent := &admin.CertIssuanceIntent{
		NodeID:      "node-e2e-001",
		Role:        "relay",
		Platform:    "linux",
		ExpiresAt:   time.Now().Add(365 * 24 * time.Hour),
		Rationale:   "E2E smoke test enrollment",
		OperatorID:  "operator-e2e",
		RequestedAt: time.Now(),
	}

	artifact, err := actionPipeline.Execute(nil, intent)
	if err != nil {
		t.Fatalf("artifact production failed: %v", err)
	}

	// Step 3: Distribute (ingest) — simulate receiving the artifact
	result := pipeline.Ingest(artifact)
	if result.Outcome != "STAGED" {
		t.Fatalf("ingestion failed: stage=%s err=%s", result.Stage, result.Error)
	}

	// Step 4: Verify artifact is staged but NOT activated
	if store.StagedCount() != 1 {
		t.Fatalf("expected 1 staged, got %d", store.StagedCount())
	}
	if store.ActivatedCount() != 0 {
		t.Fatal("artifact must not be activated implicitly")
	}

	// Step 5: Explicit operator activation
	activated, err := store.Activate(artifact.IntentHash, "operator-e2e")
	if err != nil {
		t.Fatalf("activation failed: %v", err)
	}

	if activated.Operator != "operator-e2e" {
		t.Fatalf("operator not recorded: got %q", activated.Operator)
	}
	if store.StagedCount() != 0 {
		t.Fatal("artifact should move out of staging on activation")
	}
	if store.ActivatedCount() != 1 {
		t.Fatal("artifact should be in activated set")
	}

	// Step 6: Verify the activated artifact independently
	if err := admin.VerifyArtifact(activated.Artifact, adminPub); err != nil {
		t.Fatalf("independent verification failed: %v", err)
	}
}

// --- Smoke Test 2: All three action types through full lifecycle ---

func TestE2E_AllActionTypes_FullLifecycle(t *testing.T) {
	adminPub, adminPriv := testKey("e2e-all-types")

	tests := []struct {
		name   string
		intent admin.ActionIntent
	}{
		{"CERT_ISSUANCE", &admin.CertIssuanceIntent{
			NodeID: "node-issue", Role: "exit", Platform: "darwin",
			ExpiresAt: time.Now().Add(365 * 24 * time.Hour),
			Rationale: "All-types test", OperatorID: "test-op",
			RequestedAt: time.Now(),
		}},
		{"CERT_REVOCATION", &admin.CertRevocationIntent{
			CertFingerprint: "abcdef0123456789",
			Rationale:       "All-types test", OperatorID: "test-op",
			Acknowledgment:  admin.AcknowledgmentPhrase,
			RequestedAt:     time.Now(),
		}},
		{"PROFILE_SIGNING", &admin.ProfileSigningIntent{
			ProfileID: "profile-001", ProfileJSON: []byte(`{"type":"normal"}`),
			OperatorID: "test-op", Rationale: "All-types test",
			RequestedAt: time.Now(),
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trusted := NewTrustedSignerSet()
			adminKey, _ := core.NewAdminPublicKey(adminPub, core.KeyAlgorithmEd25519)
			trusted.Add(adminKey)
			store := NewStagingStore()
			ingestPipeline := NewIngestionPipeline(trusted, store, 0)
			actionPipeline := testPipeline(adminPriv)

			// Produce
			artifact, err := actionPipeline.Execute(nil, tt.intent)
			if err != nil {
				t.Fatalf("produce failed: %v", err)
			}

			// Ingest
			result := ingestPipeline.Ingest(artifact)
			if result.Outcome != "STAGED" {
				t.Fatalf("ingest failed: stage=%s err=%s", result.Stage, result.Error)
			}

			// Activate
			activated, err := store.Activate(artifact.IntentHash, "test-op")
			if err != nil {
				t.Fatalf("activate failed: %v", err)
			}

			// Verify
			if err := admin.VerifyArtifact(activated.Artifact, adminPub); err != nil {
				t.Fatalf("verify failed: %v", err)
			}
		})
	}
}

// --- Smoke Test 3: Bad artifact — all rejection paths in sequence ---

func TestE2E_BadArtifact_AllRejectionPaths(t *testing.T) {
	adminPub, adminPriv := testKey("e2e-bad")
	untrustedPub, untrustedPriv := testKey("e2e-untrusted")

	trusted := NewTrustedSignerSet()
	adminKey, _ := core.NewAdminPublicKey(adminPub, core.KeyAlgorithmEd25519)
	trusted.Add(adminKey)
	store := NewStagingStore()
	pipeline := NewIngestionPipeline(trusted, store, 1*time.Hour)

	rejections := []struct {
		name     string
		artifact *admin.SignedArtifact
		stage    string
	}{
		{"nil artifact", nil, "STRUCTURE"},
		{"empty payload", &admin.SignedArtifact{
			ActionType: "CERT_ISSUANCE", Payload: nil,
			IntentHash: "a", Signature: "b", SignerPub: "c",
		}, "STRUCTURE"},
		{"invalid action type", buildE2EArtifact(adminPub, adminPriv, "INVALID"), "STRUCTURE"},
		{"tampered payload", func() *admin.SignedArtifact {
			a := buildE2EArtifact(adminPub, adminPriv, "CERT_ISSUANCE")
			a.Payload = json.RawMessage(`{"tampered":true}`)
			return a
		}(), "HASH"},
		{"wrong signature", func() *admin.SignedArtifact {
			payload := json.RawMessage(`{"wrong":"sig"}`)
			h := sha256.Sum256(payload)
			wrongSig := ed25519.Sign(untrustedPriv, h[:])
			return &admin.SignedArtifact{
				Version: 1, ActionType: "CERT_ISSUANCE",
				CreatedAt: time.Now(), Operator: "test",
				Payload: payload, IntentHash: hex.EncodeToString(h[:]),
				Signature: hex.EncodeToString(wrongSig),
				SignerPub: hex.EncodeToString(adminPub), // Claims admin but signed with untrusted
			}
		}(), "SIGNATURE"},
		{"untrusted signer", buildE2EArtifact(untrustedPub, untrustedPriv, "CERT_ISSUANCE"), "TRUST"},
		{"expired artifact", func() *admin.SignedArtifact {
			a := buildE2EArtifact(adminPub, adminPriv, "CERT_ISSUANCE")
			a.CreatedAt = time.Now().Add(-2 * time.Hour) // 2 hours old, maxAge is 1 hour
			return a
		}(), "EXPIRY"},
		{"future artifact", func() *admin.SignedArtifact {
			a := buildE2EArtifact(adminPub, adminPriv, "CERT_ISSUANCE")
			a.CreatedAt = time.Now().Add(1 * time.Minute) // 1 minute in future (beyond 30s tolerance)
			return a
		}(), "EXPIRY"},
	}

	for _, tt := range rejections {
		t.Run(tt.name, func(t *testing.T) {
			result := pipeline.Ingest(tt.artifact)
			if result.Outcome != "REJECTED" {
				t.Fatalf("expected REJECTED, got %s (stage=%s err=%s)", result.Outcome, result.Stage, result.Error)
			}
			if result.Stage != tt.stage {
				t.Fatalf("expected stage %s, got %s (err=%s)", tt.stage, result.Stage, result.Error)
			}
		})
	}

	// Nothing should have been staged
	if store.StagedCount() != 0 {
		t.Fatalf("no artifacts should be staged after all rejections, got %d", store.StagedCount())
	}
}

// --- Smoke Test 4: Expired key — rotation required ---

func TestE2E_ExpiredKey_RotationLifecycle(t *testing.T) {
	oldPub, oldPriv := testKey("e2e-rotate-old")
	newPub, newPriv := testKey("e2e-rotate-new")

	// Step 1: Start with old key trusted
	trusted := NewTrustedSignerSet()
	oldAdminKey, _ := core.NewAdminPublicKey(oldPub, core.KeyAlgorithmEd25519)
	trusted.Add(oldAdminKey)

	// Step 2: Produce artifact with old key
	actionPipeline := testPipeline(oldPriv)

	rotationIntent := &KeyRotationIntent{
		OldKeyHex:   hex.EncodeToString(oldPub),
		NewKeyHex:   hex.EncodeToString(newPub),
		OperatorID:  "operator-rotate",
		Rationale:   "Key rotation smoke test",
		GracePeriod: 24 * time.Hour,
		RequestedAt: time.Now(),
	}

	// Validate intent
	if err := rotationIntent.Validate(); err != nil {
		t.Fatalf("rotation intent validation failed: %v", err)
	}

	// Produce base artifact (old key signs)
	baseArtifact, err := actionPipeline.Execute(nil, rotationIntent)
	if err != nil {
		t.Fatalf("base artifact production failed: %v", err)
	}

	// Step 3: Create dual-signature bridge
	bridge, err := SignWithNewKey(baseArtifact, newPriv, 24*time.Hour, "operator-rotate")
	if err != nil {
		t.Fatalf("bridge creation failed: %v", err)
	}

	// Step 4: Verify bridge
	if err := VerifyDualSignatureBridge(bridge, trusted); err != nil {
		t.Fatalf("bridge verification failed: %v", err)
	}

	// Step 5: Apply rotation
	record, err := ApplyRotation(bridge, trusted)
	if err != nil {
		t.Fatalf("rotation application failed: %v", err)
	}

	// Step 6: Both keys should be trusted during grace
	if !trusted.Contains(hex.EncodeToString(oldPub)) {
		t.Fatal("old key should remain trusted during grace")
	}
	if !trusted.Contains(hex.EncodeToString(newPub)) {
		t.Fatal("new key should be trusted after rotation")
	}

	// Step 7: New key can now produce valid artifacts
	newPipeline := testPipeline(newPriv)
	newIntent := &admin.CertIssuanceIntent{
		NodeID: "node-post-rotation", Role: "client", Platform: "darwin",
		ExpiresAt: time.Now().Add(365 * 24 * time.Hour),
		Rationale: "Post-rotation issuance", OperatorID: "operator-rotate",
		RequestedAt: time.Now(),
	}

	newArtifact, err := newPipeline.Execute(nil, newIntent)
	if err != nil {
		t.Fatalf("post-rotation artifact failed: %v", err)
	}

	// Ingest with updated trust set
	store := NewStagingStore()
	ingestPipeline := NewIngestionPipeline(trusted, store, 0)

	result := ingestPipeline.Ingest(newArtifact)
	if result.Outcome != "STAGED" {
		t.Fatalf("post-rotation ingest failed: stage=%s err=%s", result.Stage, result.Error)
	}

	// Step 8: Remove old key after grace
	if err := RemoveOldKey(record.OldKeyHex, trusted); err != nil {
		t.Fatalf("old key removal failed: %v", err)
	}

	if trusted.Contains(hex.EncodeToString(oldPub)) {
		t.Fatal("old key should be removed")
	}
	if trusted.Size() != 1 {
		t.Fatalf("expected 1 trusted key, got %d", trusted.Size())
	}
}

// --- Smoke Test 5: Partial distribution — some nodes accept, some reject ---

func TestE2E_PartialDistribution_DifferentTrustSets(t *testing.T) {
	adminPub, adminPriv := testKey("e2e-partial-admin")
	otherPub, _ := testKey("e2e-partial-other")

	// Produce artifact
	actionPipeline := testPipeline(adminPriv)
	intent := &admin.CertIssuanceIntent{
		NodeID: "node-partial", Role: "relay", Platform: "linux",
		ExpiresAt: time.Now().Add(365 * 24 * time.Hour),
		Rationale: "Partial distribution test", OperatorID: "test-op",
		RequestedAt: time.Now(),
	}

	artifact, err := actionPipeline.Execute(nil, intent)
	if err != nil {
		t.Fatalf("artifact production failed: %v", err)
	}

	// Node A: trusts adminPub → accepts
	trustedA := NewTrustedSignerSet()
	adminKey, _ := core.NewAdminPublicKey(adminPub, core.KeyAlgorithmEd25519)
	trustedA.Add(adminKey)
	storeA := NewStagingStore()
	pipelineA := NewIngestionPipeline(trustedA, storeA, 0)

	resultA := pipelineA.Ingest(artifact)
	if resultA.Outcome != "STAGED" {
		t.Fatalf("node A should accept: stage=%s err=%s", resultA.Stage, resultA.Error)
	}

	// Node B: trusts otherPub only → rejects
	trustedB := NewTrustedSignerSet()
	otherKey, _ := core.NewAdminPublicKey(otherPub, core.KeyAlgorithmEd25519)
	trustedB.Add(otherKey)
	storeB := NewStagingStore()
	pipelineB := NewIngestionPipeline(trustedB, storeB, 0)

	resultB := pipelineB.Ingest(artifact)
	if resultB.Outcome != "REJECTED" {
		t.Fatalf("node B should reject: got %s", resultB.Outcome)
	}
	if resultB.Stage != "TRUST" {
		t.Fatalf("node B should reject at TRUST: got %s", resultB.Stage)
	}

	// Node A has it staged, Node B does not
	if storeA.StagedCount() != 1 {
		t.Fatal("node A should have 1 staged artifact")
	}
	if storeB.StagedCount() != 0 {
		t.Fatal("node B should have 0 staged artifacts")
	}
}

// --- Performance baseline: artifact verification latency ---

func BenchmarkArtifactVerification(b *testing.B) {
	pub, priv := testKey("bench-verify")

	actionPipeline := testPipeline(priv)
	intent := &admin.CertIssuanceIntent{
		NodeID: "node-bench", Role: "relay", Platform: "linux",
		ExpiresAt: time.Now().Add(365 * 24 * time.Hour),
		Rationale: "Benchmark", OperatorID: "bench-op",
		RequestedAt: time.Now(),
	}

	artifact, err := actionPipeline.Execute(nil, intent)
	if err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := admin.VerifyArtifact(artifact, pub); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkIngestionPipeline(b *testing.B) {
	pub, priv := testKey("bench-ingest")

	actionPipeline := testPipeline(priv)
	intent := &admin.CertIssuanceIntent{
		NodeID: "node-bench-ingest", Role: "relay", Platform: "linux",
		ExpiresAt: time.Now().Add(365 * 24 * time.Hour),
		Rationale: "Benchmark", OperatorID: "bench-op",
		RequestedAt: time.Now(),
	}

	artifact, _ := actionPipeline.Execute(nil, intent)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		trusted := NewTrustedSignerSet()
		adminKey, _ := core.NewAdminPublicKey(pub, core.KeyAlgorithmEd25519)
		trusted.Add(adminKey)
		store := NewStagingStore()
		pipeline := NewIngestionPipeline(trusted, store, 0)
		pipeline.Ingest(artifact)
	}
}

// --- helper ---

func buildE2EArtifact(pub ed25519.PublicKey, priv ed25519.PrivateKey, actionType string) *admin.SignedArtifact {
	payload := json.RawMessage(`{"e2e_test":"smoke","node_id":"node-e2e"}`)
	h := sha256.Sum256(payload)
	sig := ed25519.Sign(priv, h[:])
	return &admin.SignedArtifact{
		Version:    1,
		ActionType: actionType,
		CreatedAt:  time.Now(),
		Operator:   "e2e-operator",
		Payload:    payload,
		IntentHash: hex.EncodeToString(h[:]),
		Signature:  hex.EncodeToString(sig),
		SignerPub:  hex.EncodeToString(pub),
	}
}
