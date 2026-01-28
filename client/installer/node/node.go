// Package node implements the Node Installer for MESHX relay, exit, client,
// and observer nodes.
//
// The node installer prepares the filesystem for a node to later receive
// and process admin-signed artifacts. It does NOT configure the node's role —
// role is certificate-bound and enforced at activation time.
//
// Security invariants:
//   - Node starts in UNCONFIGURED state.
//   - No artifacts are created or activated by the installer.
//   - Role is declared for layout purposes only; actual enforcement is by certificate.
//   - Exit nodes get mandatory audit infrastructure wiring.
//   - Service registration is stub-only — no daemon is started.
package node

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/iRavenIO/MESHX/client/installer"
)

// NodeState represents the operational state of an installed node.
type NodeState string

const (
	// StateUnconfigured — node is installed but has no activated certificate.
	StateUnconfigured NodeState = "UNCONFIGURED"
	// StatePending — node has a staged (but not activated) certificate.
	StatePending NodeState = "PENDING"
	// StateReady — node has an activated certificate and can participate.
	StateReady NodeState = "READY"
	// StateFailed — node installation failed.
	StateFailed NodeState = "FAILED"
)

// NodeInstallConfig holds parameters for node installation.
type NodeInstallConfig struct {
	Role    installer.ClientRole // Declared role (for layout; enforcement is by cert).
	BaseDir string               // Installation base directory.
}

// NodeInstallResult captures the outcome of node installation.
type NodeInstallResult struct {
	Success         bool
	InstallerResult *installer.InstallResult
	NodeStatePath   string // Path to persisted node state file.
	CurrentState    NodeState
	Error           string
}

// NodeStateRecord is the on-disk representation of node operational state.
type NodeStateRecord struct {
	Version       int       `json:"version"`
	State         NodeState `json:"state"`
	DeclaredRole  string    `json:"declared_role"`
	InstalledAt   time.Time `json:"installed_at"`
	LastUpdatedAt time.Time `json:"last_updated_at"`
	Note          string    `json:"note,omitempty"`
}

const nodeStateVersion = 1
const nodeStateFilename = "node_state.json"

// InstallNode runs the node installation pipeline.
//
// Pipeline:
//
//	BASE_INSTALL → EXIT_AUDIT_WIRE → SERVICE_STUB → NODE_STATE
//
// The node enters UNCONFIGURED state. It cannot participate in the mesh
// until an admin-signed enrollment certificate is ingested and activated
// through the Phase 10 activation pipeline.
func InstallNode(cfg *NodeInstallConfig) *NodeInstallResult {
	result := &NodeInstallResult{CurrentState: StateFailed}

	// --- Stage 1: Base installer ---
	result.InstallerResult = installer.Install(&installer.InstallConfig{
		Role:    cfg.Role,
		BaseDir: cfg.BaseDir,
	})
	if !result.InstallerResult.Success {
		result.Error = fmt.Sprintf("base install failed: %v", result.InstallerResult.Errors)
		return result
	}

	layout := installer.LayoutForRole(cfg.BaseDir, cfg.Role)

	// --- Stage 2: Exit-specific audit wiring ---
	if cfg.Role == installer.RoleExit {
		if err := wireExitAudit(layout); err != nil {
			result.Error = fmt.Sprintf("exit audit wiring failed: %v", err)
			return result
		}
	}

	// --- Stage 3: Service registration stub ---
	serviceResult := RegisterServiceStub(cfg.Role, cfg.BaseDir)
	if !serviceResult.Success {
		result.Error = fmt.Sprintf("service registration failed: %s", serviceResult.Error)
		return result
	}

	// --- Stage 4: Node state — UNCONFIGURED ---
	state := &NodeStateRecord{
		Version:       nodeStateVersion,
		State:         StateUnconfigured,
		DeclaredRole:  string(cfg.Role),
		InstalledAt:   time.Now(),
		LastUpdatedAt: time.Now(),
		Note:          "Node installed but not configured. Activate an enrollment certificate to proceed.",
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		result.Error = fmt.Sprintf("cannot marshal node state: %v", err)
		return result
	}

	statePath := filepath.Join(layout.MetaDir, nodeStateFilename)
	if err := os.WriteFile(statePath, data, 0600); err != nil {
		result.Error = fmt.Sprintf("cannot write node state: %v", err)
		return result
	}

	result.NodeStatePath = statePath
	result.CurrentState = StateUnconfigured
	result.Success = true
	return result
}

// wireExitAudit creates the fail-closed audit configuration for exit nodes.
// This wires the audit subsystem so that egress STOPS if audit becomes unwritable.
func wireExitAudit(layout *installer.DirectoryLayout) error {
	if layout.AuditDir == "" {
		return fmt.Errorf("exit node layout missing audit directory — installation error")
	}

	// Create audit configuration file that enforces fail-closed behavior.
	auditConfig := map[string]interface{}{
		"version":        1,
		"mode":           "fail_closed",
		"fail_on_write":  true,
		"integrity_dir":  filepath.Join(layout.AuditDir, "integrity"),
		"note":           "Exit node audit is fail-closed. If audit_log.writable == false, ALL EGRESS STOPS.",
	}

	data, err := json.MarshalIndent(auditConfig, "", "  ")
	if err != nil {
		return fmt.Errorf("cannot marshal audit config: %w", err)
	}

	configPath := filepath.Join(layout.AuditDir, "audit_config.json")
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		return fmt.Errorf("cannot write audit config: %w", err)
	}

	return nil
}

// LoadNodeState reads the persisted node state.
func LoadNodeState(metaDir string) (*NodeStateRecord, error) {
	path := filepath.Join(metaDir, nodeStateFilename)

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read node state from %s: %w", path, err)
	}

	var state NodeStateRecord
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("cannot parse node state: %w", err)
	}

	if state.Version != nodeStateVersion {
		return nil, fmt.Errorf("node state version %d not supported (expected %d)", state.Version, nodeStateVersion)
	}

	return &state, nil
}
