package admin

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"sync"
	"time"
)

// ActionPipeline orchestrates the full admin action lifecycle:
//
//	intent → validate → confirm → sign → artifact → audit
//
// This is the SOLE execution path for admin actions.
// No shortcuts, no bypasses, no implicit execution.
//
// Every stage is mandatory and sequential:
//
//	Stage 1: Intent validation (all fields, value ranges)
//	Stage 2: Intent hash computation (deterministic, tamper-evident)
//	Stage 3: Physical confirmation (operator must touch hardware key)
//	Stage 4: Signing (hardware-backed in production)
//	Stage 5: Artifact construction
//	Stage 6: Audit logging (append-only, immutable)
type ActionPipeline struct {
	mu     sync.RWMutex
	gate   ConfirmationGate
	signer ActionSigner
	audit  []ActionAuditEntry
}

// ActionAuditEntry records every admin action attempt — successful or failed.
// Audit entries are NEVER deleted or modified.
type ActionAuditEntry struct {
	Timestamp  time.Time `json:"timestamp"`
	ActionType string    `json:"action_type"`
	OperatorID string    `json:"operator"`
	Summary    string    `json:"summary"`
	Outcome    string    `json:"outcome"` // SUCCESS | VALIDATION_FAILED | CONFIRMATION_DENIED | SIGNING_FAILED
	Error      string    `json:"error,omitempty"`
	IntentHash string    `json:"intent_hash"`
	SignatureID string   `json:"signature_id,omitempty"` // First 16 chars of signature hex
}

// SignedArtifact is the immutable output of a successful action pipeline execution.
// This is the ONLY thing exported from the admin panel — a self-contained,
// cryptographically signed artifact that can be verified independently.
type SignedArtifact struct {
	Version    int             `json:"version"`
	ActionType string          `json:"action_type"`
	CreatedAt  time.Time       `json:"created_at"`
	Operator   string          `json:"operator"`
	Payload    json.RawMessage `json:"payload"`
	IntentHash string          `json:"intent_hash"`  // SHA-256 of payload (hex)
	Signature  string          `json:"signature"`    // Ed25519 signature over intent hash (hex)
	SignerPub  string          `json:"signer_public_key"` // Signer's Ed25519 public key (hex)
}

// NewActionPipeline creates a pipeline with the given confirmation gate and signer.
func NewActionPipeline(gate ConfirmationGate, signer ActionSigner) *ActionPipeline {
	return &ActionPipeline{
		gate:   gate,
		signer: signer,
		audit:  make([]ActionAuditEntry, 0),
	}
}

// Execute runs an intent through the full 6-stage pipeline.
// Returns a SignedArtifact on success, or an error documenting which stage failed.
//
// CRITICAL: All 6 stages are mandatory. No stage can be skipped.
func (p *ActionPipeline) Execute(ctx context.Context, intent ActionIntent) (*SignedArtifact, error) {
	entry := ActionAuditEntry{
		Timestamp:  time.Now(),
		ActionType: intent.ActionType(),
		Summary:    intent.Summary(),
		OperatorID: intent.Operator(),
	}

	// Stage 1: Validate intent
	if err := intent.Validate(); err != nil {
		entry.Outcome = "VALIDATION_FAILED"
		entry.Error = err.Error()
		p.appendAudit(entry)
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	// Stage 2: Compute intent hash (deterministic)
	intentJSON, err := json.Marshal(intent)
	if err != nil {
		entry.Outcome = "VALIDATION_FAILED"
		entry.Error = "intent serialization failed"
		p.appendAudit(entry)
		return nil, fmt.Errorf("intent serialization failed: %w", err)
	}
	intentHash := sha256.Sum256(intentJSON)
	entry.IntentHash = hex.EncodeToString(intentHash[:])

	// Stage 3: Physical confirmation (MANDATORY — blocks until operator confirms)
	if err := p.gate.RequestConfirmation(ctx, intent.ActionType(), intent.Summary()); err != nil {
		entry.Outcome = "CONFIRMATION_DENIED"
		entry.Error = err.Error()
		p.appendAudit(entry)
		return nil, fmt.Errorf("confirmation required: %w", err)
	}

	// Stage 4: Sign the intent hash
	signature, err := p.signer.Sign(intentHash[:])
	if err != nil {
		entry.Outcome = "SIGNING_FAILED"
		entry.Error = err.Error()
		p.appendAudit(entry)
		return nil, fmt.Errorf("signing failed: %w", err)
	}

	// Compute signature ID for audit (first 16 hex chars)
	sigHex := hex.EncodeToString(signature)
	entry.SignatureID = truncateHex(sigHex, 16)
	entry.Outcome = "SUCCESS"
	p.appendAudit(entry)

	// Stage 5: Construct artifact
	artifact := &SignedArtifact{
		Version:    1,
		ActionType: intent.ActionType(),
		CreatedAt:  time.Now(),
		Operator:   intent.Operator(),
		Payload:    json.RawMessage(intentJSON),
		IntentHash: entry.IntentHash,
		Signature:  sigHex,
		SignerPub:  hex.EncodeToString(p.signer.PublicKey()),
	}

	// Stage 6: Audit logged above (entry.Outcome = "SUCCESS")
	return artifact, nil
}

// AuditLog returns an immutable copy of all audit entries.
// Returned slice is a copy — mutations do not affect internal state.
func (p *ActionPipeline) AuditLog() []ActionAuditEntry {
	p.mu.RLock()
	defer p.mu.RUnlock()

	entries := make([]ActionAuditEntry, len(p.audit))
	copy(entries, p.audit)
	return entries
}

// VerifyArtifact verifies a signed artifact's integrity and signature.
// Returns nil if:
//  1. Payload matches intent hash (tamper detection)
//  2. Signature is valid for the declared signer public key
//
// Supports both Ed25519 (32-byte key) and ECDSA-P256 (65-byte uncompressed key) signatures.
// If verifierPubKey is provided (non-nil), it must match the artifact's declared key.
// This can be run independently — no network or runtime access needed.
func VerifyArtifact(artifact *SignedArtifact, verifierPubKey []byte) error {
	if artifact == nil {
		return fmt.Errorf("artifact is nil")
	}

	// Decode declared signer public key from artifact
	declaredPub, err := hex.DecodeString(artifact.SignerPub)
	if err != nil {
		return fmt.Errorf("invalid signer public key in artifact: %w", err)
	}

	// If verifierPubKey provided, it must match the declared key
	if len(verifierPubKey) > 0 {
		declaredHex := hex.EncodeToString(declaredPub)
		verifierHex := hex.EncodeToString(verifierPubKey)
		if declaredHex != verifierHex {
			return fmt.Errorf("signer public key mismatch: artifact declares %s, verifier expects %s",
				truncateHex(declaredHex, 16), truncateHex(verifierHex, 16))
		}
	}

	// Recompute intent hash from payload (tamper check)
	recomputedHash := sha256.Sum256(artifact.Payload)
	recomputedHashHex := hex.EncodeToString(recomputedHash[:])

	if recomputedHashHex != artifact.IntentHash {
		return fmt.Errorf("intent hash mismatch: payload was tampered")
	}

	// Decode signature
	sig, err := hex.DecodeString(artifact.Signature)
	if err != nil {
		return fmt.Errorf("invalid signature encoding: %w", err)
	}

	// Get the data that was signed (intent hash bytes)
	hashBytes, err := hex.DecodeString(artifact.IntentHash)
	if err != nil {
		return fmt.Errorf("invalid intent hash encoding: %w", err)
	}

	// Detect algorithm by key size and verify
	switch len(declaredPub) {
	case 32: // Ed25519
		if !ed25519.Verify(declaredPub, hashBytes, sig) {
			return fmt.Errorf("Ed25519 signature verification failed")
		}
	case 65: // ECDSA-P256 (uncompressed with 0x04 prefix)
		if declaredPub[0] != 0x04 {
			return fmt.Errorf("invalid ECDSA-P256 key format: expected 0x04 prefix")
		}
		x := new(big.Int).SetBytes(declaredPub[1:33])
		y := new(big.Int).SetBytes(declaredPub[33:65])
		pubKey := &ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     x,
			Y:     y,
		}

		// Parse ASN.1 DER signature
		var ecdsaSig struct {
			R, S *big.Int
		}
		if _, err := asn1.Unmarshal(sig, &ecdsaSig); err != nil {
			return fmt.Errorf("invalid ECDSA signature format: %w", err)
		}

		// ECDSA signs the hash of the data
		digest := sha256.Sum256(hashBytes)
		if !ecdsa.Verify(pubKey, digest[:], ecdsaSig.R, ecdsaSig.S) {
			return fmt.Errorf("ECDSA-P256 signature verification failed")
		}
	default:
		return fmt.Errorf("unsupported public key size: %d bytes (expected 32 for Ed25519 or 65 for ECDSA-P256)", len(declaredPub))
	}

	return nil
}

// --- Internal helpers ---

func (p *ActionPipeline) appendAudit(entry ActionAuditEntry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.audit = append(p.audit, entry)
}

func truncateHex(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
