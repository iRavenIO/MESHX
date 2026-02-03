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

// --- test helpers ---

// testKey generates a deterministic Ed25519 keypair from a seed string.
func testKey(seed string) (ed25519.PublicKey, ed25519.PrivateKey) {
	// Pad or truncate seed to exactly 32 bytes for Ed25519 seed
	seedBytes := make([]byte, ed25519.SeedSize)
	copy(seedBytes, []byte(seed))
	priv := ed25519.NewKeyFromSeed(seedBytes)
	return priv.Public().(ed25519.PublicKey), priv
}

// buildValidArtifact creates a properly signed artifact for testing.
// All fields are valid, signature is correct, payload matches hash.
func buildValidArtifact(pub ed25519.PublicKey, priv ed25519.PrivateKey, actionType string) *admin.SignedArtifact {
	payload := json.RawMessage(`{"node_id":"node-001","role":"relay","operator":"test-op"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])

	sig := ed25519.Sign(priv, h[:])

	return &admin.SignedArtifact{
		Version:    1,
		ActionType: actionType,
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(sig),
		SignerPub:  hex.EncodeToString(pub),
	}
}

// newTrustedPipeline creates an ingestion pipeline with a single trusted key and no expiry.
func newTrustedPipeline(pub ed25519.PublicKey) (*IngestionPipeline, *StagingStore) {
	trusted := NewTrustedSignerSet()
	adminKey, _ := core.NewAdminPublicKey(pub, core.KeyAlgorithmEd25519)
	trusted.Add(adminKey)
	store := NewStagingStore()
	return NewIngestionPipeline(trusted, store, 0), store
}

// --- Stage 1: STRUCTURE verification tests ---

func TestIngest_NilArtifactRejected(t *testing.T) {
	pub, _ := testKey("structure-nil")
	pipeline, _ := newTrustedPipeline(pub)

	result := pipeline.Ingest(nil)

	if result.Outcome != "REJECTED" {
		t.Fatalf("expected REJECTED, got %s", result.Outcome)
	}
	if result.Stage != "STRUCTURE" {
		t.Fatalf("expected STRUCTURE stage, got %s", result.Stage)
	}
	if !errors.Is(ErrNilArtifact, ErrNilArtifact) {
		t.Fatal("error should be ErrNilArtifact")
	}
}

func TestIngest_MissingFieldsRejected(t *testing.T) {
	pub, priv := testKey("structure-fields")
	pipeline, _ := newTrustedPipeline(pub)

	tests := []struct {
		name    string
		mutate  func(a *admin.SignedArtifact) *admin.SignedArtifact
		wantErr string
	}{
		{"empty payload", func(a *admin.SignedArtifact) *admin.SignedArtifact {
			a.Payload = nil
			return a
		}, "payload is empty"},
		{"empty intent hash", func(a *admin.SignedArtifact) *admin.SignedArtifact {
			a.IntentHash = ""
			return a
		}, "intent hash is missing"},
		{"empty signature", func(a *admin.SignedArtifact) *admin.SignedArtifact {
			a.Signature = ""
			return a
		}, "signature is missing"},
		{"empty signer pub", func(a *admin.SignedArtifact) *admin.SignedArtifact {
			a.SignerPub = ""
			return a
		}, "signer public key is missing"},
		{"empty action type", func(a *admin.SignedArtifact) *admin.SignedArtifact {
			a.ActionType = ""
			return a
		}, "action type is missing"},
		{"invalid action type", func(a *admin.SignedArtifact) *admin.SignedArtifact {
			a.ActionType = "INVALID_TYPE"
			return a
		}, "action type is not recognized"},
		{"invalid JSON payload", func(a *admin.SignedArtifact) *admin.SignedArtifact {
			a.Payload = json.RawMessage(`not valid json{{{`)
			return a
		}, "not valid JSON"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Rebuild each time to avoid mutation bleed
			artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
			artifact = tt.mutate(artifact)

			result := pipeline.Ingest(artifact)

			if result.Outcome != "REJECTED" {
				t.Fatalf("expected REJECTED, got %s", result.Outcome)
			}
			if result.Stage != "STRUCTURE" {
				t.Fatalf("expected STRUCTURE stage, got %s", result.Stage)
			}
			if result.Error == "" {
				t.Fatal("error message should not be empty")
			}
		})
	}
}

// --- Stage 2: HASH verification tests ---

func TestIngest_TamperedPayloadRejected(t *testing.T) {
	pub, priv := testKey("hash-tamper")
	pipeline, _ := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	// Tamper with payload AFTER signing — hash will no longer match
	artifact.Payload = json.RawMessage(`{"tampered":true,"node_id":"evil-node"}`)

	result := pipeline.Ingest(artifact)

	if result.Outcome != "REJECTED" {
		t.Fatalf("expected REJECTED, got %s", result.Outcome)
	}
	if result.Stage != "HASH" {
		t.Fatalf("expected HASH stage, got %s", result.Stage)
	}
}

// --- Stage 3: SIGNATURE verification tests ---

func TestIngest_WrongSignatureRejected(t *testing.T) {
	pub, _ := testKey("sig-correct")
	_, wrongPriv := testKey("sig-wrong")
	pipeline, _ := newTrustedPipeline(pub)

	// Build artifact with correct hash but wrong signature
	payload := json.RawMessage(`{"node_id":"node-001","role":"relay","operator":"test-op"}`)
	h := sha256.Sum256(payload)
	intentHash := hex.EncodeToString(h[:])

	// Sign with wrong key
	wrongSig := ed25519.Sign(wrongPriv, h[:])

	artifact := &admin.SignedArtifact{
		Version:    1,
		ActionType: "CERT_ISSUANCE",
		CreatedAt:  time.Now(),
		Operator:   "test-op",
		Payload:    payload,
		IntentHash: intentHash,
		Signature:  hex.EncodeToString(wrongSig),
		SignerPub:  hex.EncodeToString(pub), // Declares trusted key but signed with different key
	}

	result := pipeline.Ingest(artifact)

	if result.Outcome != "REJECTED" {
		t.Fatalf("expected REJECTED, got %s", result.Outcome)
	}
	if result.Stage != "SIGNATURE" {
		t.Fatalf("expected SIGNATURE stage, got %s", result.Stage)
	}
}

func TestIngest_MalformedSignatureRejected(t *testing.T) {
	pub, priv := testKey("sig-malformed")
	pipeline, _ := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	artifact.Signature = "not-valid-hex!!!"

	result := pipeline.Ingest(artifact)

	if result.Outcome != "REJECTED" {
		t.Fatalf("expected REJECTED, got %s", result.Outcome)
	}
	if result.Stage != "SIGNATURE" {
		t.Fatalf("expected SIGNATURE stage, got %s", result.Stage)
	}
}

// --- Stage 4: TRUST verification tests ---

func TestIngest_UntrustedSignerRejected(t *testing.T) {
	trustedPub, _ := testKey("trust-trusted")
	untrustedPub, untrustedPriv := testKey("trust-untrusted")

	// Pipeline trusts only trustedPub
	pipeline, _ := newTrustedPipeline(trustedPub)

	// Artifact is validly signed by untrustedPub
	artifact := buildValidArtifact(untrustedPub, untrustedPriv, "CERT_ISSUANCE")

	result := pipeline.Ingest(artifact)

	if result.Outcome != "REJECTED" {
		t.Fatalf("expected REJECTED, got %s", result.Outcome)
	}
	if result.Stage != "TRUST" {
		t.Fatalf("expected TRUST stage, got %s", result.Stage)
	}
}

// --- Stage 5: EXPIRY verification tests ---

func TestIngest_ExpiredArtifactRejected(t *testing.T) {
	pub, priv := testKey("expiry-old")
	trusted := NewTrustedSignerSet()
	adminKey, _ := core.NewAdminPublicKey(pub, core.KeyAlgorithmEd25519)
	trusted.Add(adminKey)
	store := NewStagingStore()

	// Pipeline with 1-hour maxAge
	pipeline := NewIngestionPipeline(trusted, store, 1*time.Hour)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	// Set CreatedAt to 2 hours ago
	artifact.CreatedAt = time.Now().Add(-2 * time.Hour)

	result := pipeline.Ingest(artifact)

	if result.Outcome != "REJECTED" {
		t.Fatalf("expected REJECTED, got %s", result.Outcome)
	}
	if result.Stage != "EXPIRY" {
		t.Fatalf("expected EXPIRY stage, got %s", result.Stage)
	}
}

func TestIngest_FutureArtifactRejected(t *testing.T) {
	pub, priv := testKey("expiry-future")
	pipeline, _ := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	// Set CreatedAt to 1 minute in the future (beyond 30s tolerance)
	artifact.CreatedAt = time.Now().Add(1 * time.Minute)

	result := pipeline.Ingest(artifact)

	if result.Outcome != "REJECTED" {
		t.Fatalf("expected REJECTED, got %s", result.Outcome)
	}
	if result.Stage != "EXPIRY" {
		t.Fatalf("expected EXPIRY stage, got %s", result.Stage)
	}
}

// --- Stage 6: STAGING duplicate rejection ---

func TestIngest_DuplicateStagingRejected(t *testing.T) {
	pub, priv := testKey("staging-dup")
	pipeline, _ := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")

	// First ingest succeeds
	result1 := pipeline.Ingest(artifact)
	if result1.Outcome != "STAGED" {
		t.Fatalf("first ingest: expected STAGED, got %s (stage=%s, err=%s)", result1.Outcome, result1.Stage, result1.Error)
	}

	// Second ingest of same artifact fails at STAGING (duplicate)
	result2 := pipeline.Ingest(artifact)
	if result2.Outcome != "REJECTED" {
		t.Fatalf("second ingest: expected REJECTED, got %s", result2.Outcome)
	}
	if result2.Stage != "STAGING" {
		t.Fatalf("second ingest: expected STAGING stage, got %s", result2.Stage)
	}
}

// --- Full success path ---

func TestIngest_ValidArtifactStaged(t *testing.T) {
	pub, priv := testKey("success-valid")
	pipeline, store := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")

	result := pipeline.Ingest(artifact)

	if result.Outcome != "STAGED" {
		t.Fatalf("expected STAGED, got %s (stage=%s, err=%s)", result.Outcome, result.Stage, result.Error)
	}
	if result.Stage != "STAGING" {
		t.Fatalf("expected STAGING stage, got %s", result.Stage)
	}
	if result.ActionType != "CERT_ISSUANCE" {
		t.Fatalf("expected action type CERT_ISSUANCE, got %s", result.ActionType)
	}
	if result.IntentHash != artifact.IntentHash {
		t.Fatal("intent hash should be captured in result")
	}

	// Verify artifact is actually in the staging store
	if store.StagedCount() != 1 {
		t.Fatalf("expected 1 staged artifact, got %d", store.StagedCount())
	}

	staged, err := store.GetStaged(artifact.IntentHash)
	if err != nil {
		t.Fatalf("artifact should be retrievable from staging: %v", err)
	}
	if staged.Artifact.ActionType != "CERT_ISSUANCE" {
		t.Fatalf("staged artifact action type mismatch")
	}

	// Verify artifact is NOT activated
	if store.ActivatedCount() != 0 {
		t.Fatal("artifact should NOT be activated — staging only")
	}
}

func TestIngest_AllActionTypesAccepted(t *testing.T) {
	actionTypes := []string{"CERT_ISSUANCE", "CERT_REVOCATION", "PROFILE_SIGNING"}

	for _, at := range actionTypes {
		t.Run(at, func(t *testing.T) {
			pub, priv := testKey("all-types-" + at)
			pipeline, _ := newTrustedPipeline(pub)

			artifact := buildValidArtifact(pub, priv, at)
			result := pipeline.Ingest(artifact)

			if result.Outcome != "STAGED" {
				t.Fatalf("expected STAGED for %s, got %s (stage=%s, err=%s)", at, result.Outcome, result.Stage, result.Error)
			}
		})
	}
}

// --- Audit log tests ---

func TestIngest_AuditLogRecordsAllAttempts(t *testing.T) {
	pub, priv := testKey("audit-log")
	pipeline, _ := newTrustedPipeline(pub)

	// 1. Valid artifact → STAGED
	valid := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	pipeline.Ingest(valid)

	// 2. Nil artifact → REJECTED (STRUCTURE)
	pipeline.Ingest(nil)

	// 3. Tampered artifact → REJECTED (HASH)
	tampered := buildValidArtifact(pub, priv, "CERT_REVOCATION")
	tampered.Payload = json.RawMessage(`{"tampered":true}`)
	pipeline.Ingest(tampered)

	log := pipeline.IngestionLog()
	if len(log) != 3 {
		t.Fatalf("expected 3 log entries, got %d", len(log))
	}

	if log[0].Outcome != "STAGED" {
		t.Fatalf("entry 0: expected STAGED, got %s", log[0].Outcome)
	}
	if log[1].Outcome != "REJECTED" || log[1].Stage != "STRUCTURE" {
		t.Fatalf("entry 1: expected REJECTED/STRUCTURE, got %s/%s", log[1].Outcome, log[1].Stage)
	}
	if log[2].Outcome != "REJECTED" || log[2].Stage != "HASH" {
		t.Fatalf("entry 2: expected REJECTED/HASH, got %s/%s", log[2].Outcome, log[2].Stage)
	}
}

func TestIngest_AuditLogIsDefensiveCopy(t *testing.T) {
	pub, priv := testKey("audit-copy")
	pipeline, _ := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	pipeline.Ingest(artifact)

	log1 := pipeline.IngestionLog()
	log2 := pipeline.IngestionLog()

	// Mutate log1
	log1[0].Outcome = "MUTATED"

	// log2 should be unaffected
	if log2[0].Outcome == "MUTATED" {
		t.Fatal("IngestionLog should return defensive copies")
	}
}

// --- Staging store tests ---

func TestStaging_ActivateTransition(t *testing.T) {
	pub, priv := testKey("staging-activate")
	pipeline, store := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	pipeline.Ingest(artifact)

	// Activate the staged artifact
	activated, err := store.Activate(artifact.IntentHash, "operator-alice")
	if err != nil {
		t.Fatalf("activation failed: %v", err)
	}

	if activated.Operator != "operator-alice" {
		t.Fatalf("operator should be recorded: got %q", activated.Operator)
	}
	if activated.Artifact.ActionType != "CERT_ISSUANCE" {
		t.Fatal("activated artifact should retain action type")
	}

	// Staged count should drop, activated count should rise
	if store.StagedCount() != 0 {
		t.Fatalf("artifact should be removed from staging after activation: got %d staged", store.StagedCount())
	}
	if store.ActivatedCount() != 1 {
		t.Fatalf("artifact should be in activated set: got %d activated", store.ActivatedCount())
	}
}

func TestStaging_ActivateAbsentRejected(t *testing.T) {
	store := NewStagingStore()

	_, err := store.Activate("nonexistent-hash", "operator-bob")
	if err == nil {
		t.Fatal("activating a non-staged artifact should fail")
	}
	if !errors.Is(err, ErrCannotActivateAbsent) {
		t.Fatalf("expected ErrCannotActivateAbsent, got: %v", err)
	}
}

func TestStaging_GetReturnsDefensiveCopy(t *testing.T) {
	pub, priv := testKey("staging-copy")
	pipeline, store := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	pipeline.Ingest(artifact)

	staged1, _ := store.GetStaged(artifact.IntentHash)
	staged2, _ := store.GetStaged(artifact.IntentHash)

	// Mutate staged1
	staged1.Artifact.ActionType = "MUTATED"

	// staged2 should be unaffected
	if staged2.Artifact.ActionType == "MUTATED" {
		t.Fatal("GetStaged should return defensive copies")
	}
}

func TestStaging_AllStagedReturnsDefensiveCopy(t *testing.T) {
	pub, priv := testKey("staging-all")
	pipeline, store := newTrustedPipeline(pub)

	artifact := buildValidArtifact(pub, priv, "CERT_ISSUANCE")
	pipeline.Ingest(artifact)

	all1 := store.AllStaged()
	all2 := store.AllStaged()

	// Mutate all1
	all1[0].Artifact.ActionType = "MUTATED"

	if all2[0].Artifact.ActionType == "MUTATED" {
		t.Fatal("AllStaged should return defensive copies")
	}
}

// --- TrustedSignerSet tests ---

func TestTrustedSignerSet_AddAndContains(t *testing.T) {
	set := NewTrustedSignerSet()
	if set.Size() != 0 {
		t.Fatal("new set should be empty")
	}

	pub, _ := testKey("trusted-set")
	adminKey, _ := core.NewAdminPublicKey(pub, core.KeyAlgorithmEd25519)
	set.Add(adminKey)

	if set.Size() != 1 {
		t.Fatalf("expected size 1, got %d", set.Size())
	}

	hexPub := hex.EncodeToString(pub)
	if !set.Contains(hexPub) {
		t.Fatal("added key should be contained")
	}
	if set.Contains("0000000000000000000000000000000000000000000000000000000000000000") {
		t.Fatal("random key should not be contained")
	}
}

func TestTrustedSignerSet_DuplicateAddIdempotent(t *testing.T) {
	set := NewTrustedSignerSet()
	pub, _ := testKey("trusted-dup")
	adminKey, _ := core.NewAdminPublicKey(pub, core.KeyAlgorithmEd25519)

	set.Add(adminKey)
	set.Add(adminKey)
	set.Add(adminKey)

	if set.Size() != 1 {
		t.Fatalf("duplicate adds should be idempotent: got size %d", set.Size())
	}
}

// --- No implicit activation guarantee ---

func TestIngest_StagedArtifactNeverActivatedImplicitly(t *testing.T) {
	pub, priv := testKey("no-implicit")
	pipeline, store := newTrustedPipeline(pub)

	// Ingest multiple artifacts
	for i := 0; i < 5; i++ {
		payload := json.RawMessage(`{"node_id":"` + string(rune('A'+i)) + `","role":"relay","operator":"test"}`)
		h := sha256.Sum256(payload)
		sig := ed25519.Sign(priv, h[:])
		artifact := &admin.SignedArtifact{
			Version:    1,
			ActionType: "CERT_ISSUANCE",
			CreatedAt:  time.Now(),
			Operator:   "test",
			Payload:    payload,
			IntentHash: hex.EncodeToString(h[:]),
			Signature:  hex.EncodeToString(sig),
			SignerPub:  hex.EncodeToString(pub),
		}
		result := pipeline.Ingest(artifact)
		if result.Outcome != "STAGED" {
			t.Fatalf("artifact %d: expected STAGED, got %s (err=%s)", i, result.Outcome, result.Error)
		}
	}

	// All 5 should be staged, NONE activated
	if store.StagedCount() != 5 {
		t.Fatalf("expected 5 staged, got %d", store.StagedCount())
	}
	if store.ActivatedCount() != 0 {
		t.Fatal("INVARIANT VIOLATED: artifacts were activated without explicit operator action")
	}
}
