package controlplane

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wrapAdminKey wraps an Ed25519 public key for testing
func wrapAdminKeyConfig(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)
	return key
}

// TestNewAppliedConfig validates applied config creation
func TestNewAppliedConfig(t *testing.T) {
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	config := NewAppliedConfig("config-001", now, expires)

	assert.Equal(t, AppliedConfigVersion, config.Version)
	assert.Equal(t, "config-001", config.AppliedConfigID)
	assert.Equal(t, now, config.IssuedAt)
	assert.Equal(t, expires, config.ExpiresAt)
	assert.NotNil(t, config.ConfigActions)
	assert.Equal(t, 100, config.SafetyCaps.MaxBandwidthMbps) // Conservative default
}

// TestSignAndVerifyAppliedConfig validates signature operations
func TestSignAndVerifyAppliedConfig(t *testing.T) {
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	config := NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = DerivedFrom{
		TestPlanID:       "plan-001",
		TestResultHashes: []string{"abc123", "def456"},
	}
	config.ConfigActions = []ConfigAction{
		{
			Action: ActionEnableDTN,
			Parameters: map[string]interface{}{
				"queue_size_mb": 20,
			},
		},
	}
	config.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test results show DTN improves reliability in region IR",
	}

	// Sign the config
	err := SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)
	assert.NotNil(t, config.Signature)
	assert.Len(t, config.Signature, ed25519.SignatureSize)

	// Verify the signature
	err = VerifyAppliedConfig(config, wrapAdminKeyConfig(t, operatorPub))
	assert.NoError(t, err)
}

// TestAppliedConfig_SignatureTampering validates tamper detection
func TestAppliedConfig_SignatureTampering(t *testing.T) {
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	config := NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	config.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	// Sign the config
	err := SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Tamper with the config
	config.ConfigActions = append(config.ConfigActions, ConfigAction{Action: ActionDisableDTN})

	// Verification should fail
	err = VerifyAppliedConfig(config, wrapAdminKeyConfig(t, operatorPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

// TestAppliedConfig_WrongKey validates signature verification with wrong key
func TestAppliedConfig_WrongKey(t *testing.T) {
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)
	wrongPub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	config := NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	config.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	// Sign with correct key
	err := SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Verify with wrong key
	err = VerifyAppliedConfig(config, wrapAdminKeyConfig(t, wrongPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")

	// Verify with correct key (should succeed)
	err = VerifyAppliedConfig(config, wrapAdminKeyConfig(t, operatorPub))
	assert.NoError(t, err)
}

// TestAppliedConfig_IsActive validates time-based activation
func TestAppliedConfig_IsActive(t *testing.T) {
	now := time.Now()

	// Test 1: Currently active config
	activeConfig := NewAppliedConfig("config-001", now.Add(-1*time.Hour), now.Add(1*time.Hour))
	assert.True(t, activeConfig.IsActive())

	// Test 2: Not yet active config
	futureConfig := NewAppliedConfig("config-002", now.Add(1*time.Hour), now.Add(2*time.Hour))
	assert.False(t, futureConfig.IsActive())

	// Test 3: Expired config
	expiredConfig := NewAppliedConfig("config-003", now.Add(-2*time.Hour), now.Add(-1*time.Hour))
	assert.False(t, expiredConfig.IsActive())
}

// TestAppliedConfig_IsTargeted validates node targeting logic
func TestAppliedConfig_IsTargeted(t *testing.T) {
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	// Test 1: No targeting (all nodes)
	configAll := NewAppliedConfig("config-001", now, expires)
	assert.True(t, configAll.IsTargeted("node-001", "client", "US"))
	assert.True(t, configAll.IsTargeted("node-002", "relay", "IR"))

	// Test 2: Specific node targeting
	configSpecific := NewAppliedConfig("config-002", now, expires)
	configSpecific.TargetSelector.NodeIDs = []string{"node-001", "node-003"}
	assert.True(t, configSpecific.IsTargeted("node-001", "client", "US"))
	assert.False(t, configSpecific.IsTargeted("node-002", "client", "US"))
	assert.True(t, configSpecific.IsTargeted("node-003", "relay", "IR"))

	// Test 3: Role targeting
	configRole := NewAppliedConfig("config-003", now, expires)
	configRole.TargetSelector.Roles = []string{"client"}
	assert.True(t, configRole.IsTargeted("node-001", "client", "US"))
	assert.False(t, configRole.IsTargeted("node-002", "relay", "US"))

	// Test 4: Region targeting
	configRegion := NewAppliedConfig("config-004", now, expires)
	configRegion.TargetSelector.Regions = []string{"IR", "CN"}
	assert.True(t, configRegion.IsTargeted("node-001", "client", "IR"))
	assert.False(t, configRegion.IsTargeted("node-002", "client", "US"))

	// Test 5: Combined role + region targeting
	configCombined := NewAppliedConfig("config-005", now, expires)
	configCombined.TargetSelector.Roles = []string{"client"}
	configCombined.TargetSelector.Regions = []string{"IR"}
	assert.True(t, configCombined.IsTargeted("node-001", "client", "IR"))
	assert.False(t, configCombined.IsTargeted("node-002", "client", "US")) // Wrong region
	assert.False(t, configCombined.IsTargeted("node-003", "relay", "IR"))  // Wrong role
}

// TestValidateAppliedConfig validates structural validation
func TestValidateAppliedConfig(t *testing.T) {
	_, operatorPriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	// Test 1: Valid config
	validConfig := NewAppliedConfig("config-001", now, expires)
	validConfig.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	validConfig.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	validConfig.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test results show DTN needed",
	}
	err := SignAppliedConfig(validConfig, operatorPriv)
	require.NoError(t, err)

	err = ValidateAppliedConfig(validConfig)
	assert.NoError(t, err)

	// Test 2: Missing config ID
	noID := NewAppliedConfig("", now, expires)
	noID.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	noID.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	noID.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}
	err = SignAppliedConfig(noID, operatorPriv)
	require.NoError(t, err)
	err = ValidateAppliedConfig(noID)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "applied_config_id is required")

	// Test 3: Missing test plan ID
	noTestPlan := NewAppliedConfig("config-003", now, expires)
	noTestPlan.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	noTestPlan.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}
	err = SignAppliedConfig(noTestPlan, operatorPriv)
	require.NoError(t, err)
	err = ValidateAppliedConfig(noTestPlan)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "test_plan_id is required")

	// Test 4: No actions
	noActions := NewAppliedConfig("config-004", now, expires)
	noActions.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	noActions.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}
	err = SignAppliedConfig(noActions, operatorPriv)
	require.NoError(t, err)
	err = ValidateAppliedConfig(noActions)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "at least one config action")

	// Test 5: Invalid action (not in allowlist)
	invalidAction := NewAppliedConfig("config-005", now, expires)
	invalidAction.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	invalidAction.ConfigActions = []ConfigAction{{Action: "hack_the_planet"}}
	invalidAction.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}
	err = SignAppliedConfig(invalidAction, operatorPriv)
	require.NoError(t, err)
	err = ValidateAppliedConfig(invalidAction)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "action not allowed")

	// Test 6: Missing operator ID
	noOperator := NewAppliedConfig("config-006", now, expires)
	noOperator.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	noOperator.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	noOperator.OperatorMeta = OperatorMeta{
		DecisionRationale: "Test",
	}
	err = SignAppliedConfig(noOperator, operatorPriv)
	require.NoError(t, err)
	err = ValidateAppliedConfig(noOperator)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "operator_id is required")

	// Test 7: Missing decision rationale
	noRationale := NewAppliedConfig("config-007", now, expires)
	noRationale.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	noRationale.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	noRationale.OperatorMeta = OperatorMeta{
		OperatorID: "op-001",
	}
	err = SignAppliedConfig(noRationale, operatorPriv)
	require.NoError(t, err)
	err = ValidateAppliedConfig(noRationale)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "decision_rationale is required")

	// Test 8: Invalid time bounds
	invalidTime := NewAppliedConfig("config-008", expires, now)
	invalidTime.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	invalidTime.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	invalidTime.OperatorMeta = OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}
	err = SignAppliedConfig(invalidTime, operatorPriv)
	require.NoError(t, err)
	err = ValidateAppliedConfig(invalidTime)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "expires_at must be after issued_at")
}

// TestAllowlistedActions validates action allowlist
func TestAllowlistedActions(t *testing.T) {
	// Valid actions
	assert.True(t, isActionAllowed(ActionSetBehaviorProfile))
	assert.True(t, isActionAllowed(ActionAdjustChunkSize))
	assert.True(t, isActionAllowed(ActionAdjustBackoffProfile))
	assert.True(t, isActionAllowed(ActionEnableDTN))
	assert.True(t, isActionAllowed(ActionDisableDTN))
	assert.True(t, isActionAllowed(ActionAdjustExitPrefWeights))
	assert.True(t, isActionAllowed(ActionAdjustProbeBudget))
	assert.True(t, isActionAllowed(ActionAdjustBandwidthCap))

	// Invalid actions
	assert.False(t, isActionAllowed("invalid_action"))
	assert.False(t, isActionAllowed("execute_code"))
	assert.False(t, isActionAllowed(""))
}

// TestConfigAction_ParameterRetrieval validates parameter accessors
func TestConfigAction_ParameterRetrieval(t *testing.T) {
	action := ConfigAction{
		Action: ActionAdjustChunkSize,
		Parameters: map[string]interface{}{
			"size_kb":     16,
			"profile":     "conservative",
			"enabled":     true,
			"float_value": 3.14,
		},
	}

	// Test int parameter
	intVal, err := action.GetActionParameterInt("size_kb")
	assert.NoError(t, err)
	assert.Equal(t, 16, intVal)

	// Test string parameter
	strVal, err := action.GetActionParameterString("profile")
	assert.NoError(t, err)
	assert.Equal(t, "conservative", strVal)

	// Test bool parameter
	boolVal, err := action.GetActionParameterBool("enabled")
	assert.NoError(t, err)
	assert.True(t, boolVal)

	// Test missing parameter
	_, err = action.GetActionParameterInt("nonexistent")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")

	// Test type mismatch
	_, err = action.GetActionParameterInt("profile")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not an int")
}

// TestConfigAction_FloatAsInt validates float64 to int conversion (JSON numbers)
func TestConfigAction_FloatAsInt(t *testing.T) {
	action := ConfigAction{
		Action: ActionAdjustChunkSize,
		Parameters: map[string]interface{}{
			"size_kb": float64(16), // JSON unmarshaling produces float64
		},
	}

	// Should handle float64 from JSON
	intVal, err := action.GetActionParameterInt("size_kb")
	assert.NoError(t, err)
	assert.Equal(t, 16, intVal)
}

// TestSignAndVerifyConfigApplicationResult validates result signature operations
func TestSignAndVerifyConfigApplicationResult(t *testing.T) {
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	result := &ConfigApplicationResult{
		ConfigID:  "config-001",
		NodeID:    "node-001",
		AppliedAt: now,
		ActionsApplied: []ActionApplicationResult{
			{
				Action: ActionEnableDTN,
				Parameters: map[string]interface{}{
					"queue_size_mb": 20,
				},
				PreviousValue: false,
			},
		},
		ActionsRejected: []ActionRejectionResult{
			{
				Action:       ActionAdjustBandwidthCap,
				RejectReason: "exceeds platform cap",
			},
		},
	}

	// Sign the result
	sig, err := SignConfigApplicationResult(result, nodePriv)
	require.NoError(t, err)
	assert.NotNil(t, sig)
	assert.Len(t, sig, ed25519.SignatureSize)

	// Verify the signature
	err = VerifyConfigApplicationResult(result, sig, nodePub)
	assert.NoError(t, err)
}

// TestConfigApplicationResult_SignatureTampering validates result tamper detection
func TestConfigApplicationResult_SignatureTampering(t *testing.T) {
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	result := &ConfigApplicationResult{
		ConfigID:  "config-001",
		NodeID:    "node-001",
		AppliedAt: now,
		ActionsApplied: []ActionApplicationResult{
			{
				Action: ActionEnableDTN,
			},
		},
	}

	// Sign the result
	sig, err := SignConfigApplicationResult(result, nodePriv)
	require.NoError(t, err)

	// Tamper with the result
	result.ActionsApplied[0].Action = ActionDisableDTN

	// Verification should fail
	err = VerifyConfigApplicationResult(result, sig, nodePub)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

// TestAppliedConfig_OperatorMeta validates operator metadata requirements
func TestAppliedConfig_OperatorMeta(t *testing.T) {
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	config := NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []ConfigAction{{Action: ActionEnableDTN}}
	config.OperatorMeta = OperatorMeta{
		OperatorID:        "operator@example.com",
		DecisionRationale: "Test results from plan-001 show 15% improvement in IR region with DTN enabled",
		LegalReference:    "Incident-2026-001",
		IncidentReference: "INC-123",
	}

	// Verify all fields are captured
	assert.Equal(t, "operator@example.com", config.OperatorMeta.OperatorID)
	assert.Contains(t, config.OperatorMeta.DecisionRationale, "15% improvement")
	assert.Equal(t, "Incident-2026-001", config.OperatorMeta.LegalReference)
	assert.Equal(t, "INC-123", config.OperatorMeta.IncidentReference)
}

// TestAppliedConfig_SafetyCaps validates safety cap handling
func TestAppliedConfig_SafetyCaps(t *testing.T) {
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	config := NewAppliedConfig("config-001", now, expires)
	config.SafetyCaps = SafetyCaps{
		MaxBandwidthMbps:    50,
		MaxConcurrentFlows:  25,
		MaxTestActivityRate: 5,
	}

	assert.Equal(t, 50, config.SafetyCaps.MaxBandwidthMbps)
	assert.Equal(t, 25, config.SafetyCaps.MaxConcurrentFlows)
	assert.Equal(t, 5, config.SafetyCaps.MaxTestActivityRate)
}

// TestAppliedConfig_DerivedFrom validates provenance tracking
func TestAppliedConfig_DerivedFrom(t *testing.T) {
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	config := NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = DerivedFrom{
		TestPlanID: "plan-001",
		TestResultHashes: []string{
			"a1b2c3d4e5f6",
			"f6e5d4c3b2a1",
		},
	}

	// Verify provenance is traceable
	assert.Equal(t, "plan-001", config.DerivedFrom.TestPlanID)
	assert.Len(t, config.DerivedFrom.TestResultHashes, 2)
	assert.Contains(t, config.DerivedFrom.TestResultHashes, "a1b2c3d4e5f6")
}
