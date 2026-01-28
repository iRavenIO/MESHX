// Package workflows provides confirmation-gated artifact issuance wrappers
// for the MESHX-Manager operator panel.
//
// Every authority-producing action (enroll, revoke, rotate) requires:
//  1. Operator identity — non-empty name identifying who performs the action.
//  2. Explicit acknowledgement — the literal string "I acknowledge" confirming
//     the operator understands the action is irreversible.
//  3. YubiKey touch — a fresh hardware signature over the artifact payload.
//
// Design notes:
//   - Tests / dry runs show preview + warnings but do NOT require operator name
//     or acknowledgement. They never touch YubiKey and never produce artifacts.
//   - Apply requires all three gates. Missing any gate returns a typed error
//     with exactly which gate failed.
//   - Each apply produces an audit entry (success or denied) via the audit logger.
//   - The signing key never leaves the YubiKey hardware.
package workflows

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/yubikey"
)

// Sentinel errors for gate failures.
var (
	ErrMissingOperator      = errors.New("operator identity required")
	ErrMissingAcknowledgement = errors.New("explicit acknowledgement required — must send \"I acknowledge\"")
	ErrArtifactTypeForbidden = errors.New("artifact type is not a recognised authority action")
)

// ArtifactType identifies the class of authority artifact being issued.
type ArtifactType string

const (
	// ArtifactEnroll issues an enrollment credential for a new node.
	ArtifactEnroll ArtifactType = "enrollment"
	// ArtifactRevoke revokes an existing node's authority.
	ArtifactRevoke ArtifactType = "revoke"
	// ArtifactRotate rotates the signing key for a node.
	ArtifactRotate ArtifactType = "rotate"
)

// validArtifactTypes is the exhaustive set of authority-producing actions.
var validArtifactTypes = map[ArtifactType]bool{
	ArtifactEnroll: true,
	ArtifactRevoke: true,
	ArtifactRotate: true,
}

// ApplyRequest carries everything needed to apply an authority action.
type ApplyRequest struct {
	ArtifactType  ArtifactType  // Type of artifact to issue.
	NodeName      string        // Target node from the registry.
	Payload       []byte        // Raw artifact payload to be signed.
	Operator      string        // Identity of the operator (required for apply).
	Acknowledgement string     // Must equal "I acknowledge" for apply.
}

// PreviewResult describes a dry-run outcome without touching YubiKey or producing artifacts.
type PreviewResult struct {
	ArtifactType ArtifactType
	NodeName     string
	PayloadSize  int
	Warnings     []string
	ReadyToApply bool // false in preview mode — informational only.
}

// ApplyResult describes the outcome of a successful apply.
type ApplyResult struct {
	ArtifactType ArtifactType
	NodeName     string
	Operator     string
	Signature    []byte
	SignedAt     time.Time
}

// Engine runs confirmation-gated artifact issuance workflows.
type Engine struct {
	yubikey *yubikey.Manager
	logger  *audit.Logger
}

// NewEngine creates a workflow engine backed by the given YubiKey manager and audit logger.
func NewEngine(yk *yubikey.Manager, logger *audit.Logger) *Engine {
	return &Engine{
		yubikey: yk,
		logger:  logger,
	}
}

// Preview performs a dry-run: validates artifact type and node, shows warnings.
// Does NOT require operator identity, acknowledgement, or YubiKey touch.
// Does NOT produce any artifact.
func (e *Engine) Preview(req ApplyRequest) (*PreviewResult, error) {
	if !validArtifactTypes[req.ArtifactType] {
		return nil, ErrArtifactTypeForbidden
	}

	result := &PreviewResult{
		ArtifactType: req.ArtifactType,
		NodeName:     req.NodeName,
		PayloadSize:  len(req.Payload),
		ReadyToApply: false, // Preview never marks ready — operator must explicitly apply.
	}

	// Accumulate warnings.
	if req.NodeName == "" {
		result.Warnings = append(result.Warnings, "no target node specified")
	}
	if len(req.Payload) == 0 {
		result.Warnings = append(result.Warnings, "payload is empty — artifact will contain no data")
	}

	switch req.ArtifactType {
	case ArtifactRevoke:
		result.Warnings = append(result.Warnings, "REVOKE is irreversible — this removes the node's authority permanently")
	case ArtifactRotate:
		result.Warnings = append(result.Warnings, "ROTATE replaces the signing key — old key will no longer be accepted")
	}

	e.logger.Write(audit.Entry{
		Actor:    "system",
		Action:   "workflow_preview",
		Detail:   fmt.Sprintf("preview %s for node %q (%d bytes)", req.ArtifactType, req.NodeName, len(req.Payload)),
		NodeName: req.NodeName,
		Outcome:  "success",
	})

	return result, nil
}

// Apply executes an authority-producing action with full gate enforcement.
//
// Gates checked in order:
//  1. ArtifactType must be a recognised authority action.
//  2. Operator must be non-empty.
//  3. Acknowledgement must equal "I acknowledge".
//  4. YubiKey must be present and sign the payload (fresh touch).
//
// Each failure produces an audit entry with outcome "denied".
// Success produces an audit entry with outcome "success".
func (e *Engine) Apply(ctx context.Context, req ApplyRequest) (*ApplyResult, error) {
	actor := req.Operator
	if actor == "" {
		actor = "anonymous"
	}

	// Gate 1: valid artifact type.
	if !validArtifactTypes[req.ArtifactType] {
		e.logger.WriteDenied(actor, "workflow_apply", fmt.Sprintf("invalid artifact type %q", req.ArtifactType))
		return nil, ErrArtifactTypeForbidden
	}

	// Gate 2: operator identity.
	if req.Operator == "" {
		e.logger.WriteDenied("anonymous", "workflow_apply", fmt.Sprintf("missing operator for %s on %q", req.ArtifactType, req.NodeName))
		return nil, ErrMissingOperator
	}

	// Gate 3: explicit acknowledgement.
	if req.Acknowledgement != "I acknowledge" {
		e.logger.WriteDenied(req.Operator, "workflow_apply", fmt.Sprintf("missing acknowledgement for %s on %q", req.ArtifactType, req.NodeName))
		return nil, ErrMissingAcknowledgement
	}

	// Gate 4: YubiKey touch — fresh signature over the payload.
	signResult, err := e.yubikey.Sign(ctx, yubikey.SignRequest{
		ArtifactType: string(req.ArtifactType),
		Payload:      req.Payload,
		Operator:     req.Operator,
	})
	if err != nil {
		e.logger.WriteError(req.Operator, "workflow_apply",
			fmt.Sprintf("yubikey sign failed for %s on %q", req.ArtifactType, req.NodeName), err)
		return nil, fmt.Errorf("yubikey sign: %w", err)
	}

	// All gates passed — record success.
	e.logger.Write(audit.Entry{
		Actor:    req.Operator,
		Action:   "workflow_apply",
		Detail:   fmt.Sprintf("signed %s artifact for node %q (%d bytes)", req.ArtifactType, req.NodeName, len(req.Payload)),
		NodeName: req.NodeName,
		Outcome:  "success",
	})

	return &ApplyResult{
		ArtifactType: req.ArtifactType,
		NodeName:     req.NodeName,
		Operator:     req.Operator,
		Signature:    signResult.Signature,
		SignedAt:     signResult.SignedAt,
	}, nil
}
