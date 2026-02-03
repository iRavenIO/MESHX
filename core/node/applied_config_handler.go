package node

import (
	"crypto/ed25519"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"go.uber.org/zap"
)

// AppliedConfigHandler manages node-side application of operator-signed configs
//
// Philosophy:
// - Nodes execute operator decisions, never self-escalate
// - Every config application is auditable
// - Platform hard limits ALWAYS enforced
// - Precedence: Platform > CrisisDirective > AppliedConfig > AdminPolicy > UserConfig
// - Partial apply allowed (with explicit logging)
type AppliedConfigHandler struct {
	// Node identity
	nodeID      string
	nodeRole    NodeRole
	region      string
	platform    Platform
	identityKey ed25519.PrivateKey

	// Platform capabilities (hard limits)
	capabilities PlatformCapabilities

	// Active applied configs (for audit trail)
	activeConfigs map[string]*ActiveConfig

	logger *zap.Logger
}

// ActiveConfig tracks an applied configuration
type ActiveConfig struct {
	Config           *controlplane.AppliedConfig
	AppliedAt        time.Time
	ActionsApplied   []controlplane.ActionApplicationResult
	ActionsRejected  []controlplane.ActionRejectionResult
	ExplanationWhy   string // Why is this behavior active?
	ExplanationWho   string // Who authorized it?
	ExplanationFrom  string // What evidence led to this?
	ExplanationUntil string // When does it expire?
}

// NewAppliedConfigHandler creates a new config handler
func NewAppliedConfigHandler(
	nodeID string,
	nodeRole NodeRole,
	region string,
	platform Platform,
	identityKey ed25519.PrivateKey,
	logger *zap.Logger,
) *AppliedConfigHandler {
	return &AppliedConfigHandler{
		nodeID:        nodeID,
		nodeRole:      nodeRole,
		region:        region,
		platform:      platform,
		identityKey:   identityKey,
		capabilities:  GetPlatformCapabilities(platform),
		activeConfigs: make(map[string]*ActiveConfig),
		logger:        logger,
	}
}

// ApplyConfig validates and applies an operator-signed configuration.
// Accepts algorithm-aware AdminPublicKey supporting Ed25519 or ECDSA-P256.
func (ach *AppliedConfigHandler) ApplyConfig(
	config *controlplane.AppliedConfig,
	operatorPubKey *adminkey.AdminPublicKey,
) (*controlplane.ConfigApplicationResult, error) {

	// Step 1: Structural validation
	if err := controlplane.ValidateAppliedConfig(config); err != nil {
		ach.logger.Error("Config validation failed",
			zap.String("config_id", config.AppliedConfigID),
			zap.Error(err))
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	// Step 2: Signature verification
	if err := controlplane.VerifyAppliedConfig(config, operatorPubKey); err != nil {
		ach.logger.Error("Signature verification failed",
			zap.String("config_id", config.AppliedConfigID),
			zap.Error(err))
		return nil, fmt.Errorf("signature verification failed: %w", err)
	}

	// Step 3: Check if config is active
	if !config.IsActive() {
		ach.logger.Warn("Config is not active (expired or not yet valid)",
			zap.String("config_id", config.AppliedConfigID))
		return nil, fmt.Errorf("config is not active")
	}

	// Step 4: Check if this node is targeted
	if !config.IsTargeted(ach.nodeID, string(ach.nodeRole), ach.region) {
		ach.logger.Info("Config not targeted at this node, skipping",
			zap.String("config_id", config.AppliedConfigID))
		return nil, nil // Not an error, just not for us
	}

	// Step 5: Apply actions (partial apply allowed)
	result := &controlplane.ConfigApplicationResult{
		ConfigID:        config.AppliedConfigID,
		NodeID:          ach.nodeID,
		AppliedAt:       time.Now(),
		ActionsApplied:  make([]controlplane.ActionApplicationResult, 0),
		ActionsRejected: make([]controlplane.ActionRejectionResult, 0),
	}

	for _, action := range config.ConfigActions {
		applied, rejected := ach.applyAction(config, action)
		if applied != nil {
			result.ActionsApplied = append(result.ActionsApplied, *applied)
		}
		if rejected != nil {
			result.ActionsRejected = append(result.ActionsRejected, *rejected)
		}
	}

	// Step 6: Store active config for audit trail
	activeConfig := &ActiveConfig{
		Config:           config,
		AppliedAt:        result.AppliedAt,
		ActionsApplied:   result.ActionsApplied,
		ActionsRejected:  result.ActionsRejected,
		ExplanationWhy:   fmt.Sprintf("Operator decision: %s", config.OperatorMeta.DecisionRationale),
		ExplanationWho:   fmt.Sprintf("Operator: %s", config.OperatorMeta.OperatorID),
		ExplanationFrom:  fmt.Sprintf("Derived from TestPlan: %s", config.DerivedFrom.TestPlanID),
		ExplanationUntil: fmt.Sprintf("Expires: %s", config.ExpiresAt.Format(time.RFC3339)),
	}
	ach.activeConfigs[config.AppliedConfigID] = activeConfig

	ach.logger.Info("Config applied",
		zap.String("config_id", config.AppliedConfigID),
		zap.Int("actions_applied", len(result.ActionsApplied)),
		zap.Int("actions_rejected", len(result.ActionsRejected)))

	return result, nil
}

// applyAction applies a single configuration action
// Returns (applied result, rejection result)
// At least one will be non-nil
func (ach *AppliedConfigHandler) applyAction(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	switch action.Action {
	case controlplane.ActionSetBehaviorProfile:
		return ach.applySetBehaviorProfile(config, action)
	case controlplane.ActionAdjustChunkSize:
		return ach.applyAdjustChunkSize(config, action)
	case controlplane.ActionAdjustBackoffProfile:
		return ach.applyAdjustBackoffProfile(config, action)
	case controlplane.ActionEnableDTN:
		return ach.applyEnableDTN(config, action)
	case controlplane.ActionDisableDTN:
		return ach.applyDisableDTN(config, action)
	case controlplane.ActionAdjustExitPrefWeights:
		return ach.applyAdjustExitPrefWeights(config, action)
	case controlplane.ActionAdjustProbeBudget:
		return ach.applyAdjustProbeBudget(config, action)
	case controlplane.ActionAdjustBandwidthCap:
		return ach.applyAdjustBandwidthCap(config, action)
	default:
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: "unknown action",
		}
	}
}

// Action implementations (these would integrate with actual MESHX components)

func (ach *AppliedConfigHandler) applySetBehaviorProfile(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	profileID, err := action.GetActionParameterString("profile_id")
	if err != nil {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("invalid profile_id: %v", err),
		}
	}

	// Validate profile exists in catalog
	profileCatalog := NewProfileCatalog()
	_, err = profileCatalog.GetProfile(ProfileID(profileID))
	if err != nil {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("profile not found: %s", profileID),
		}
	}

	// TODO: Actually apply profile (integrate with traffic shaping)
	ach.logger.Info("Behavior profile set",
		zap.String("profile_id", profileID),
		zap.String("config_id", config.AppliedConfigID))

	return &controlplane.ActionApplicationResult{
		Action:        action.Action,
		Parameters:    action.Parameters,
		PreviousValue: nil, // Would store previous profile
	}, nil
}

func (ach *AppliedConfigHandler) applyAdjustChunkSize(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	sizeKB, err := action.GetActionParameterInt("size_kb")
	if err != nil {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("invalid size_kb: %v", err),
		}
	}

	// Validate bounds (4 KB - 64 KB)
	if sizeKB < 4 || sizeKB > 64 {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("chunk size %d KB out of bounds [4, 64]", sizeKB),
		}
	}

	// TODO: Actually apply chunk size
	ach.logger.Info("Chunk size adjusted",
		zap.Int("size_kb", sizeKB),
		zap.String("config_id", config.AppliedConfigID))

	return &controlplane.ActionApplicationResult{
		Action:        action.Action,
		Parameters:    action.Parameters,
		PreviousValue: 16, // Default chunk size
	}, nil
}

func (ach *AppliedConfigHandler) applyAdjustBackoffProfile(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	profile, err := action.GetActionParameterString("profile")
	if err != nil {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("invalid profile: %v", err),
		}
	}

	// Validate profile name
	validProfiles := map[string]bool{
		"conservative": true,
		"moderate":     true,
		"aggressive":   true,
	}
	if !validProfiles[profile] {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("invalid backoff profile: %s", profile),
		}
	}

	// TODO: Actually apply backoff profile
	ach.logger.Info("Backoff profile adjusted",
		zap.String("profile", profile),
		zap.String("config_id", config.AppliedConfigID))

	return &controlplane.ActionApplicationResult{
		Action:        action.Action,
		Parameters:    action.Parameters,
		PreviousValue: "moderate",
	}, nil
}

func (ach *AppliedConfigHandler) applyEnableDTN(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	// Check if platform supports DTN
	if !ach.capabilities.AllowDTN {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: "platform does not support DTN",
		}
	}

	// TODO: Actually enable DTN
	ach.logger.Info("DTN enabled",
		zap.String("config_id", config.AppliedConfigID))

	return &controlplane.ActionApplicationResult{
		Action:        action.Action,
		Parameters:    action.Parameters,
		PreviousValue: false,
	}, nil
}

func (ach *AppliedConfigHandler) applyDisableDTN(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	// TODO: Actually disable DTN
	ach.logger.Info("DTN disabled",
		zap.String("config_id", config.AppliedConfigID))

	return &controlplane.ActionApplicationResult{
		Action:        action.Action,
		Parameters:    action.Parameters,
		PreviousValue: true,
	}, nil
}

func (ach *AppliedConfigHandler) applyAdjustExitPrefWeights(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	// Get preferred regions
	preferredVal, exists := action.GetActionParameter("preferred_regions")
	if !exists {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: "preferred_regions required",
		}
	}

	// Type assertion for string slice
	preferred, ok := preferredVal.([]interface{})
	if !ok {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: "preferred_regions must be array",
		}
	}

	// TODO: Actually apply exit preference weights
	ach.logger.Info("Exit preference weights adjusted",
		zap.Int("num_preferred", len(preferred)),
		zap.String("config_id", config.AppliedConfigID))

	return &controlplane.ActionApplicationResult{
		Action:     action.Action,
		Parameters: action.Parameters,
	}, nil
}

func (ach *AppliedConfigHandler) applyAdjustProbeBudget(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	probesPerHour, err := action.GetActionParameterInt("probes_per_hour")
	if err != nil {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("invalid probes_per_hour: %v", err),
		}
	}

	// Validate bounds (1-100 probes per hour)
	if probesPerHour < 1 || probesPerHour > 100 {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("probes_per_hour %d out of bounds [1, 100]", probesPerHour),
		}
	}

	// TODO: Actually apply probe budget
	ach.logger.Info("Probe budget adjusted",
		zap.Int("probes_per_hour", probesPerHour),
		zap.String("config_id", config.AppliedConfigID))

	return &controlplane.ActionApplicationResult{
		Action:        action.Action,
		Parameters:    action.Parameters,
		PreviousValue: 10,
	}, nil
}

func (ach *AppliedConfigHandler) applyAdjustBandwidthCap(
	config *controlplane.AppliedConfig,
	action controlplane.ConfigAction,
) (*controlplane.ActionApplicationResult, *controlplane.ActionRejectionResult) {

	newCapMbps, err := action.GetActionParameterInt("bandwidth_mbps")
	if err != nil {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("invalid bandwidth_mbps: %v", err),
		}
	}

	// Check against platform hard limit
	platformCap := ach.capabilities.MaxBandwidthMbps
	if platformCap > 0 && newCapMbps > platformCap {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("bandwidth %d Mbps exceeds platform cap %d Mbps", newCapMbps, platformCap),
		}
	}

	// Check against config safety cap
	if newCapMbps > config.SafetyCaps.MaxBandwidthMbps {
		return nil, &controlplane.ActionRejectionResult{
			Action:       action.Action,
			RejectReason: fmt.Sprintf("bandwidth %d Mbps exceeds config safety cap %d Mbps", newCapMbps, config.SafetyCaps.MaxBandwidthMbps),
		}
	}

	// TODO: Actually apply bandwidth cap
	ach.logger.Info("Bandwidth cap adjusted",
		zap.Int("bandwidth_mbps", newCapMbps),
		zap.String("config_id", config.AppliedConfigID))

	return &controlplane.ActionApplicationResult{
		Action:        action.Action,
		Parameters:    action.Parameters,
		PreviousValue: platformCap,
	}, nil
}

// GetActiveConfig retrieves an active config for audit purposes
func (ach *AppliedConfigHandler) GetActiveConfig(configID string) (*ActiveConfig, bool) {
	config, exists := ach.activeConfigs[configID]
	if !exists {
		return nil, false
	}

	// Check if expired
	if !config.Config.IsActive() {
		delete(ach.activeConfigs, configID)
		return nil, false
	}

	return config, true
}

// ListActiveConfigs returns all currently active configs
func (ach *AppliedConfigHandler) ListActiveConfigs() []*ActiveConfig {
	active := make([]*ActiveConfig, 0)

	for configID, config := range ach.activeConfigs {
		if config.Config.IsActive() {
			active = append(active, config)
		} else {
			// Clean up expired configs
			delete(ach.activeConfigs, configID)
		}
	}

	return active
}

// ExplainBehavior returns human-readable explanation of why a behavior is active
func (ach *AppliedConfigHandler) ExplainBehavior(configID string) string {
	config, exists := ach.GetActiveConfig(configID)
	if !exists {
		return "No active config found"
	}

	return fmt.Sprintf(`
Behavior Explanation:
- Why: %s
- Who: %s
- Evidence: %s
- Until: %s
- Actions Applied: %d
- Actions Rejected: %d
`,
		config.ExplanationWhy,
		config.ExplanationWho,
		config.ExplanationFrom,
		config.ExplanationUntil,
		len(config.ActionsApplied),
		len(config.ActionsRejected),
	)
}
