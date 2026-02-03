package node

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// wrapAdminKey wraps an Ed25519 public key for testing
func wrapAdminKey(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)
	return key
}

// TestNewAppliedConfigHandler validates handler creation
func TestNewAppliedConfigHandler(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	assert.NotNil(t, handler)
	assert.Equal(t, "node-001", handler.nodeID)
	assert.Equal(t, NodeRoleClient, handler.nodeRole)
	assert.Equal(t, "US", handler.region)
	assert.Equal(t, PlatformDesktop, handler.platform)
	assert.NotNil(t, handler.capabilities)
	assert.Empty(t, handler.activeConfigs)
}

// TestApplyConfig_ValidConfig validates successful config application
func TestApplyConfig_ValidConfig(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	// Create a valid applied config
	now := time.Now()
	expires := now.Add(24 * time.Hour)
	config := controlplane.NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionEnableDTN,
			Parameters: map[string]interface{}{
				"queue_size_mb": 20,
			},
		},
	}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test results show DTN improves reliability",
	}

	// Sign the config
	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Apply the config
	result, err := handler.ApplyConfig(config, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, "config-001", result.ConfigID)
	assert.Equal(t, "node-001", result.NodeID)
	assert.Len(t, result.ActionsApplied, 1)
	assert.Empty(t, result.ActionsRejected)

	// Check active config is stored
	activeConfig, exists := handler.GetActiveConfig("config-001")
	assert.True(t, exists)
	assert.Equal(t, "config-001", activeConfig.Config.AppliedConfigID)
}

// TestApplyConfig_InvalidSignature validates signature rejection
func TestApplyConfig_InvalidSignature(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	_, operatorPriv, _ := ed25519.GenerateKey(nil)
	wrongPub, _, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	now := time.Now()
	expires := now.Add(24 * time.Hour)
	config := controlplane.NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []controlplane.ConfigAction{{Action: controlplane.ActionEnableDTN}}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	// Sign with correct key
	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Apply with wrong key (should fail)
	_, err = handler.ApplyConfig(config, wrapAdminKey(t, wrongPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

// TestApplyConfig_ExpiredConfig validates expired config rejection
func TestApplyConfig_ExpiredConfig(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	// Create expired config
	now := time.Now()
	config := controlplane.NewAppliedConfig("config-001", now.Add(-2*time.Hour), now.Add(-1*time.Hour))
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []controlplane.ConfigAction{{Action: controlplane.ActionEnableDTN}}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Apply should fail (expired)
	_, err = handler.ApplyConfig(config, wrapAdminKey(t, operatorPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not active")
}

// TestApplyConfig_NotTargeted validates targeting logic
func TestApplyConfig_NotTargeted(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	// Node is CLIENT in US
	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	// Config targets RELAY nodes only
	now := time.Now()
	expires := now.Add(24 * time.Hour)
	config := controlplane.NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.TargetSelector.Roles = []string{"relay"}
	config.ConfigActions = []controlplane.ConfigAction{{Action: controlplane.ActionEnableDTN}}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Apply should succeed but not execute (not targeted)
	result, err := handler.ApplyConfig(config, wrapAdminKey(t, operatorPub))
	assert.NoError(t, err)
	assert.Nil(t, result) // No result for non-targeted config

	// Config should not be stored
	_, exists := handler.GetActiveConfig("config-001")
	assert.False(t, exists)
}

// TestApplyConfig_PlatformLimitEnforced validates platform hard limits
func TestApplyConfig_PlatformLimitEnforced(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	// Mobile platform: no DTN support
	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformServer, nodePriv, logger)

	now := time.Now()
	expires := now.Add(24 * time.Hour)
	config := controlplane.NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionEnableDTN,
		},
	}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Apply should partially fail (DTN not supported on server)
	result, err := handler.ApplyConfig(config, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)
	assert.Empty(t, result.ActionsApplied)
	assert.Len(t, result.ActionsRejected, 1)
	assert.Contains(t, result.ActionsRejected[0].RejectReason, "does not support DTN")
}

// TestApplyConfig_BandwidthCapEnforced validates bandwidth cap enforcement
func TestApplyConfig_BandwidthCapEnforced(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	// Mobile platform: 5 Mbps cap
	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformMobile, nodePriv, logger)

	now := time.Now()
	expires := now.Add(24 * time.Hour)
	config := controlplane.NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionAdjustBandwidthCap,
			Parameters: map[string]interface{}{
				"bandwidth_mbps": 100, // Exceeds mobile cap of 5 Mbps
			},
		},
	}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Apply should reject (exceeds platform cap)
	result, err := handler.ApplyConfig(config, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)
	assert.Empty(t, result.ActionsApplied)
	assert.Len(t, result.ActionsRejected, 1)
	assert.Contains(t, result.ActionsRejected[0].RejectReason, "exceeds platform cap")
}

// TestApplyConfig_PartialApply validates partial application
func TestApplyConfig_PartialApply(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	now := time.Now()
	expires := now.Add(24 * time.Hour)
	config := controlplane.NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionEnableDTN, // Should succeed
		},
		{
			Action: controlplane.ActionAdjustChunkSize, // Should succeed
			Parameters: map[string]interface{}{
				"size_kb": 32,
			},
		},
		{
			Action: controlplane.ActionAdjustChunkSize, // Should fail (out of bounds)
			Parameters: map[string]interface{}{
				"size_kb": 1000, // Exceeds max of 64
			},
		},
	}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)

	// Apply should partially succeed
	result, err := handler.ApplyConfig(config, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)
	assert.Len(t, result.ActionsApplied, 2)
	assert.Len(t, result.ActionsRejected, 1)
	assert.Equal(t, controlplane.ActionAdjustChunkSize, result.ActionsRejected[0].Action)
	assert.Contains(t, result.ActionsRejected[0].RejectReason, "out of bounds")
}

// TestApplyConfig_ChunkSizeValidation validates chunk size bounds
func TestApplyConfig_ChunkSizeValidation(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	// Test 1: Valid chunk size
	now := time.Now()
	expires := now.Add(24 * time.Hour)
	validConfig := controlplane.NewAppliedConfig("config-001", now, expires)
	validConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	validConfig.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionAdjustChunkSize,
			Parameters: map[string]interface{}{
				"size_kb": 32, // Valid: [4, 64]
			},
		},
	}
	validConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err := controlplane.SignAppliedConfig(validConfig, operatorPriv)
	require.NoError(t, err)

	result, err := handler.ApplyConfig(validConfig, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)
	assert.Len(t, result.ActionsApplied, 1)
	assert.Empty(t, result.ActionsRejected)

	// Test 2: Too small
	tooSmallConfig := controlplane.NewAppliedConfig("config-002", now, expires)
	tooSmallConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	tooSmallConfig.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionAdjustChunkSize,
			Parameters: map[string]interface{}{
				"size_kb": 2, // Too small
			},
		},
	}
	tooSmallConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err = controlplane.SignAppliedConfig(tooSmallConfig, operatorPriv)
	require.NoError(t, err)

	result, err = handler.ApplyConfig(tooSmallConfig, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)
	assert.Empty(t, result.ActionsApplied)
	assert.Len(t, result.ActionsRejected, 1)
	assert.Contains(t, result.ActionsRejected[0].RejectReason, "out of bounds")
}

// TestApplyConfig_ProfileValidation validates behavior profile validation
func TestApplyConfig_ProfileValidation(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	now := time.Now()
	expires := now.Add(24 * time.Hour)

	// Test 1: Valid profile
	validConfig := controlplane.NewAppliedConfig("config-001", now, expires)
	validConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	validConfig.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionSetBehaviorProfile,
			Parameters: map[string]interface{}{
				"profile_id": string(ProfileWebObjectHTTPS),
			},
		},
	}
	validConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err := controlplane.SignAppliedConfig(validConfig, operatorPriv)
	require.NoError(t, err)

	result, err := handler.ApplyConfig(validConfig, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)
	assert.Len(t, result.ActionsApplied, 1)

	// Test 2: Invalid profile
	invalidConfig := controlplane.NewAppliedConfig("config-002", now, expires)
	invalidConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	invalidConfig.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionSetBehaviorProfile,
			Parameters: map[string]interface{}{
				"profile_id": "PROFILE_NONEXISTENT",
			},
		},
	}
	invalidConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err = controlplane.SignAppliedConfig(invalidConfig, operatorPriv)
	require.NoError(t, err)

	result, err = handler.ApplyConfig(invalidConfig, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)
	assert.Empty(t, result.ActionsApplied)
	assert.Len(t, result.ActionsRejected, 1)
	assert.Contains(t, result.ActionsRejected[0].RejectReason, "not found")
}

// TestListActiveConfigs validates active config listing
func TestListActiveConfigs(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	// Initially empty
	active := handler.ListActiveConfigs()
	assert.Empty(t, active)

	// Apply two configs
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	config1 := controlplane.NewAppliedConfig("config-001", now, expires)
	config1.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config1.ConfigActions = []controlplane.ConfigAction{{Action: controlplane.ActionEnableDTN}}
	config1.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}
	err := controlplane.SignAppliedConfig(config1, operatorPriv)
	require.NoError(t, err)
	_, err = handler.ApplyConfig(config1, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)

	config2 := controlplane.NewAppliedConfig("config-002", now, expires)
	config2.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config2.ConfigActions = []controlplane.ConfigAction{{Action: controlplane.ActionDisableDTN}}
	config2.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}
	err = controlplane.SignAppliedConfig(config2, operatorPriv)
	require.NoError(t, err)
	_, err = handler.ApplyConfig(config2, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)

	// Should have two active configs
	active = handler.ListActiveConfigs()
	assert.Len(t, active, 2)
}

// TestExplainBehavior validates behavior explanation
func TestExplainBehavior(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	now := time.Now()
	expires := now.Add(24 * time.Hour)
	config := controlplane.NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []controlplane.ConfigAction{{Action: controlplane.ActionEnableDTN}}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "operator@example.com",
		DecisionRationale: "Test results show 15% improvement",
	}

	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)
	_, err = handler.ApplyConfig(config, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)

	// Get explanation
	explanation := handler.ExplainBehavior("config-001")
	assert.Contains(t, explanation, "15% improvement")
	assert.Contains(t, explanation, "operator@example.com")
	assert.Contains(t, explanation, "plan-001")
	assert.Contains(t, explanation, "Actions Applied: 1")
}

// TestGetActiveConfig_Expired validates expired config cleanup
func TestGetActiveConfig_Expired(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)
	operatorPub, operatorPriv, _ := ed25519.GenerateKey(nil)

	handler := NewAppliedConfigHandler("node-001", NodeRoleClient, "US", PlatformDesktop, nodePriv, logger)

	// Create config that expires in 100ms
	now := time.Now()
	expires := now.Add(100 * time.Millisecond)
	config := controlplane.NewAppliedConfig("config-001", now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-001"}
	config.ConfigActions = []controlplane.ConfigAction{{Action: controlplane.ActionEnableDTN}}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "op-001",
		DecisionRationale: "Test",
	}

	err := controlplane.SignAppliedConfig(config, operatorPriv)
	require.NoError(t, err)
	_, err = handler.ApplyConfig(config, wrapAdminKey(t, operatorPub))
	require.NoError(t, err)

	// Should exist initially
	_, exists := handler.GetActiveConfig("config-001")
	assert.True(t, exists)

	// Wait for expiration
	time.Sleep(150 * time.Millisecond)

	// Should be removed after expiration
	_, exists = handler.GetActiveConfig("config-001")
	assert.False(t, exists)
}
