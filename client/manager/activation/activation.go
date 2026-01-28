// Package activation provides per-node activation orchestration for the
// MESHX-Manager operator panel.
//
// Design principles:
//   - Activation is ALWAYS an explicit operator command. No auto-activation.
//   - Every activation attempt goes through a pre-flight checklist:
//     1. Node must exist in the registry.
//     2. Node must have enrollment_status == "artifact_created".
//     3. Signed artifact must be present (non-empty signature).
//     4. Operator identity + acknowledgement required.
//   - Activation produces an audit entry regardless of outcome.
//   - The Orchestrator never contacts remote nodes or triggers propagation.
//     It only marks local registry state and records the audit trail.
//
// Phase boundary: Orchestrator delegates actual node activation to external
// tools (meshx-activate binary). It does not invoke those tools itself —
// it produces a "ready to activate" checklist that the operator executes
// manually via the CLI.
package activation

import (
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/store"
)

// Sentinel errors for activation failures.
var (
	ErrNodeNotFound       = errors.New("node not found in registry")
	ErrInvalidStatus      = errors.New("node is not in artifact_created status — cannot activate")
	ErrNoArtifact         = errors.New("no signed artifact available for this node")
	ErrMissingOperator    = errors.New("operator identity required for activation")
	ErrMissingAck         = errors.New("explicit acknowledgement required — must send \"I acknowledge\"")
	ErrAlreadyActivated   = errors.New("node is already activated")
	ErrRevoked            = errors.New("node has been revoked — activation blocked")
)

// ChecklistItem represents one pre-flight check result.
type ChecklistItem struct {
	Name   string // e.g. "node_exists", "status_valid", "artifact_present"
	Passed bool
	Detail string // Explanation if failed.
}

// ChecklistResult holds the full pre-flight checklist for a node.
type ChecklistResult struct {
	NodeName  string
	Status    store.EnrollmentStatus
	Items     []ChecklistItem
	AllPassed bool
}

// ActivationRequest carries everything needed for an activation command.
type ActivationRequest struct {
	NodeName        string // Target node in the registry.
	ArtifactSig     []byte // Signed artifact (from workflow apply).
	Operator        string // Identity of the operator.
	Acknowledgement string // Must equal "I acknowledge".
}

// ActivationResult describes the outcome of an activation command.
type ActivationResult struct {
	NodeName        string
	PreviousStatus  store.EnrollmentStatus
	NewStatus       store.EnrollmentStatus
	Operator        string
	ActivatedAt     time.Time
	CliInstruction  string // Command the operator should run to complete activation.
}

// Orchestrator manages per-node activation workflows.
type Orchestrator struct {
	registry *store.Registry
	logger   *audit.Logger
}

// NewOrchestrator creates an activation orchestrator.
func NewOrchestrator(registry *store.Registry, logger *audit.Logger) *Orchestrator {
	return &Orchestrator{
		registry: registry,
		logger:   logger,
	}
}

// PreflightCheck runs the activation checklist for a node.
// Does NOT require operator identity — this is an informational query.
func (o *Orchestrator) PreflightCheck(nodeName string) (*ChecklistResult, error) {
	result := &ChecklistResult{
		NodeName:  nodeName,
		AllPassed: true,
	}

	// Check 1: Node exists.
	node, err := o.registry.GetNode(nodeName)
	if err != nil {
		result.Items = append(result.Items, ChecklistItem{
			Name:   "node_exists",
			Passed: false,
			Detail: fmt.Sprintf("node %q not found in registry", nodeName),
		})
		result.AllPassed = false
		result.Status = ""
		return result, nil
	}

	result.Status = node.EnrollmentStatus
	result.Items = append(result.Items, ChecklistItem{
		Name:   "node_exists",
		Passed: true,
		Detail: fmt.Sprintf("node %q found (role: %s, platform: %s)", nodeName, node.Role, node.Platform),
	})

	// Check 2: Status is artifact_created.
	switch node.EnrollmentStatus {
	case store.StatusArtifactCreated:
		result.Items = append(result.Items, ChecklistItem{
			Name:   "status_valid",
			Passed: true,
			Detail: "status is artifact_created — ready for activation",
		})
	case store.StatusActivated:
		result.Items = append(result.Items, ChecklistItem{
			Name:   "status_valid",
			Passed: false,
			Detail: "node is already activated",
		})
		result.AllPassed = false
	case store.StatusRevoked:
		result.Items = append(result.Items, ChecklistItem{
			Name:   "status_valid",
			Passed: false,
			Detail: "node has been revoked — activation blocked",
		})
		result.AllPassed = false
	default:
		result.Items = append(result.Items, ChecklistItem{
			Name:   "status_valid",
			Passed: false,
			Detail: fmt.Sprintf("status is %q — must be artifact_created before activation", node.EnrollmentStatus),
		})
		result.AllPassed = false
	}

	// Check 3: Artifact signature present (informational — checked again at apply).
	// This check is advisory since the artifact is passed at apply time, not stored in registry.
	result.Items = append(result.Items, ChecklistItem{
		Name:   "artifact_present",
		Passed: true, // Advisory — signature provided at activation time.
		Detail: "artifact signature will be provided at activation time",
	})

	o.logger.Write(audit.Entry{
		Actor:    "system",
		Action:   "activation_preflight",
		Detail:   fmt.Sprintf("preflight check for node %q: %d items, all_passed=%v", nodeName, len(result.Items), result.AllPassed),
		NodeName: nodeName,
		Outcome:  "success",
	})

	return result, nil
}

// Activate performs an explicit activation command for a node.
//
// Gates:
//  1. Node must exist in registry.
//  2. Node must be in artifact_created status.
//  3. ArtifactSig must be non-empty.
//  4. Operator must be non-empty.
//  5. Acknowledgement must equal "I acknowledge".
//
// On success, updates registry status to "activated" and returns
// a CLI instruction for the operator to complete the activation externally.
func (o *Orchestrator) Activate(req ActivationRequest) (*ActivationResult, error) {
	actor := req.Operator
	if actor == "" {
		actor = "anonymous"
	}

	// Gate 1: Node exists.
	node, err := o.registry.GetNode(req.NodeName)
	if err != nil {
		o.logger.WriteDenied(actor, "activation", fmt.Sprintf("node %q not found", req.NodeName))
		return nil, ErrNodeNotFound
	}

	// Gate 2: Status check.
	switch node.EnrollmentStatus {
	case store.StatusArtifactCreated:
		// OK — proceed.
	case store.StatusActivated:
		o.logger.WriteDenied(actor, "activation", fmt.Sprintf("node %q already activated", req.NodeName))
		return nil, ErrAlreadyActivated
	case store.StatusRevoked:
		o.logger.WriteDenied(actor, "activation", fmt.Sprintf("node %q is revoked", req.NodeName))
		return nil, ErrRevoked
	default:
		o.logger.WriteDenied(actor, "activation", fmt.Sprintf("node %q status=%q, need artifact_created", req.NodeName, node.EnrollmentStatus))
		return nil, ErrInvalidStatus
	}

	// Gate 3: Artifact signature.
	if len(req.ArtifactSig) == 0 {
		o.logger.WriteDenied(actor, "activation", fmt.Sprintf("no artifact signature for node %q", req.NodeName))
		return nil, ErrNoArtifact
	}

	// Gate 4: Operator identity.
	if req.Operator == "" {
		o.logger.WriteDenied("anonymous", "activation", fmt.Sprintf("missing operator for node %q", req.NodeName))
		return nil, ErrMissingOperator
	}

	// Gate 5: Acknowledgement.
	if req.Acknowledgement != "I acknowledge" {
		o.logger.WriteDenied(req.Operator, "activation", fmt.Sprintf("missing acknowledgement for node %q", req.NodeName))
		return nil, ErrMissingAck
	}

	// All gates passed — update registry.
	previousStatus := node.EnrollmentStatus
	if err := o.registry.UpdateStatus(req.NodeName, store.StatusActivated); err != nil {
		o.logger.WriteError(req.Operator, "activation",
			fmt.Sprintf("failed to update status for node %q", req.NodeName), err)
		return nil, fmt.Errorf("update registry: %w", err)
	}

	now := time.Now().UTC()

	o.logger.Write(audit.Entry{
		Actor:    req.Operator,
		Action:   "activation",
		Detail:   fmt.Sprintf("activated node %q (was %s, now %s) — operator must run meshx-activate manually", req.NodeName, previousStatus, store.StatusActivated),
		NodeName: req.NodeName,
		Outcome:  "success",
	})

	return &ActivationResult{
		NodeName:       req.NodeName,
		PreviousStatus: previousStatus,
		NewStatus:      store.StatusActivated,
		Operator:       req.Operator,
		ActivatedAt:    now,
		CliInstruction: fmt.Sprintf("meshx-activate --node %s --data-dir <data-dir>", req.NodeName),
	}, nil
}
