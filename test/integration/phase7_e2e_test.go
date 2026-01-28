package integration

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/core/node"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// Phase 7 End-to-End Integration Tests
// These tests validate the COMPLETE crisis decision loop:
//   1. Operator issues TestPlan
//   2. Nodes execute tests
//   3. Nodes return signed reports
//   4. Operator issues AppliedConfig
//   5. Nodes apply config (bounded)
//   6. Expiration and rollback

// TestNodeSimulator represents a simulated MESHX node
type TestNodeSimulator struct {
	NodeID      string
	Role        node.NodeRole
	Region      string
	Platform    node.Platform
	IdentityKey ed25519.PrivateKey
	IdentityPub ed25519.PublicKey

	TestExecutor    *node.TestExecutor
	ConfigHandler   *node.AppliedConfigHandler
	ExecutedTests   []*controlplane.TestResult
	AppliedConfigs  []string
	Logger          *zap.Logger
}

// NewTestNodeSimulator creates a simulated node
func NewTestNodeSimulator(nodeID string, role node.NodeRole, region string, platform node.Platform) *TestNodeSimulator {
	logger, _ := zap.NewDevelopment()
	pub, priv, _ := ed25519.GenerateKey(nil)

	executor := node.NewTestExecutor(nodeID, role, region, priv, logger)
	handler := node.NewAppliedConfigHandler(nodeID, role, region, platform, priv, logger)

	return &TestNodeSimulator{
		NodeID:          nodeID,
		Role:            role,
		Region:          region,
		Platform:        platform,
		IdentityKey:     priv,
		IdentityPub:     pub,
		TestExecutor:    executor,
		ConfigHandler:   handler,
		ExecutedTests:   make([]*controlplane.TestResult, 0),
		AppliedConfigs:  make([]string, 0),
		Logger:          logger,
	}
}

// TestOperatorSimulator represents the crisis operator
type TestOperatorSimulator struct {
	OperatorID  string
	PrivateKey  ed25519.PrivateKey
	PublicKey   ed25519.PublicKey
	IssuedPlans []*controlplane.TestPlan
	Reports     map[string][]*controlplane.TestPlanReport
	Logger      *zap.Logger
}

// NewTestOperatorSimulator creates a simulated operator
func NewTestOperatorSimulator(operatorID string) *TestOperatorSimulator {
	logger, _ := zap.NewDevelopment()
	pub, priv, _ := ed25519.GenerateKey(nil)

	return &TestOperatorSimulator{
		OperatorID:  operatorID,
		PrivateKey:  priv,
		PublicKey:   pub,
		IssuedPlans: make([]*controlplane.TestPlan, 0),
		Reports:     make(map[string][]*controlplane.TestPlanReport),
		Logger:      logger,
	}
}

// TestE2E_CleanRun validates the complete decision loop with no faults
// This is the HAPPY PATH - everything works as designed
func TestE2E_CleanRun(t *testing.T) {
	t.Log("=== PHASE 7 E2E TEST: CLEAN RUN ===")

	// Setup: Create operator and nodes
	operator := NewTestOperatorSimulator("operator@example.com")

	clientNode := NewTestNodeSimulator("client-001", node.NodeRoleClient, "IR", node.PlatformDesktop)
	relayNode := NewTestNodeSimulator("relay-001", node.NodeRoleRelay, "US", node.PlatformServer)
	exitNode := NewTestNodeSimulator("exit-001", node.NodeRoleExit, "DE", node.PlatformServer)

	nodes := []*TestNodeSimulator{clientNode, relayNode, exitNode}

	t.Log("Step 1: Operator issues signed TestPlan")

	// Operator creates TestPlan targeting CLIENT nodes in IR
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	testPlan := controlplane.NewTestPlan("plan-e2e-clean", operator.PublicKey, now, expires)
	testPlan.TargetRoles = []string{"client"}
	testPlan.TargetRegions = []string{"IR"}
	testPlan.AllowedTests = []string{
		"TEST_EXIT_PROBE_HTTPS",
		"TEST_PATH_HEALTH",
	}
	testPlan.MaxConcurrentTests = 1
	testPlan.MaxBandwidthKBps = 500
	testPlan.MaxDurationSeconds = 60

	// Operator signs TestPlan
	err := controlplane.SignTestPlan(testPlan, operator.PrivateKey)
	require.NoError(t, err, "Operator must sign TestPlan")

	operator.IssuedPlans = append(operator.IssuedPlans, testPlan)
	t.Logf("✓ TestPlan signed: %s", testPlan.PlanID)

	// Step 2: Nodes receive and execute TestPlan
	t.Log("Step 2: Nodes execute TestPlan (bounded)")

	for _, n := range nodes {
		err := n.TestExecutor.ExecuteTestPlan(testPlan, operator.PublicKey)
		if err != nil {
			t.Logf("  Node %s: %v", n.NodeID, err)
		}
	}

	// Wait for test execution (async)
	time.Sleep(500 * time.Millisecond)

	// Only CLIENT node in IR should have executed
	clientActivePlans := clientNode.TestExecutor.GetActivePlans()
	t.Logf("✓ Client node active plans: %d", len(clientActivePlans))

	relayActivePlans := relayNode.TestExecutor.GetActivePlans()
	assert.Empty(t, relayActivePlans, "Relay node should not execute (wrong role)")

	exitActivePlans := exitNode.TestExecutor.GetActivePlans()
	assert.Empty(t, exitActivePlans, "Exit node should not execute (wrong role)")

	// Step 3: Simulate report collection (in real system, this would be via gossip/DTN)
	t.Log("Step 3: Operator collects signed reports")

	// In real system, operator would decrypt and verify reports
	// For this test, we simulate successful test execution
	mockReport := &controlplane.TestPlanReport{
		PlanID:   testPlan.PlanID,
		ReportID: "report-client-001",
		NodeID:   clientNode.NodeID,
		Role:     string(clientNode.Role),
		Region:   clientNode.Region,
		StartTime: now,
		EndTime:   now.Add(10 * time.Second),
		Results: []controlplane.TestResult{
			{
				TestID:        "TEST_EXIT_PROBE_HTTPS",
				StartTime:     now,
				EndTime:       now.Add(5 * time.Second),
				DurationMs:    5000,
				Success:       false,
				Error:         "TLS handshake failed",
				BytesSent:     1024,
				BytesReceived: 512,
				AvgRTTMs:      250,
				PacketLoss:    0.15,
			},
			{
				TestID:     "TEST_PATH_HEALTH",
				StartTime:  now.Add(5 * time.Second),
				EndTime:    now.Add(10 * time.Second),
				DurationMs: 5000,
				Success:    true,
				AvgRTTMs:   45,
				PacketLoss: 0.01,
			},
		},
	}

	// Node signs report
	err = controlplane.SignTestPlanReport(mockReport, clientNode.IdentityKey)
	require.NoError(t, err)

	// Operator verifies report signature
	err = controlplane.VerifyTestPlanReport(mockReport, clientNode.IdentityPub)
	require.NoError(t, err, "Report signature must be valid")

	operator.Reports[testPlan.PlanID] = []*controlplane.TestPlanReport{mockReport}
	t.Logf("✓ Report collected and verified from %s", clientNode.NodeID)

	// Step 4: Operator analyzes results and makes decision
	t.Log("Step 4: Operator analyzes results and issues AppliedConfig")

	// Operator sees: 50% test failure, high RTT in IR → Enable DTN
	appliedConfig := controlplane.NewAppliedConfig("config-e2e-clean", now, now.Add(24*time.Hour))
	appliedConfig.DerivedFrom = controlplane.DerivedFrom{
		TestPlanID:       testPlan.PlanID,
		TestResultHashes: []string{"report-client-001-hash"},
	}
	appliedConfig.TargetSelector.Roles = []string{"client"}
	appliedConfig.TargetSelector.Regions = []string{"IR"}
	appliedConfig.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionEnableDTN,
			Parameters: map[string]interface{}{
				"queue_size_mb": 20,
			},
		},
		{
			Action: controlplane.ActionAdjustChunkSize,
			Parameters: map[string]interface{}{
				"size_kb": 8,
			},
		},
	}
	appliedConfig.SafetyCaps = controlplane.SafetyCaps{
		MaxBandwidthMbps:    50,
		MaxConcurrentFlows:  25,
		MaxTestActivityRate: 10,
	}
	appliedConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        operator.OperatorID,
		DecisionRationale: "Test results show 50% HTTPS failure in IR. Enable DTN and reduce chunk size for survivability.",
		LegalReference:    "Incident-E2E-001",
	}

	// Operator signs AppliedConfig
	err = controlplane.SignAppliedConfig(appliedConfig, operator.PrivateKey)
	require.NoError(t, err, "Operator must sign AppliedConfig")

	t.Logf("✓ AppliedConfig signed: %s", appliedConfig.AppliedConfigID)

	// Step 5: Nodes receive and apply config
	t.Log("Step 5: Nodes apply AppliedConfig (bounded)")

	for _, n := range nodes {
		result, err := n.ConfigHandler.ApplyConfig(appliedConfig, operator.PublicKey)
		if err != nil {
			t.Logf("  Node %s: %v", n.NodeID, err)
			continue
		}
		if result == nil {
			t.Logf("  Node %s: not targeted", n.NodeID)
			continue
		}

		t.Logf("  Node %s: applied %d actions, rejected %d",
			n.NodeID, len(result.ActionsApplied), len(result.ActionsRejected))

		if len(result.ActionsApplied) > 0 {
			n.AppliedConfigs = append(n.AppliedConfigs, appliedConfig.AppliedConfigID)
		}
	}

	// Verify: Only CLIENT node in IR applied config
	assert.Contains(t, clientNode.AppliedConfigs, appliedConfig.AppliedConfigID, "Client node should apply config")
	assert.Empty(t, relayNode.AppliedConfigs, "Relay node should not apply (wrong role)")
	assert.Empty(t, exitNode.AppliedConfigs, "Exit node should not apply (wrong role)")

	// Step 6: Verify explainability
	t.Log("Step 6: Verify audit trail and explainability")

	activeConfig, exists := clientNode.ConfigHandler.GetActiveConfig(appliedConfig.AppliedConfigID)
	require.True(t, exists, "Config should be active")

	explanation := clientNode.ConfigHandler.ExplainBehavior(appliedConfig.AppliedConfigID)
	assert.Contains(t, explanation, "50% HTTPS failure", "Explanation should reference evidence")
	assert.Contains(t, explanation, operator.OperatorID, "Explanation should reference operator")
	assert.Contains(t, explanation, testPlan.PlanID, "Explanation should reference test plan")

	t.Logf("✓ Explanation available:\n%s", explanation)

	// Verify provenance chain
	assert.Equal(t, testPlan.PlanID, activeConfig.Config.DerivedFrom.TestPlanID)
	assert.Equal(t, operator.OperatorID, activeConfig.Config.OperatorMeta.OperatorID)

	t.Log("=== E2E CLEAN RUN: SUCCESS ===")
}

// TestE2E_FailureCase validates graceful degradation with injected faults
func TestE2E_FailureCase(t *testing.T) {
	t.Log("=== PHASE 7 E2E TEST: FAILURE CASE ===")

	operator := NewTestOperatorSimulator("operator@example.com")
	clientNode := NewTestNodeSimulator("client-002", node.NodeRoleClient, "IR", node.PlatformMobile)

	t.Log("Scenario: Operator signs config, but it exceeds platform limits")

	now := time.Now()
	expires := now.Add(1 * time.Hour)

	// Step 1: Create TestPlan (normal)
	testPlan := controlplane.NewTestPlan("plan-e2e-fail", operator.PublicKey, now, expires)
	testPlan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTPS"}
	err := controlplane.SignTestPlan(testPlan, operator.PrivateKey)
	require.NoError(t, err)

	// Step 2: Create AppliedConfig that will fail (exceeds mobile platform cap)
	appliedConfig := controlplane.NewAppliedConfig("config-e2e-fail", now, now.Add(24*time.Hour))
	appliedConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: testPlan.PlanID}
	appliedConfig.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionAdjustBandwidthCap,
			Parameters: map[string]interface{}{
				"bandwidth_mbps": 100, // Mobile cap is 5 Mbps
			},
		},
	}
	appliedConfig.SafetyCaps = controlplane.SafetyCaps{
		MaxBandwidthMbps:    100,
		MaxConcurrentFlows:  50,
		MaxTestActivityRate: 10,
	}
	appliedConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        operator.OperatorID,
		DecisionRationale: "Attempting to raise bandwidth beyond platform cap",
	}

	err = controlplane.SignAppliedConfig(appliedConfig, operator.PrivateKey)
	require.NoError(t, err)

	t.Log("✓ Config signed (but will fail due to platform limits)")

	// Step 3: Node applies config (should reject action)
	result, err := clientNode.ConfigHandler.ApplyConfig(appliedConfig, operator.PublicKey)
	require.NoError(t, err, "Application should not error, but actions should be rejected")
	require.NotNil(t, result)

	// Verify: Action rejected due to platform limit
	assert.Empty(t, result.ActionsApplied, "No actions should succeed")
	assert.Len(t, result.ActionsRejected, 1, "Bandwidth action should be rejected")
	assert.Contains(t, result.ActionsRejected[0].RejectReason, "exceeds platform cap")

	t.Logf("✓ Action rejected: %s", result.ActionsRejected[0].RejectReason)

	// Verify: No silent failure - rejection is logged and reported
	assert.Equal(t, appliedConfig.AppliedConfigID, result.ConfigID)
	assert.Equal(t, clientNode.NodeID, result.NodeID)

	t.Log("=== E2E FAILURE CASE: GRACEFUL DEGRADATION SUCCESS ===")
}

// TestE2E_ExpirAndRollback validates time-based expiration and explicit rollback
func TestE2E_ExpirationAndRollback(t *testing.T) {
	t.Log("=== PHASE 7 E2E TEST: EXPIRATION AND ROLLBACK ===")

	operator := NewTestOperatorSimulator("operator@example.com")
	clientNode := NewTestNodeSimulator("client-003", node.NodeRoleClient, "IR", node.PlatformDesktop)

	// Scenario A: Config expires automatically
	t.Log("Scenario A: Config auto-expires")

	now := time.Now()
	shortExpiry := now.Add(200 * time.Millisecond) // Very short expiration

	// Create short-lived config
	shortConfig := controlplane.NewAppliedConfig("config-short", now, shortExpiry)
	shortConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-expiry"}
	shortConfig.ConfigActions = []controlplane.ConfigAction{
		{Action: controlplane.ActionEnableDTN},
	}
	shortConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        operator.OperatorID,
		DecisionRationale: "Short-term DTN enablement for testing expiration",
	}

	err := controlplane.SignAppliedConfig(shortConfig, operator.PrivateKey)
	require.NoError(t, err)

	// Apply config
	result, err := clientNode.ConfigHandler.ApplyConfig(shortConfig, operator.PublicKey)
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Len(t, result.ActionsApplied, 1)

	// Verify config is active
	_, exists := clientNode.ConfigHandler.GetActiveConfig(shortConfig.AppliedConfigID)
	assert.True(t, exists, "Config should be active immediately")

	t.Log("✓ Config applied and active")

	// Wait for expiration
	time.Sleep(300 * time.Millisecond)

	// Verify config is no longer active
	_, exists = clientNode.ConfigHandler.GetActiveConfig(shortConfig.AppliedConfigID)
	assert.False(t, exists, "Config should be expired and removed")

	t.Log("✓ Config auto-expired")

	// Scenario B: Explicit rollback
	t.Log("Scenario B: Explicit rollback by operator")

	// Apply a config
	longConfig := controlplane.NewAppliedConfig("config-long", now, now.Add(24*time.Hour))
	longConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-rollback"}
	longConfig.ConfigActions = []controlplane.ConfigAction{
		{Action: controlplane.ActionEnableDTN},
	}
	longConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        operator.OperatorID,
		DecisionRationale: "Long-term DTN enablement (to be rolled back)",
	}

	err = controlplane.SignAppliedConfig(longConfig, operator.PrivateKey)
	require.NoError(t, err)

	result, err = clientNode.ConfigHandler.ApplyConfig(longConfig, operator.PublicKey)
	require.NoError(t, err)
	require.NotNil(t, result)

	t.Log("✓ Config applied")

	// Operator issues rollback config
	rollbackConfig := controlplane.NewAppliedConfig("config-rollback", now, now.Add(1*time.Hour))
	rollbackConfig.DerivedFrom = controlplane.DerivedFrom{
		TestPlanID:       "plan-rollback",
		TestResultHashes: []string{"rollback-decision"},
	}
	rollbackConfig.ConfigActions = []controlplane.ConfigAction{
		{Action: controlplane.ActionDisableDTN}, // Reverse previous action
	}
	rollbackConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        operator.OperatorID,
		DecisionRationale: "Rolling back config-long: excessive DTN queue growth observed",
	}

	err = controlplane.SignAppliedConfig(rollbackConfig, operator.PrivateKey)
	require.NoError(t, err)

	result, err = clientNode.ConfigHandler.ApplyConfig(rollbackConfig, operator.PublicKey)
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Len(t, result.ActionsApplied, 1)
	assert.Equal(t, controlplane.ActionDisableDTN, result.ActionsApplied[0].Action)

	t.Log("✓ Rollback config applied (DTN disabled)")

	// Verify both configs are tracked
	activeConfigs := clientNode.ConfigHandler.ListActiveConfigs()
	assert.GreaterOrEqual(t, len(activeConfigs), 2, "Both configs should be in history")

	t.Log("=== E2E EXPIRATION AND ROLLBACK: SUCCESS ===")
}

// TestE2E_SignatureVerification validates signature enforcement throughout the loop
func TestE2E_SignatureVerification(t *testing.T) {
	t.Log("=== PHASE 7 E2E TEST: SIGNATURE VERIFICATION ===")

	operator := NewTestOperatorSimulator("operator@example.com")
	maliciousOperator := NewTestOperatorSimulator("malicious@example.com")
	clientNode := NewTestNodeSimulator("client-004", node.NodeRoleClient, "IR", node.PlatformDesktop)

	now := time.Now()
	expires := now.Add(1 * time.Hour)

	// Scenario: Malicious operator tries to issue config
	t.Log("Scenario: Unsigned or wrongly-signed config is rejected")

	// Create valid config structure but sign with wrong key
	maliciousConfig := controlplane.NewAppliedConfig("config-malicious", now, expires)
	maliciousConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-fake"}
	maliciousConfig.ConfigActions = []controlplane.ConfigAction{
		{Action: controlplane.ActionEnableDTN},
	}
	maliciousConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        maliciousOperator.OperatorID,
		DecisionRationale: "Malicious attempt",
	}

	// Sign with malicious key
	err := controlplane.SignAppliedConfig(maliciousConfig, maliciousOperator.PrivateKey)
	require.NoError(t, err)

	// Node tries to apply with legitimate operator key (should fail)
	_, err = clientNode.ConfigHandler.ApplyConfig(maliciousConfig, operator.PublicKey)
	assert.Error(t, err, "Config with wrong signature must be rejected")
	assert.Contains(t, err.Error(), "signature verification failed")

	t.Log("✓ Malicious config rejected (signature mismatch)")

	// Verify no config was applied
	_, exists := clientNode.ConfigHandler.GetActiveConfig(maliciousConfig.AppliedConfigID)
	assert.False(t, exists, "Malicious config should not be active")

	t.Log("=== E2E SIGNATURE VERIFICATION: SUCCESS ===")
}

// TestE2E_PartialApplication validates partial application with mixed success/failure
func TestE2E_PartialApplication(t *testing.T) {
	t.Log("=== PHASE 7 E2E TEST: PARTIAL APPLICATION ===")

	operator := NewTestOperatorSimulator("operator@example.com")
	clientNode := NewTestNodeSimulator("client-005", node.NodeRoleClient, "IR", node.PlatformMobile)

	now := time.Now()
	expires := now.Add(1 * time.Hour)

	// Create config with mixed valid/invalid actions
	mixedConfig := controlplane.NewAppliedConfig("config-mixed", now, expires)
	mixedConfig.DerivedFrom = controlplane.DerivedFrom{TestPlanID: "plan-mixed"}
	mixedConfig.ConfigActions = []controlplane.ConfigAction{
		{
			Action: controlplane.ActionAdjustChunkSize, // Valid
			Parameters: map[string]interface{}{
				"size_kb": 8,
			},
		},
		{
			Action: controlplane.ActionAdjustBandwidthCap, // Invalid (exceeds mobile cap)
			Parameters: map[string]interface{}{
				"bandwidth_mbps": 100,
			},
		},
		{
			Action: controlplane.ActionAdjustProbeBudget, // Valid
			Parameters: map[string]interface{}{
				"probes_per_hour": 5,
			},
		},
	}
	mixedConfig.SafetyCaps = controlplane.SafetyCaps{
		MaxBandwidthMbps:    100,
		MaxConcurrentFlows:  50,
		MaxTestActivityRate: 10,
	}
	mixedConfig.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        operator.OperatorID,
		DecisionRationale: "Mixed actions for partial application test",
	}

	err := controlplane.SignAppliedConfig(mixedConfig, operator.PrivateKey)
	require.NoError(t, err)

	// Apply config
	result, err := clientNode.ConfigHandler.ApplyConfig(mixedConfig, operator.PublicKey)
	require.NoError(t, err)
	require.NotNil(t, result)

	// Verify partial application
	assert.Len(t, result.ActionsApplied, 2, "2 actions should succeed")
	assert.Len(t, result.ActionsRejected, 1, "1 action should fail")

	// Verify specific actions
	appliedActions := make(map[string]bool)
	for _, action := range result.ActionsApplied {
		appliedActions[action.Action] = true
	}
	assert.True(t, appliedActions[controlplane.ActionAdjustChunkSize])
	assert.True(t, appliedActions[controlplane.ActionAdjustProbeBudget])

	rejectedActions := make(map[string]bool)
	for _, action := range result.ActionsRejected {
		rejectedActions[action.Action] = true
	}
	assert.True(t, rejectedActions[controlplane.ActionAdjustBandwidthCap])

	t.Log("✓ Partial application succeeded: 2 applied, 1 rejected")
	t.Logf("  Rejection reason: %s", result.ActionsRejected[0].RejectReason)

	t.Log("=== E2E PARTIAL APPLICATION: SUCCESS ===")
}
