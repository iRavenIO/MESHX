package workflows

import (
	"context"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/audit"
)

// --- helpers ---

func newEngine(t *testing.T) (*Engine, *audit.Logger) {
	t.Helper()
	tmpDir := t.TempDir()

	logger, err := audit.NewLogger(tmpDir)
	if err != nil {
		t.Fatalf("audit.NewLogger: %v", err)
	}

	engine := NewEngine(logger)
	return engine, logger
}

// --- Preview tests ---

// TestPreview_Enroll verifies enrollment preview shows no warnings for valid input.
func TestPreview_Enroll(t *testing.T) {
	engine, _ := newEngine(t)

	result, err := engine.Preview(ApplyRequest{
		ArtifactType: ArtifactEnroll,
		NodeName:     "relay-01",
		Payload:      []byte("enrollment data"),
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if result.ReadyToApply {
		t.Error("preview should never set ReadyToApply=true")
	}
	if len(result.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", result.Warnings)
	}
}

// TestPreview_Revoke_Warning verifies revoke preview includes irreversibility warning.
func TestPreview_Revoke_Warning(t *testing.T) {
	engine, _ := newEngine(t)

	result, err := engine.Preview(ApplyRequest{
		ArtifactType: ArtifactRevoke,
		NodeName:     "relay-02",
		Payload:      []byte("revocation data"),
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}

	hasRevWarning := false
	for _, w := range result.Warnings {
		if w == "REVOKE is irreversible — this removes the node's authority permanently" {
			hasRevWarning = true
		}
	}
	if !hasRevWarning {
		t.Errorf("expected revoke irreversibility warning, got: %v", result.Warnings)
	}
}

// TestPreview_Rotate_Warning verifies rotate preview includes key replacement warning.
func TestPreview_Rotate_Warning(t *testing.T) {
	engine, _ := newEngine(t)

	result, err := engine.Preview(ApplyRequest{
		ArtifactType: ArtifactRotate,
		NodeName:     "exit-01",
		Payload:      []byte("rotation data"),
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}

	hasRotWarning := false
	for _, w := range result.Warnings {
		if w == "ROTATE replaces the signing key — old key will no longer be accepted" {
			hasRotWarning = true
		}
	}
	if !hasRotWarning {
		t.Errorf("expected rotate key-replacement warning, got: %v", result.Warnings)
	}
}

// TestPreview_EmptyPayload_Warning verifies empty payload triggers warning.
func TestPreview_EmptyPayload_Warning(t *testing.T) {
	engine, _ := newEngine(t)

	result, err := engine.Preview(ApplyRequest{
		ArtifactType: ArtifactEnroll,
		NodeName:     "node-01",
		Payload:      nil,
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}

	hasPayloadWarning := false
	for _, w := range result.Warnings {
		if w == "payload is empty — artifact will contain no data" {
			hasPayloadWarning = true
		}
	}
	if !hasPayloadWarning {
		t.Errorf("expected empty payload warning, got: %v", result.Warnings)
	}
}

// TestPreview_NoNode_Warning verifies missing node name triggers warning.
func TestPreview_NoNode_Warning(t *testing.T) {
	engine, _ := newEngine(t)

	result, err := engine.Preview(ApplyRequest{
		ArtifactType: ArtifactEnroll,
		NodeName:     "",
		Payload:      []byte("data"),
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}

	hasNodeWarning := false
	for _, w := range result.Warnings {
		if w == "no target node specified" {
			hasNodeWarning = true
		}
	}
	if !hasNodeWarning {
		t.Errorf("expected missing node warning, got: %v", result.Warnings)
	}
}

// TestPreview_InvalidType rejects unknown artifact types.
func TestPreview_InvalidType(t *testing.T) {
	engine, _ := newEngine(t)

	_, err := engine.Preview(ApplyRequest{
		ArtifactType: "bogus",
		NodeName:     "node-01",
		Payload:      []byte("data"),
	})
	if err != ErrArtifactTypeForbidden {
		t.Errorf("expected ErrArtifactTypeForbidden, got: %v", err)
	}
}

// TestPreview_DoesNotRequireOperator verifies preview works without operator identity.
func TestPreview_DoesNotRequireOperator(t *testing.T) {
	engine, _ := newEngine(t)

	_, err := engine.Preview(ApplyRequest{
		ArtifactType: ArtifactEnroll,
		NodeName:     "node-01",
		Payload:      []byte("data"),
		Operator:     "", // Deliberately empty.
	})
	if err != nil {
		t.Fatalf("preview should succeed without operator, got: %v", err)
	}
}

// --- Apply gate tests ---

// TestApply_MissingOperator verifies Gate 2 rejects empty operator.
func TestApply_MissingOperator(t *testing.T) {
	engine, logger := newEngine(t)

	_, err := engine.Apply(context.Background(), ApplyRequest{
		ArtifactType: ArtifactEnroll,
		NodeName:     "relay-01",
		Payload:      []byte("data"),
		Operator:     "",
	})
	if err != ErrMissingOperator {
		t.Errorf("expected ErrMissingOperator, got: %v", err)
	}

	// Verify denied audit entry.
	entries := logger.ReadAll()
	lastEntry := entries[len(entries)-1]
	if lastEntry.Outcome != "denied" {
		t.Errorf("expected denied audit entry, got outcome: %s", lastEntry.Outcome)
	}
}

// TestApply_InvalidType verifies Gate 1 rejects unknown artifact type.
func TestApply_InvalidType(t *testing.T) {
	engine, _ := newEngine(t)

	_, err := engine.Apply(context.Background(), ApplyRequest{
		ArtifactType: "unknown_type",
		NodeName:     "relay-01",
		Payload:      []byte("data"),
		Operator:     "operator-bob",
	})
	if err != ErrArtifactTypeForbidden {
		t.Errorf("expected ErrArtifactTypeForbidden, got: %v", err)
	}
}

// --- Apply success tests ---

// TestApply_Enroll_Success verifies full enrollment apply with all gates passed.
func TestApply_Enroll_Success(t *testing.T) {
	engine, logger := newEngine(t)

	result, err := engine.Apply(context.Background(), ApplyRequest{
		ArtifactType: ArtifactEnroll,
		NodeName:     "relay-01",
		Payload:      []byte("enrollment artifact data"),
		Operator:     "operator-alice",
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result.ArtifactType != ArtifactEnroll {
		t.Errorf("artifact type = %q, want %q", result.ArtifactType, ArtifactEnroll)
	}
	if result.Operator != "operator-alice" {
		t.Errorf("operator = %q, want %q", result.Operator, "operator-alice")
	}
	if len(result.Signature) == 0 {
		t.Error("signature should not be empty")
	}
	if result.SignedAt.IsZero() {
		t.Error("SignedAt should be set")
	}

	// Verify success audit entry.
	entries := logger.ReadAll()
	lastEntry := entries[len(entries)-1]
	if lastEntry.Outcome != "success" {
		t.Errorf("expected success audit entry, got outcome: %s", lastEntry.Outcome)
	}
	if lastEntry.Actor != "operator-alice" {
		t.Errorf("expected actor=operator-alice, got: %s", lastEntry.Actor)
	}
}

// TestApply_Revoke_Success verifies revocation apply.
func TestApply_Revoke_Success(t *testing.T) {
	engine, _ := newEngine(t)

	result, err := engine.Apply(context.Background(), ApplyRequest{
		ArtifactType: ArtifactRevoke,
		NodeName:     "exit-01",
		Payload:      []byte("revocation payload"),
		Operator:     "operator-bob",
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result.ArtifactType != ArtifactRevoke {
		t.Errorf("artifact type = %q, want %q", result.ArtifactType, ArtifactRevoke)
	}
	if len(result.Signature) == 0 {
		t.Error("revoke signature should not be empty")
	}
}

// TestApply_Rotate_Success verifies key rotation apply.
func TestApply_Rotate_Success(t *testing.T) {
	engine, _ := newEngine(t)

	result, err := engine.Apply(context.Background(), ApplyRequest{
		ArtifactType: ArtifactRotate,
		NodeName:     "relay-02",
		Payload:      []byte("rotation payload"),
		Operator:     "operator-charlie",
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result.ArtifactType != ArtifactRotate {
		t.Errorf("artifact type = %q, want %q", result.ArtifactType, ArtifactRotate)
	}
}

// --- Gate ordering ---

// TestApply_GateOrder_TypeBeforeOperator verifies type check runs before operator check.
func TestApply_GateOrder_TypeBeforeOperator(t *testing.T) {
	engine, _ := newEngine(t)

	// Both type AND operator are invalid — type gate should fire first.
	_, err := engine.Apply(context.Background(), ApplyRequest{
		ArtifactType: "invalid",
		NodeName:     "relay-01",
		Payload:      []byte("data"),
		Operator:     "", // Also invalid.
	})
	if err != ErrArtifactTypeForbidden {
		t.Errorf("expected type gate to fire before operator gate, got: %v", err)
	}
}
