package controlplane

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// AppliedConfigVersion is the current version of the AppliedConfig format
const AppliedConfigVersion = 1

// AppliedConfig represents an explicit operator decision derived from test results
// This is the FINAL step in the crisis decision loop:
//   TestPlan → Results → Human Decision → AppliedConfig
//
// Philosophy:
// - Humans decide, machines execute
// - Every decision is signed, time-bounded, and auditable
// - Nodes can explain "why" for any behavior
type AppliedConfig struct {
	// Versioning and identity
	Version          int    `json:"version"`
	AppliedConfigID  string `json:"applied_config_id"` // UUID
	IssuedAt         time.Time `json:"issued_at"`
	ExpiresAt        time.Time `json:"expires_at"`

	// Provenance (what evidence led to this decision)
	DerivedFrom DerivedFrom `json:"derived_from"`

	// Targeting (which nodes should apply this config)
	TargetSelector TargetSelector `json:"target_selector"`

	// Actions (allowlist only)
	ConfigActions []ConfigAction `json:"config_actions"`

	// Safety caps (mandatory, cannot exceed platform limits)
	SafetyCaps SafetyCaps `json:"safety_caps"`

	// Operator metadata (decision transparency)
	OperatorMeta OperatorMeta `json:"operator_meta"`

	// Signature (Ed25519)
	Signature []byte `json:"signature"`
}

// DerivedFrom links this config to the test evidence that motivated it
type DerivedFrom struct {
	TestPlanID        string   `json:"test_plan_id"`
	TestResultHashes  []string `json:"test_result_hashes"` // SHA256 hashes of reports
}

// TargetSelector defines which nodes should apply this config
type TargetSelector struct {
	NodeIDs []string `json:"node_ids,omitempty"` // Primary targeting
	Roles   []string `json:"roles,omitempty"`    // Optional role filter
	Regions []string `json:"regions,omitempty"`  // Optional region filter
}

// ConfigAction represents a single configuration change
// Only allowlisted actions are valid
type ConfigAction struct {
	Action     string                 `json:"action"`     // Action name from allowlist
	Parameters map[string]interface{} `json:"parameters"` // Action parameters
}

// Allowlisted action names
const (
	ActionSetBehaviorProfile       = "set_behavior_profile"
	ActionAdjustChunkSize          = "adjust_chunk_size"
	ActionAdjustBackoffProfile     = "adjust_backoff_profile"
	ActionEnableDTN                = "enable_dtn"
	ActionDisableDTN               = "disable_dtn"
	ActionAdjustExitPrefWeights    = "adjust_exit_preference_weights"
	ActionAdjustProbeBudget        = "adjust_probe_budget"
	ActionAdjustBandwidthCap       = "adjust_bandwidth_cap"
)

// SafetyCaps defines resource limits that cannot be exceeded
type SafetyCaps struct {
	MaxBandwidthMbps     int `json:"max_bandwidth_mbps"`
	MaxConcurrentFlows   int `json:"max_concurrent_flows"`
	MaxTestActivityRate  int `json:"max_test_activity_rate"` // Tests per hour
}

// OperatorMeta provides transparency and audit trail
type OperatorMeta struct {
	OperatorID         string `json:"operator_id"`
	DecisionRationale  string `json:"decision_rationale"` // Required: Why this decision?
	LegalReference     string `json:"legal_reference,omitempty"` // Optional but recommended
	IncidentReference  string `json:"incident_reference,omitempty"` // Optional incident ID
}

// NewAppliedConfig creates a new AppliedConfig with defaults
func NewAppliedConfig(configID string, issuedAt, expiresAt time.Time) *AppliedConfig {
	return &AppliedConfig{
		Version:         AppliedConfigVersion,
		AppliedConfigID: configID,
		IssuedAt:        issuedAt,
		ExpiresAt:       expiresAt,
		ConfigActions:   make([]ConfigAction, 0),
		SafetyCaps: SafetyCaps{
			MaxBandwidthMbps:    100, // Conservative default
			MaxConcurrentFlows:  50,
			MaxTestActivityRate: 10,
		},
	}
}

// SignAppliedConfig signs an applied config with the operator's private key
func SignAppliedConfig(config *AppliedConfig, operatorPrivKey ed25519.PrivateKey) error {
	// Clear signature field before signing
	config.Signature = nil

	// Canonical encoding
	canonical, err := canonicalEncodeAppliedConfig(config)
	if err != nil {
		return fmt.Errorf("canonical encoding failed: %w", err)
	}

	// Sign
	sig := ed25519.Sign(operatorPrivKey, canonical)
	config.Signature = sig

	return nil
}

// VerifyAppliedConfig verifies an applied config's signature.
// Supports both Ed25519 and ECDSA-P256 signatures via algorithm-aware AdminPublicKey.
func VerifyAppliedConfig(config *AppliedConfig, operatorPubKey *adminkey.AdminPublicKey) error {
	if operatorPubKey == nil {
		return fmt.Errorf("operator public key is nil")
	}

	// ECDSA signatures are variable length, so only check for presence
	if config.Signature == nil || len(config.Signature) == 0 {
		return fmt.Errorf("missing signature")
	}

	// Store signature
	sig := config.Signature

	// Clear signature for verification
	config.Signature = nil

	// Canonical encoding
	canonical, err := canonicalEncodeAppliedConfig(config)
	if err != nil {
		return fmt.Errorf("canonical encoding failed: %w", err)
	}

	// Restore signature
	config.Signature = sig

	// Verify using algorithm-aware method
	if !operatorPubKey.Verify(canonical, sig) {
		return fmt.Errorf("signature verification failed (algorithm: %s)", operatorPubKey.Algorithm())
	}

	return nil
}

// IsActive checks if the applied config is currently active (not expired)
func (ac *AppliedConfig) IsActive() bool {
	now := time.Now()
	return now.After(ac.IssuedAt) && now.Before(ac.ExpiresAt)
}

// IsTargeted checks if a specific node should apply this config
func (ac *AppliedConfig) IsTargeted(nodeID string, role string, region string) bool {
	// Primary: NodeIDs (if specified, must match)
	if len(ac.TargetSelector.NodeIDs) > 0 {
		for _, targetID := range ac.TargetSelector.NodeIDs {
			if targetID == nodeID {
				return true
			}
		}
		return false // Not in explicit list
	}

	// Secondary: Role filter (if specified, must match)
	if len(ac.TargetSelector.Roles) > 0 {
		roleMatches := false
		for _, targetRole := range ac.TargetSelector.Roles {
			if targetRole == role {
				roleMatches = true
				break
			}
		}
		if !roleMatches {
			return false
		}
	}

	// Tertiary: Region filter (if specified, must match)
	if len(ac.TargetSelector.Regions) > 0 {
		regionMatches := false
		for _, targetRegion := range ac.TargetSelector.Regions {
			if targetRegion == region {
				regionMatches = true
				break
			}
		}
		if !regionMatches {
			return false
		}
	}

	// If no targeting specified, or all filters passed, this node is targeted
	return true
}

// ValidateAppliedConfig performs structural validation
func ValidateAppliedConfig(config *AppliedConfig) error {
	// Version check
	if config.Version != AppliedConfigVersion {
		return fmt.Errorf("unsupported version: %d", config.Version)
	}

	// ID must be present
	if config.AppliedConfigID == "" {
		return fmt.Errorf("applied_config_id is required")
	}

	// Time bounds
	if config.IssuedAt.IsZero() {
		return fmt.Errorf("issued_at is required")
	}
	if config.ExpiresAt.IsZero() {
		return fmt.Errorf("expires_at is required")
	}
	if config.ExpiresAt.Before(config.IssuedAt) {
		return fmt.Errorf("expires_at must be after issued_at")
	}

	// Provenance
	if config.DerivedFrom.TestPlanID == "" {
		return fmt.Errorf("derived_from.test_plan_id is required")
	}

	// At least one action required
	if len(config.ConfigActions) == 0 {
		return fmt.Errorf("at least one config action is required")
	}

	// Validate all actions are allowlisted
	for _, action := range config.ConfigActions {
		if !isActionAllowed(action.Action) {
			return fmt.Errorf("action not allowed: %s", action.Action)
		}
	}

	// Operator meta required
	if config.OperatorMeta.OperatorID == "" {
		return fmt.Errorf("operator_meta.operator_id is required")
	}
	if config.OperatorMeta.DecisionRationale == "" {
		return fmt.Errorf("operator_meta.decision_rationale is required")
	}

	// Signature must be present
	if config.Signature == nil || len(config.Signature) != ed25519.SignatureSize {
		return fmt.Errorf("valid signature is required")
	}

	return nil
}

// isActionAllowed checks if an action is in the allowlist
func isActionAllowed(action string) bool {
	allowlist := map[string]bool{
		ActionSetBehaviorProfile:    true,
		ActionAdjustChunkSize:       true,
		ActionAdjustBackoffProfile:  true,
		ActionEnableDTN:             true,
		ActionDisableDTN:            true,
		ActionAdjustExitPrefWeights: true,
		ActionAdjustProbeBudget:     true,
		ActionAdjustBandwidthCap:    true,
	}
	return allowlist[action]
}

// canonicalEncodeAppliedConfig produces a deterministic byte encoding for signing
func canonicalEncodeAppliedConfig(config *AppliedConfig) ([]byte, error) {
	// Create a copy without signature
	configCopy := *config
	configCopy.Signature = nil

	// JSON encode with sorted keys
	encoded, err := json.Marshal(&configCopy)
	if err != nil {
		return nil, err
	}

	// Hash for determinism
	hash := sha256.Sum256(encoded)
	return hash[:], nil
}

// ConfigApplicationResult represents the outcome of applying a config
type ConfigApplicationResult struct {
	ConfigID         string                   `json:"config_id"`
	NodeID           string                   `json:"node_id"`
	AppliedAt        time.Time                `json:"applied_at"`
	ActionsApplied   []ActionApplicationResult `json:"actions_applied"`
	ActionsRejected  []ActionRejectionResult  `json:"actions_rejected"`
}

// ActionApplicationResult records a successfully applied action
type ActionApplicationResult struct {
	Action       string                 `json:"action"`
	Parameters   map[string]interface{} `json:"parameters"`
	PreviousValue interface{}            `json:"previous_value,omitempty"`
}

// ActionRejectionResult records a rejected action with reason
type ActionRejectionResult struct {
	Action       string `json:"action"`
	RejectReason string `json:"reject_reason"`
}

// SignConfigApplicationResult signs a result with the node's identity key
func SignConfigApplicationResult(result *ConfigApplicationResult, nodePrivKey ed25519.PrivateKey) ([]byte, error) {
	// Canonical encoding
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("encoding failed: %w", err)
	}

	hash := sha256.Sum256(encoded)

	// Sign
	sig := ed25519.Sign(nodePrivKey, hash[:])
	return sig, nil
}

// VerifyConfigApplicationResult verifies a result's signature
func VerifyConfigApplicationResult(result *ConfigApplicationResult, signature []byte, nodePubKey ed25519.PublicKey) error {
	if signature == nil || len(signature) != ed25519.SignatureSize {
		return fmt.Errorf("invalid signature")
	}

	// Canonical encoding
	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encoding failed: %w", err)
	}

	hash := sha256.Sum256(encoded)

	// Verify
	if !ed25519.Verify(nodePubKey, hash[:], signature) {
		return fmt.Errorf("signature verification failed")
	}

	return nil
}

// GetActionParameter retrieves a parameter from an action
func (ca *ConfigAction) GetActionParameter(key string) (interface{}, bool) {
	if ca.Parameters == nil {
		return nil, false
	}
	val, exists := ca.Parameters[key]
	return val, exists
}

// GetActionParameterString retrieves a string parameter
func (ca *ConfigAction) GetActionParameterString(key string) (string, error) {
	val, exists := ca.GetActionParameter(key)
	if !exists {
		return "", fmt.Errorf("parameter %s not found", key)
	}
	strVal, ok := val.(string)
	if !ok {
		return "", fmt.Errorf("parameter %s is not a string", key)
	}
	return strVal, nil
}

// GetActionParameterInt retrieves an int parameter
func (ca *ConfigAction) GetActionParameterInt(key string) (int, error) {
	val, exists := ca.GetActionParameter(key)
	if !exists {
		return 0, fmt.Errorf("parameter %s not found", key)
	}

	// Handle both int and float64 (JSON numbers)
	switch v := val.(type) {
	case int:
		return v, nil
	case float64:
		return int(v), nil
	default:
		return 0, fmt.Errorf("parameter %s is not an int", key)
	}
}

// GetActionParameterBool retrieves a bool parameter
func (ca *ConfigAction) GetActionParameterBool(key string) (bool, error) {
	val, exists := ca.GetActionParameter(key)
	if !exists {
		return false, fmt.Errorf("parameter %s not found", key)
	}
	boolVal, ok := val.(bool)
	if !ok {
		return false, fmt.Errorf("parameter %s is not a bool", key)
	}
	return boolVal, nil
}
