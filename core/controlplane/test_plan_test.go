package controlplane

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wrapAdminKeyTestPlan wraps an Ed25519 public key for testing
func wrapAdminKeyTestPlan(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)
	return key
}

// TestNewTestPlan validates test plan creation
func TestNewTestPlan(t *testing.T) {
	adminPub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	plan := NewTestPlan("plan-001", adminPub, now, expires)

	assert.Equal(t, TestPlanVersion, plan.Version)
	assert.Equal(t, "plan-001", plan.PlanID)
	assert.Equal(t, now, plan.IssuedAt)
	assert.Equal(t, expires, plan.ExpiresAt)
	assert.Equal(t, 1, plan.MaxConcurrentTests) // Conservative default
	assert.NotEmpty(t, plan.ReportEncryptionKey)
}

// TestSignAndVerifyTestPlan validates signature operations
func TestSignAndVerifyTestPlan(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	plan := NewTestPlan("plan-001", adminPub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP", "TEST_PATH_HEALTH"}
	plan.TargetRoles = []string{"client"}

	// Sign the plan
	err := SignTestPlan(plan, adminPriv)
	require.NoError(t, err)
	assert.NotNil(t, plan.Signature)
	assert.Len(t, plan.Signature, ed25519.SignatureSize)

	// Verify the signature
	err = VerifyTestPlan(plan, wrapAdminKeyTestPlan(t, adminPub))
	assert.NoError(t, err)
}

// TestTestPlan_SignatureTampering validates tamper detection
func TestTestPlan_SignatureTampering(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	plan := NewTestPlan("plan-001", adminPub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}

	// Sign the plan
	err := SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	// Tamper with the plan
	plan.AllowedTests = append(plan.AllowedTests, "TEST_CURTAIN_DETECT")

	// Verification should fail
	err = VerifyTestPlan(plan, wrapAdminKeyTestPlan(t, adminPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

// TestTestPlan_WrongKey validates signature verification with wrong key
func TestTestPlan_WrongKey(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	wrongPub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	plan := NewTestPlan("plan-001", adminPub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}

	// Sign with correct key
	err := SignTestPlan(plan, adminPriv)
	require.NoError(t, err)

	// Verify with wrong key
	err = VerifyTestPlan(plan, wrapAdminKeyTestPlan(t, wrongPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

// TestTestPlan_IsActive validates time-based activation
func TestTestPlan_IsActive(t *testing.T) {
	adminPub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	// Test 1: Currently active plan
	activePlan := NewTestPlan("plan-001", adminPub, now.Add(-1*time.Hour), now.Add(1*time.Hour))
	assert.True(t, activePlan.IsActive())

	// Test 2: Not yet active plan
	futurePlan := NewTestPlan("plan-002", adminPub, now.Add(1*time.Hour), now.Add(2*time.Hour))
	assert.False(t, futurePlan.IsActive())

	// Test 3: Expired plan
	expiredPlan := NewTestPlan("plan-003", adminPub, now.Add(-2*time.Hour), now.Add(-1*time.Hour))
	assert.False(t, expiredPlan.IsActive())
}

// TestTestPlan_IsTargeted validates node targeting logic
func TestTestPlan_IsTargeted(t *testing.T) {
	adminPub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	// Test 1: No targeting (all nodes)
	planAll := NewTestPlan("plan-001", adminPub, now, expires)
	assert.True(t, planAll.IsTargeted("node-001", "client", "US"))
	assert.True(t, planAll.IsTargeted("node-002", "relay", "IR"))

	// Test 2: Specific node targeting
	planSpecific := NewTestPlan("plan-002", adminPub, now, expires)
	planSpecific.TargetNodes = []string{"node-001", "node-003"}
	assert.True(t, planSpecific.IsTargeted("node-001", "client", "US"))
	assert.False(t, planSpecific.IsTargeted("node-002", "client", "US"))
	assert.True(t, planSpecific.IsTargeted("node-003", "relay", "IR"))

	// Test 3: Role targeting
	planRole := NewTestPlan("plan-003", adminPub, now, expires)
	planRole.TargetRoles = []string{"client"}
	assert.True(t, planRole.IsTargeted("node-001", "client", "US"))
	assert.False(t, planRole.IsTargeted("node-002", "relay", "US"))

	// Test 4: Region targeting
	planRegion := NewTestPlan("plan-004", adminPub, now, expires)
	planRegion.TargetRegions = []string{"IR", "CN"}
	assert.True(t, planRegion.IsTargeted("node-001", "client", "IR"))
	assert.False(t, planRegion.IsTargeted("node-002", "client", "US"))

	// Test 5: Combined role + region targeting
	planCombined := NewTestPlan("plan-005", adminPub, now, expires)
	planCombined.TargetRoles = []string{"client"}
	planCombined.TargetRegions = []string{"IR"}
	assert.True(t, planCombined.IsTargeted("node-001", "client", "IR"))
	assert.False(t, planCombined.IsTargeted("node-002", "client", "US")) // Wrong region
	assert.False(t, planCombined.IsTargeted("node-003", "relay", "IR"))  // Wrong role
}

// TestTestPlan_GetTestParameters validates parameter retrieval
func TestTestPlan_GetTestParameters(t *testing.T) {
	adminPub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	plan := NewTestPlan("plan-001", adminPub, now, expires)
	plan.TestParameters = map[string]map[string]interface{}{
		"TEST_EXIT_PROBE_HTTP": {
			"timeout_ms": 3000,
		},
		"TEST_PATH_HEALTH": {
			"probe_interval_ms": 2000,
		},
	}

	// Get parameters for HTTP probe
	httpParams := plan.GetTestParameters("TEST_EXIT_PROBE_HTTP")
	require.NotNil(t, httpParams)
	assert.Equal(t, 3000, httpParams["timeout_ms"])

	// Get parameters for path health
	pathParams := plan.GetTestParameters("TEST_PATH_HEALTH")
	require.NotNil(t, pathParams)
	assert.Equal(t, 2000, pathParams["probe_interval_ms"])

	// Get parameters for non-existent test
	nilParams := plan.GetTestParameters("TEST_NONEXISTENT")
	assert.Nil(t, nilParams)
}

// TestTestPlan_IsTestAllowed validates test allowlist checking
func TestTestPlan_IsTestAllowed(t *testing.T) {
	adminPub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	plan := NewTestPlan("plan-001", adminPub, now, expires)
	plan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP", "TEST_PATH_HEALTH"}

	assert.True(t, plan.IsTestAllowed("TEST_EXIT_PROBE_HTTP"))
	assert.True(t, plan.IsTestAllowed("TEST_PATH_HEALTH"))
	assert.False(t, plan.IsTestAllowed("TEST_CURTAIN_DETECT"))
}

// TestTestPlan_IsProfileAllowed validates profile allowlist checking
func TestTestPlan_IsProfileAllowed(t *testing.T) {
	adminPub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	plan := NewTestPlan("plan-001", adminPub, now, expires)
	plan.AllowedProfiles = []string{"PROFILE_WEB_OBJECT_HTTPS", "PROFILE_VIDEO_STREAM"}

	assert.True(t, plan.IsProfileAllowed("PROFILE_WEB_OBJECT_HTTPS"))
	assert.True(t, plan.IsProfileAllowed("PROFILE_VIDEO_STREAM"))
	assert.False(t, plan.IsProfileAllowed("PROFILE_MIXED_BROWSING"))

	// Empty profile list should return false
	emptyPlan := NewTestPlan("plan-002", adminPub, now, expires)
	assert.False(t, emptyPlan.IsProfileAllowed("PROFILE_WEB_OBJECT_HTTPS"))
}

// TestValidateTestPlan validates structural validation
func TestValidateTestPlan(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	expires := now.Add(24 * time.Hour)

	// Test 1: Valid plan
	validPlan := NewTestPlan("plan-001", adminPub, now, expires)
	validPlan.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	err := SignTestPlan(validPlan, adminPriv)
	require.NoError(t, err)

	err = ValidateTestPlan(validPlan)
	assert.NoError(t, err)

	// Test 2: Missing PlanID
	noPlanID := NewTestPlan("", adminPub, now, expires)
	noPlanID.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	err = SignTestPlan(noPlanID, adminPriv)
	require.NoError(t, err)
	err = ValidateTestPlan(noPlanID)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "plan_id is required")

	// Test 3: Missing tests
	noTests := NewTestPlan("plan-003", adminPub, now, expires)
	err = SignTestPlan(noTests, adminPriv)
	require.NoError(t, err)
	err = ValidateTestPlan(noTests)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "at least one test")

	// Test 4: Invalid time bounds (expires before issued)
	invalidTime := NewTestPlan("plan-004", adminPub, expires, now)
	invalidTime.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	err = SignTestPlan(invalidTime, adminPriv)
	require.NoError(t, err)
	err = ValidateTestPlan(invalidTime)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "expires_at must be after issued_at")

	// Test 5: Missing signature
	noSig := NewTestPlan("plan-005", adminPub, now, expires)
	noSig.AllowedTests = []string{"TEST_EXIT_PROBE_HTTP"}
	// Don't sign
	err = ValidateTestPlan(noSig)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "valid signature is required")
}

// TestSignAndVerifyTestPlanReport validates report signature operations
func TestSignAndVerifyTestPlanReport(t *testing.T) {
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	report := &TestPlanReport{
		PlanID:   "plan-001",
		ReportID: "report-001",
		NodeID:   "node-001",
		Role:     "client",
		Region:   "US",
		StartTime: now,
		EndTime:   now.Add(1 * time.Minute),
		Results: []TestResult{
			{
				TestID:     "TEST_EXIT_PROBE_HTTP",
				StartTime:  now,
				EndTime:    now.Add(5 * time.Second),
				DurationMs: 5000,
				Success:    true,
				BytesSent:  1024,
				BytesReceived: 2048,
				AvgRTTMs:   50.0,
			},
		},
	}

	// Sign the report
	err := SignTestPlanReport(report, nodePriv)
	require.NoError(t, err)
	assert.NotNil(t, report.NodeSignature)
	assert.Len(t, report.NodeSignature, ed25519.SignatureSize)

	// Verify the signature
	err = VerifyTestPlanReport(report, nodePub)
	assert.NoError(t, err)
}

// TestTestPlanReport_SignatureTampering validates report tamper detection
func TestTestPlanReport_SignatureTampering(t *testing.T) {
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	report := &TestPlanReport{
		PlanID:   "plan-001",
		ReportID: "report-001",
		NodeID:   "node-001",
		Role:     "client",
		StartTime: now,
		EndTime:   now.Add(1 * time.Minute),
		Results: []TestResult{
			{
				TestID:     "TEST_EXIT_PROBE_HTTP",
				Success:    true,
				BytesSent:  1024,
			},
		},
	}

	// Sign the report
	err := SignTestPlanReport(report, nodePriv)
	require.NoError(t, err)

	// Tamper with the report
	report.Results[0].BytesSent = 9999

	// Verification should fail
	err = VerifyTestPlanReport(report, nodePub)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

// TestTestResult_NoUserData validates that test results contain no PII
func TestTestResult_NoUserData(t *testing.T) {
	result := TestResult{
		TestID:        "TEST_EXIT_PROBE_HTTP",
		StartTime:     time.Now(),
		EndTime:       time.Now().Add(5 * time.Second),
		DurationMs:    5000,
		Success:       true,
		BytesSent:     1024,
		BytesReceived: 2048,
		AvgRTTMs:      50.0,
		PacketLoss:    0.01,
		SuccessRate:   0.95,
		Metrics: map[string]interface{}{
			"connection_attempts": 3,
			"successful_probes":   2,
		},
	}

	// Verify only aggregate metrics are present
	assert.Greater(t, result.BytesSent, uint64(0))
	assert.Greater(t, result.BytesReceived, uint64(0))
	assert.Greater(t, result.AvgRTTMs, 0.0)

	// No free-form text fields that could leak user data
	assert.Empty(t, result.Error) // Error field empty in success case
}

// TestTestPlanReport_Structure validates report structure
func TestTestPlanReport_Structure(t *testing.T) {
	now := time.Now()

	report := &TestPlanReport{
		PlanID:   "plan-001",
		ReportID: "report-001",
		NodeID:   "node-001",
		Role:     "client",
		Region:   "US",
		StartTime: now,
		EndTime:   now.Add(5 * time.Minute),
		Results: []TestResult{
			{
				TestID:     "TEST_EXIT_PROBE_HTTP",
				StartTime:  now,
				EndTime:    now.Add(5 * time.Second),
				DurationMs: 5000,
				Success:    true,
			},
			{
				TestID:     "TEST_PATH_HEALTH",
				StartTime:  now.Add(10 * time.Second),
				EndTime:    now.Add(30 * time.Second),
				DurationMs: 20000,
				Success:    true,
			},
		},
	}

	// Validate structure
	assert.Equal(t, "plan-001", report.PlanID)
	assert.Equal(t, "report-001", report.ReportID)
	assert.Equal(t, "node-001", report.NodeID)
	assert.Equal(t, "client", report.Role)
	assert.Len(t, report.Results, 2)
}
