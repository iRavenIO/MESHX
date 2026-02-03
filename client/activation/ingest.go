package activation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/admin"
)

// Ingestion errors — each maps to a specific verification stage failure.
var (
	ErrNilArtifact       = errors.New("artifact is nil")
	ErrEmptyPayload      = errors.New("artifact payload is empty")
	ErrEmptyIntentHash   = errors.New("artifact intent hash is missing")
	ErrEmptySignature    = errors.New("artifact signature is missing")
	ErrEmptySignerPub    = errors.New("artifact signer public key is missing")
	ErrEmptyActionType   = errors.New("artifact action type is missing")
	ErrInvalidActionType = errors.New("artifact action type is not recognized")
	ErrHashMismatch      = errors.New("intent hash does not match payload (tampered)")
	ErrSignatureInvalid  = errors.New("Ed25519 signature verification failed")
	ErrUntrustedSigner   = errors.New("artifact signer is not in the trusted key set")
	ErrArtifactExpired   = errors.New("artifact has expired")
	ErrFutureArtifact    = errors.New("artifact created_at is in the future")
	ErrUnparsablePayload = errors.New("artifact payload is not valid JSON")
)

// TrustedSignerSet is the set of admin public keys the ingestion pipeline trusts.
// Artifacts signed by keys outside this set are rejected as untrusted.
// Supports both Ed25519 and ECDSA-P256 keys.
//
// In production, this set is populated from the bootstrap state (admin public keys).
// In tests, it is populated explicitly.
type TrustedSignerSet struct {
	keys map[string]*core.AdminPublicKey // hex-encoded public key → admin key (with algorithm)
}

// NewTrustedSignerSet creates an empty trusted signer set.
func NewTrustedSignerSet() *TrustedSignerSet {
	return &TrustedSignerSet{
		keys: make(map[string]*core.AdminPublicKey),
	}
}

// Add registers a public key as trusted. Duplicate adds are idempotent.
func (t *TrustedSignerSet) Add(pub *core.AdminPublicKey) {
	if pub == nil {
		return
	}
	h := hex.EncodeToString(pub.Bytes())
	t.keys[h] = pub
}

// Contains checks whether a hex-encoded public key is in the trusted set.
func (t *TrustedSignerSet) Contains(hexPub string) bool {
	_, exists := t.keys[hexPub]
	return exists
}

// Get returns the AdminPublicKey for the given hex-encoded public key, or nil if not found.
func (t *TrustedSignerSet) Get(hexPub string) *core.AdminPublicKey {
	return t.keys[hexPub]
}

// Size returns the number of trusted keys.
func (t *TrustedSignerSet) Size() int {
	return len(t.keys)
}

// Remove removes a key from the trusted set by hex-encoded public key.
// This is an explicit operator action — no automatic removal.
func (t *TrustedSignerSet) Remove(hexPub string) {
	delete(t.keys, hexPub)
}

// IngestionResult records the outcome of an artifact ingestion attempt.
// Every attempt — successful or failed — produces a result for auditability.
type IngestionResult struct {
	Timestamp  time.Time `json:"timestamp"`
	ActionType string    `json:"action_type"`
	IntentHash string    `json:"intent_hash"`
	Outcome    string    `json:"outcome"` // STAGED | REJECTED
	Stage      string    `json:"stage"`   // STRUCTURE | HASH | SIGNATURE | TRUST | EXPIRY | STAGING
	Error      string    `json:"error,omitempty"`
}

// IngestionPipeline is the entry point for artifact ingestion.
//
// Pipeline stages (all mandatory, sequential, fail-fast):
//
//	Stage 1: STRUCTURE — artifact non-nil, all required fields present, valid JSON payload
//	Stage 2: HASH      — SHA-256 of payload matches declared IntentHash
//	Stage 3: SIGNATURE — Ed25519 signature over IntentHash is valid for declared signer
//	Stage 4: TRUST     — declared signer public key is in the trusted set
//	Stage 5: EXPIRY    — artifact CreatedAt is not in the future; optional MaxAge enforced
//	Stage 6: STAGING   — artifact placed into staging store (not applied)
//
// No artifact reaches the staging store without passing all 5 verification stages.
// No staged artifact is ever applied implicitly.
type IngestionPipeline struct {
	trusted *TrustedSignerSet
	store   *StagingStore
	log     []IngestionResult
	maxAge  time.Duration // 0 means no expiry enforcement
}

// NewIngestionPipeline creates a pipeline with the given trusted signer set and staging store.
// maxAge controls artifact expiry: if > 0, artifacts older than maxAge are rejected.
// Set maxAge to 0 to disable expiry enforcement (useful in tests).
func NewIngestionPipeline(trusted *TrustedSignerSet, store *StagingStore, maxAge time.Duration) *IngestionPipeline {
	return &IngestionPipeline{
		trusted: trusted,
		store:   store,
		log:     make([]IngestionResult, 0),
		maxAge:  maxAge,
	}
}

// Ingest runs an artifact through the full verification pipeline.
// On success, the artifact is staged (NOT applied).
// On failure, the artifact is rejected and the failure is logged.
//
// Returns the IngestionResult for audit purposes.
func (p *IngestionPipeline) Ingest(artifact *admin.SignedArtifact) *IngestionResult {
	result := &IngestionResult{
		Timestamp: time.Now(),
	}

	// Stage 1: STRUCTURE — required fields present, valid JSON payload
	if err := p.verifyStructure(artifact); err != nil {
		result.ActionType = safeActionType(artifact)
		result.IntentHash = safeIntentHash(artifact)
		result.Outcome = "REJECTED"
		result.Stage = "STRUCTURE"
		result.Error = err.Error()
		p.appendLog(*result)
		return result
	}

	result.ActionType = artifact.ActionType
	result.IntentHash = artifact.IntentHash

	// Stage 2: HASH — payload integrity
	if err := verifyPayloadHash(artifact); err != nil {
		result.Outcome = "REJECTED"
		result.Stage = "HASH"
		result.Error = err.Error()
		p.appendLog(*result)
		return result
	}

	// Stage 3: SIGNATURE — cryptographic authenticity
	if err := verifySignature(artifact); err != nil {
		result.Outcome = "REJECTED"
		result.Stage = "SIGNATURE"
		result.Error = err.Error()
		p.appendLog(*result)
		return result
	}

	// Stage 4: TRUST — signer is in the trusted set
	if err := p.verifyTrust(artifact); err != nil {
		result.Outcome = "REJECTED"
		result.Stage = "TRUST"
		result.Error = err.Error()
		p.appendLog(*result)
		return result
	}

	// Stage 5: EXPIRY — artifact age check
	if err := p.verifyExpiry(artifact); err != nil {
		result.Outcome = "REJECTED"
		result.Stage = "EXPIRY"
		result.Error = err.Error()
		p.appendLog(*result)
		return result
	}

	// Stage 6: STAGING — place into staging store
	if err := p.store.Stage(artifact); err != nil {
		result.Outcome = "REJECTED"
		result.Stage = "STAGING"
		result.Error = err.Error()
		p.appendLog(*result)
		return result
	}

	result.Outcome = "STAGED"
	result.Stage = "STAGING"
	p.appendLog(*result)
	return result
}

// IngestionLog returns a defensive copy of all ingestion results.
// Mutations to the returned slice do not affect internal state.
func (p *IngestionPipeline) IngestionLog() []IngestionResult {
	cp := make([]IngestionResult, len(p.log))
	copy(cp, p.log)
	return cp
}

// --- Verification stages (private) ---

// validActionTypes is the closed set of recognized action types.
var validActionTypes = map[string]bool{
	"CERT_ISSUANCE":   true,
	"CERT_REVOCATION": true,
	"PROFILE_SIGNING": true,
}

func (p *IngestionPipeline) verifyStructure(artifact *admin.SignedArtifact) error {
	if artifact == nil {
		return ErrNilArtifact
	}
	if len(artifact.Payload) == 0 {
		return ErrEmptyPayload
	}
	if artifact.IntentHash == "" {
		return ErrEmptyIntentHash
	}
	if artifact.Signature == "" {
		return ErrEmptySignature
	}
	if artifact.SignerPub == "" {
		return ErrEmptySignerPub
	}
	if artifact.ActionType == "" {
		return ErrEmptyActionType
	}
	if !validActionTypes[artifact.ActionType] {
		return fmt.Errorf("%w: got %q", ErrInvalidActionType, artifact.ActionType)
	}
	if !json.Valid(artifact.Payload) {
		return ErrUnparsablePayload
	}
	return nil
}

func verifyPayloadHash(artifact *admin.SignedArtifact) error {
	h := sha256.Sum256(artifact.Payload)
	computed := hex.EncodeToString(h[:])
	if computed != artifact.IntentHash {
		return ErrHashMismatch
	}
	return nil
}

func verifySignature(artifact *admin.SignedArtifact) error {
	// Delegate to Phase 9's VerifyArtifact with nil key (accepts any declared signer).
	// This validates: signature encoding, hash encoding, Ed25519 verify.
	return admin.VerifyArtifact(artifact, nil)
}

func (p *IngestionPipeline) verifyTrust(artifact *admin.SignedArtifact) error {
	if !p.trusted.Contains(artifact.SignerPub) {
		return ErrUntrustedSigner
	}
	return nil
}

func (p *IngestionPipeline) verifyExpiry(artifact *admin.SignedArtifact) error {
	now := time.Now()

	// Reject artifacts with CreatedAt far in the future (clock skew / tampering)
	if artifact.CreatedAt.After(now.Add(30 * time.Second)) {
		return ErrFutureArtifact
	}

	// If maxAge is set, reject artifacts older than maxAge
	if p.maxAge > 0 {
		if now.Sub(artifact.CreatedAt) > p.maxAge {
			return fmt.Errorf("%w: artifact is %s old (max %s)", ErrArtifactExpired,
				now.Sub(artifact.CreatedAt).Round(time.Second), p.maxAge)
		}
	}

	return nil
}

func (p *IngestionPipeline) appendLog(result IngestionResult) {
	p.log = append(p.log, result)
}

// --- helpers ---

func safeActionType(a *admin.SignedArtifact) string {
	if a == nil {
		return ""
	}
	return a.ActionType
}

func safeIntentHash(a *admin.SignedArtifact) string {
	if a == nil {
		return ""
	}
	return a.IntentHash
}
