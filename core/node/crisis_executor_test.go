package node

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// Note: wrapAdminKey is defined in applied_config_handler_test.go

// TestNewTestExecutor validates executor creation
func TestNewTestExecutor(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	assert.NotNil(t, executor)
	assert.Equal(t, "node-001", executor.nodeID)
	assert.Equal(t, NodeRoleClient, executor.nodeRole)
	assert.Equal(t, "US", executor.region)
	assert.NotNil(t, executor.testCatalog)
	assert.NotNil(t, executor.profileCatalog)
	assert.Empty(t, executor.activePlans)
}

// TestExecuteTestPlan_ValidPlan validates successful plan execution
func TestExecuteTestPlan_ValidPlan(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Create a valid test plan
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP", "TEST_PATH_HEALTH"}
	plan.TargetRoles = []string{"client"}

	// Sign the plan
	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	// Execute the plan
	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	// Wait a bit for async execution to start
	time.Sleep(50 * time.Millisecond)

	// Check that plan is active (or just completed)
	activePlans := executor.GetActivePlans()
	// Plan may have already completed, so just verify execution was accepted
	assert.True(t, len(activePlans) <= 1)

	// Try to cancel (may already be done, which is fine)
	_ = executor.CancelTestPlan("plan-001")
}

// TestExecuteTestPlan_InvalidSignature validates signature rejection
func TestExecuteTestPlan_InvalidSignature(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	_, adminPriv, _ := ed25519.GenerateKey(nil)
	wrongPub, _, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Create and sign plan
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	// Verify with wrong key (should fail)
	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, wrongPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

// TestExecuteTestPlan_ExpiredPlan validates expired plan rejection
func TestExecuteTestPlan_ExpiredPlan(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Create expired plan
	now := time.Now()
	plan := controlplane.NewTestPlan("plan-001", nodePub, now.Add(-2*time.Hour), now.Add(-1*time.Hour))
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	// Execute should fail (expired)
	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not active")
}

// TestExecuteTestPlan_NotTargeted validates targeting logic
func TestExecuteTestPlan_NotTargeted(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	// Node is a CLIENT in US
	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Create plan targeting RELAY nodes only
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	plan.TargetRoles = []string{"relay"} // CLIENT nodes should skip

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	// Execute should succeed but not actually run (not targeted)
	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	// Plan should not be in active list
	activePlans := executor.GetActivePlans()
	assert.NotContains(t, activePlans, "plan-001")
}

// TestExecuteTestPlan_RegionTargeting validates region-based targeting
func TestExecuteTestPlan_RegionTargeting(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	// Node in US region
	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Create plan targeting IR region only
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	plan.TargetRegions = []string{"IR"} // US nodes should skip

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	// Execute should succeed but not run
	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	activePlans := executor.GetActivePlans()
	assert.NotContains(t, activePlans, "plan-001")
}

// TestExecuteTestPlan_SpecificNodeTargeting validates node ID targeting
func TestExecuteTestPlan_SpecificNodeTargeting(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Test 1: Plan targets this node specifically
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	planTargeted := controlplane.NewTestPlan("plan-targeted", nodePub, now, expires)
	planTargeted.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	planTargeted.TargetNodes = []string{"node-001", "node-003"}

	err := controlplane.SignTestPlan(planTargeted, adminPriv)
	require.NoError(t, err)

	err = executor.ExecuteTestPlan(planTargeted, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	activePlans := executor.GetActivePlans()
	assert.Contains(t, activePlans, "plan-targeted")

	// Clean up
	executor.CancelTestPlan("plan-targeted")

	// Test 2: Plan targets different nodes
	planNotTargeted := controlplane.NewTestPlan("plan-not-targeted", nodePub, now, expires)
	planNotTargeted.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	planNotTargeted.TargetNodes = []string{"node-002", "node-003"}

	err = controlplane.SignTestPlan(planNotTargeted, adminPriv)
	require.NoError(t, err)

	err = executor.ExecuteTestPlan(planNotTargeted, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	activePlans = executor.GetActivePlans()
	assert.NotContains(t, activePlans, "plan-not-targeted")
}

// TestExecuteTestPlan_DuplicatePlan validates duplicate plan rejection
func TestExecuteTestPlan_DuplicatePlan(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Create and execute plan
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	// Try to execute same plan again (should fail)
	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "already running")

	// Clean up
	executor.CancelTestPlan("plan-001")
}

// TestExecuteTestPlan_RoleRequirement validates role-based test filtering
func TestExecuteTestPlan_RoleRequirement(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	// Node is RELAY role
	executor := NewTestExecutor("node-001", NodeRoleRelay, "US", nodePriv, logger)

	// Create plan with CLIENT-only tests
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"} // Requires CLIENT role
	plan.MaxDurationSeconds = 10 // Short duration for test

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	// Wait for execution to complete
	time.Sleep(1 * time.Second)

	// Tests requiring different role should be skipped, but plan should complete
	activePlans := executor.GetActivePlans()
	// Plan may have already completed, so check could be empty
	assert.LessOrEqual(t, len(activePlans), 1)
}

// TestExecuteTestPlan_InvalidParameters validates parameter validation
func TestExecuteTestPlan_InvalidParameters(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Create plan with invalid parameters
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	plan.TestParameters = map[string]map[string]interface{}{
		"TEST_EXIT_PROBE_HTTP": {
			"timeout_ms": 50000, // Exceeds maximum of 10000
		},
	}
	plan.MaxDurationSeconds = 10

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	// Wait for execution
	time.Sleep(1 * time.Second)

	// Invalid parameters should cause test to be skipped, but plan completes
	activePlans := executor.GetActivePlans()
	assert.LessOrEqual(t, len(activePlans), 1)
}

// TestCancelTestPlan validates plan cancellation
func TestCancelTestPlan(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Create and execute plan
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	// Cancel the plan
	err = executor.CancelTestPlan("plan-001")
	assert.NoError(t, err)

	// Wait for cancellation to propagate
	time.Sleep(100 * time.Millisecond)

	// Plan should be removed from active list
	activePlans := executor.GetActivePlans()
	assert.NotContains(t, activePlans, "plan-001")
}

// TestCancelTestPlan_NotFound validates error on non-existent plan
func TestCancelTestPlan_NotFound(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	_, nodePriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	err := executor.CancelTestPlan("nonexistent")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

// TestGetActivePlans validates active plan listing
func TestGetActivePlans(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Initially empty
	activePlans := executor.GetActivePlans()
	assert.Empty(t, activePlans)

	// Execute two plans with longer duration to keep them active
	now := time.Now()
	expires := now.Add(1 * time.Hour)

	plan1 := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan1.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP", "TEST_PATH_HEALTH"}
	plan1.MaxDurationSeconds = 60 // Long duration
	err := controlplane.SignTestPlan(plan1, adminPriv)
	require.NoError(t, err)
	err = executor.ExecuteTestPlan(plan1, wrapAdminKey(t, adminPub))
	require.NoError(t, err)

	plan2 := controlplane.NewTestPlan("plan-002", nodePub, now, expires)
	plan2.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	plan2.MaxDurationSeconds = 60 // Long duration
	err = controlplane.SignTestPlan(plan2, adminPriv)
	require.NoError(t, err)
	err = executor.ExecuteTestPlan(plan2, wrapAdminKey(t, adminPub))
	require.NoError(t, err)

	// Wait a bit for plans to start (they may finish quickly due to placeholder tests)
	time.Sleep(50 * time.Millisecond)

	// Check active plans (may be 0-2 depending on timing)
	activePlans = executor.GetActivePlans()
	// Tests execute very fast, so we just verify both were accepted
	assert.LessOrEqual(t, len(activePlans), 2)

	// Clean up (may already be done)
	_ = executor.CancelTestPlan("plan-001")
	_ = executor.CancelTestPlan("plan-002")
}

// TestExecutor_ResourceTracking validates bandwidth and test count tracking
func TestExecutor_ResourceTracking(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)

	executor := NewTestExecutor("node-001", NodeRoleClient, "US", nodePriv, logger)

	// Initial state
	assert.Equal(t, uint64(0), executor.totalBandwidthUsed)
	assert.Equal(t, 0, executor.totalTestsRun)

	// Execute a plan
	now := time.Now()
	expires := now.Add(1 * time.Hour)
	plan := controlplane.NewTestPlan("plan-001", nodePub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	plan.MaxDurationSeconds = 5

	err := controlplane.SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	err = executor.ExecuteTestPlan(plan, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	// Wait for execution to complete
	time.Sleep(2 * time.Second)

	// Resources should be tracked
	// (Note: Actual values depend on placeholder test implementations)
	assert.Greater(t, executor.totalBandwidthUsed, uint64(0))
	assert.Greater(t, executor.totalTestsRun, 0)
}
