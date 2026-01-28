package activation

import (
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/store"
)

// --- helpers ---

func newOrchestrator(t *testing.T) (*Orchestrator, *store.Registry, *audit.Logger) {
	t.Helper()
	tmpDir := t.TempDir()

	logger, err := audit.NewLogger(tmpDir)
	if err != nil {
		t.Fatalf("audit.NewLogger: %v", err)
	}

	registry, err := store.NewRegistry(tmpDir)
	if err != nil {
		t.Fatalf("store.NewRegistry: %v", err)
	}

	return NewOrchestrator(registry, logger), registry, logger
}

func addNode(t *testing.T, registry *store.Registry, name string, status store.EnrollmentStatus) {
	t.Helper()
	err := registry.AddNode(store.Node{
		Name:             name,
		Role:             store.RoleRelay,
		Platform:         "linux",
		EnrollmentStatus: status,
	})
	if err != nil {
		// If status isn't set, AddNode defaults to not_enrolled; update after.
		if status != store.StatusNotEnrolled && status != "" {
			err2 := registry.AddNode(store.Node{
				Name:     name,
				Role:     store.RoleRelay,
				Platform: "linux",
			})
			if err2 != nil {
				t.Fatalf("addNode %q: %v", name, err2)
			}
			registry.UpdateStatus(name, status)
			return
		}
		t.Fatalf("addNode %q: %v", name, err)
	}
}

// --- Preflight tests ---

// TestPreflight_NodeExists verifies checklist passes for valid artifact_created node.
func TestPreflight_NodeExists(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-01", store.StatusArtifactCreated)

	result, err := orch.PreflightCheck("relay-01")
	if err != nil {
		t.Fatalf("PreflightCheck: %v", err)
	}
	if !result.AllPassed {
		t.Errorf("expected all checks to pass, got items: %+v", result.Items)
	}
	if result.Status != store.StatusArtifactCreated {
		t.Errorf("status = %q, want %q", result.Status, store.StatusArtifactCreated)
	}
}

// TestPreflight_NodeMissing verifies checklist flags missing node.
func TestPreflight_NodeMissing(t *testing.T) {
	orch, _, _ := newOrchestrator(t)

	result, err := orch.PreflightCheck("nonexistent-node")
	if err != nil {
		t.Fatalf("PreflightCheck: %v", err)
	}
	if result.AllPassed {
		t.Error("expected AllPassed=false for missing node")
	}
	if len(result.Items) == 0 {
		t.Error("expected at least one checklist item")
	}
	if result.Items[0].Name != "node_exists" || result.Items[0].Passed {
		t.Errorf("expected node_exists=false, got: %+v", result.Items[0])
	}
}

// TestPreflight_WrongStatus verifies checklist flags non-artifact_created status.
func TestPreflight_WrongStatus(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-02", store.StatusNotEnrolled)

	result, err := orch.PreflightCheck("relay-02")
	if err != nil {
		t.Fatalf("PreflightCheck: %v", err)
	}
	if result.AllPassed {
		t.Error("expected AllPassed=false for not_enrolled node")
	}

	// Find the status_valid item.
	found := false
	for _, item := range result.Items {
		if item.Name == "status_valid" {
			found = true
			if item.Passed {
				t.Error("status_valid should be false for not_enrolled")
			}
		}
	}
	if !found {
		t.Error("expected status_valid checklist item")
	}
}

// TestPreflight_AlreadyActivated verifies checklist flags activated node.
func TestPreflight_AlreadyActivated(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-03", store.StatusActivated)

	result, err := orch.PreflightCheck("relay-03")
	if err != nil {
		t.Fatalf("PreflightCheck: %v", err)
	}
	if result.AllPassed {
		t.Error("expected AllPassed=false for already-activated node")
	}
}

// TestPreflight_Revoked verifies checklist flags revoked node.
func TestPreflight_Revoked(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "exit-01", store.StatusRevoked)

	result, err := orch.PreflightCheck("exit-01")
	if err != nil {
		t.Fatalf("PreflightCheck: %v", err)
	}
	if result.AllPassed {
		t.Error("expected AllPassed=false for revoked node")
	}
}

// --- Activation gate tests ---

// TestActivate_NodeNotFound verifies gate 1 rejects missing node.
func TestActivate_NodeNotFound(t *testing.T) {
	orch, _, _ := newOrchestrator(t)

	_, err := orch.Activate(ActivationRequest{
		NodeName:        "ghost-node",
		ArtifactSig:     []byte("sig"),
		Operator:        "operator-alice",
		Acknowledgement: "I acknowledge",
	})
	if err != ErrNodeNotFound {
		t.Errorf("expected ErrNodeNotFound, got: %v", err)
	}
}

// TestActivate_WrongStatus verifies gate 2 rejects non-artifact_created node.
func TestActivate_WrongStatus(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-01", store.StatusNotEnrolled)

	_, err := orch.Activate(ActivationRequest{
		NodeName:        "relay-01",
		ArtifactSig:     []byte("sig"),
		Operator:        "operator-alice",
		Acknowledgement: "I acknowledge",
	})
	if err != ErrInvalidStatus {
		t.Errorf("expected ErrInvalidStatus, got: %v", err)
	}
}

// TestActivate_AlreadyActivated verifies gate 2 rejects already-activated node.
func TestActivate_AlreadyActivated(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-02", store.StatusActivated)

	_, err := orch.Activate(ActivationRequest{
		NodeName:        "relay-02",
		ArtifactSig:     []byte("sig"),
		Operator:        "operator-alice",
		Acknowledgement: "I acknowledge",
	})
	if err != ErrAlreadyActivated {
		t.Errorf("expected ErrAlreadyActivated, got: %v", err)
	}
}

// TestActivate_Revoked verifies gate 2 rejects revoked node.
func TestActivate_Revoked(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "exit-01", store.StatusRevoked)

	_, err := orch.Activate(ActivationRequest{
		NodeName:        "exit-01",
		ArtifactSig:     []byte("sig"),
		Operator:        "operator-alice",
		Acknowledgement: "I acknowledge",
	})
	if err != ErrRevoked {
		t.Errorf("expected ErrRevoked, got: %v", err)
	}
}

// TestActivate_NoArtifact verifies gate 3 rejects empty signature.
func TestActivate_NoArtifact(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-03", store.StatusArtifactCreated)

	_, err := orch.Activate(ActivationRequest{
		NodeName:        "relay-03",
		ArtifactSig:     nil, // Empty.
		Operator:        "operator-alice",
		Acknowledgement: "I acknowledge",
	})
	if err != ErrNoArtifact {
		t.Errorf("expected ErrNoArtifact, got: %v", err)
	}
}

// TestActivate_MissingOperator verifies gate 4 rejects empty operator.
func TestActivate_MissingOperator(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-04", store.StatusArtifactCreated)

	_, err := orch.Activate(ActivationRequest{
		NodeName:        "relay-04",
		ArtifactSig:     []byte("sig"),
		Operator:        "", // Missing.
		Acknowledgement: "I acknowledge",
	})
	if err != ErrMissingOperator {
		t.Errorf("expected ErrMissingOperator, got: %v", err)
	}
}

// TestActivate_MissingAck verifies gate 5 rejects missing acknowledgement.
func TestActivate_MissingAck(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-05", store.StatusArtifactCreated)

	_, err := orch.Activate(ActivationRequest{
		NodeName:        "relay-05",
		ArtifactSig:     []byte("sig"),
		Operator:        "operator-bob",
		Acknowledgement: "", // Missing.
	})
	if err != ErrMissingAck {
		t.Errorf("expected ErrMissingAck, got: %v", err)
	}
}

// TestActivate_Success verifies full activation with all gates passed.
func TestActivate_Success(t *testing.T) {
	orch, reg, logger := newOrchestrator(t)
	addNode(t, reg, "relay-06", store.StatusArtifactCreated)

	result, err := orch.Activate(ActivationRequest{
		NodeName:        "relay-06",
		ArtifactSig:     []byte("valid-signature-bytes"),
		Operator:        "operator-charlie",
		Acknowledgement: "I acknowledge",
	})
	if err != nil {
		t.Fatalf("Activate: %v", err)
	}

	if result.NodeName != "relay-06" {
		t.Errorf("node = %q, want %q", result.NodeName, "relay-06")
	}
	if result.PreviousStatus != store.StatusArtifactCreated {
		t.Errorf("previous status = %q, want %q", result.PreviousStatus, store.StatusArtifactCreated)
	}
	if result.NewStatus != store.StatusActivated {
		t.Errorf("new status = %q, want %q", result.NewStatus, store.StatusActivated)
	}
	if result.Operator != "operator-charlie" {
		t.Errorf("operator = %q, want %q", result.Operator, "operator-charlie")
	}
	if result.CliInstruction == "" {
		t.Error("CLI instruction should be provided")
	}

	// Verify registry was updated.
	node, _ := reg.GetNode("relay-06")
	if node.EnrollmentStatus != store.StatusActivated {
		t.Errorf("registry status = %q, want %q", node.EnrollmentStatus, store.StatusActivated)
	}

	// Verify audit entry.
	entries := logger.ReadAll()
	lastEntry := entries[len(entries)-1]
	if lastEntry.Outcome != "success" {
		t.Errorf("expected success audit entry, got: %s", lastEntry.Outcome)
	}
	if lastEntry.Actor != "operator-charlie" {
		t.Errorf("expected actor=operator-charlie, got: %s", lastEntry.Actor)
	}
}

// TestActivate_AuditTrailOnDenial verifies denied activations produce audit entries.
func TestActivate_AuditTrailOnDenial(t *testing.T) {
	orch, _, logger := newOrchestrator(t)

	// Attempt activation for nonexistent node.
	orch.Activate(ActivationRequest{
		NodeName:        "ghost",
		ArtifactSig:     []byte("sig"),
		Operator:        "operator-dave",
		Acknowledgement: "I acknowledge",
	})

	entries := logger.ReadAll()
	if len(entries) == 0 {
		t.Fatal("expected audit entries for denied activation")
	}
	lastEntry := entries[len(entries)-1]
	if lastEntry.Outcome != "denied" {
		t.Errorf("expected denied audit entry for missing node, got: %s", lastEntry.Outcome)
	}
}

// TestActivate_GateOrder verifies gates are checked in the documented order.
func TestActivate_GateOrder(t *testing.T) {
	orch, reg, _ := newOrchestrator(t)
	addNode(t, reg, "relay-07", store.StatusArtifactCreated)

	// Missing artifact AND operator AND ack — artifact gate (3) fires after status (2)
	// but before operator (4).
	_, err := orch.Activate(ActivationRequest{
		NodeName:        "relay-07",
		ArtifactSig:     nil,    // Gate 3 fails.
		Operator:        "",     // Gate 4 would also fail.
		Acknowledgement: "",    // Gate 5 would also fail.
	})
	if err != ErrNoArtifact {
		t.Errorf("expected artifact gate to fire before operator/ack gates, got: %v", err)
	}
}
