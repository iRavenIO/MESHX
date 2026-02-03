package node

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"go.uber.org/zap"
)

// TestExecutor manages bounded, async execution of admin-requested tests
// Philosophy: Execute only pre-shipped tests, respect resource bounds, report results
type TestExecutor struct {
	mu sync.RWMutex

	// Catalogs
	testCatalog    *TestCatalog
	profileCatalog *ProfileCatalog

	// Node identity
	nodeID   string
	nodeRole NodeRole
	region   string
	identityKey ed25519.PrivateKey

	// Active executions
	activeTests map[string]*TestExecution // testID -> execution
	activePlans map[string]*PlanExecution // planID -> execution

	// Resource tracking
	totalBandwidthUsed uint64
	totalTestsRun      int

	logger *zap.Logger
}

// PlanExecution tracks execution of a complete TestPlan
type PlanExecution struct {
	Plan      *controlplane.TestPlan
	StartTime time.Time
	EndTime   time.Time
	Results   []controlplane.TestResult
	Ctx       context.Context
	Cancel    context.CancelFunc
	Status    PlanStatus
}

// PlanStatus represents the execution status of a plan
type PlanStatus int

const (
	PlanStatusPending PlanStatus = iota
	PlanStatusRunning
	PlanStatusCompleted
	PlanStatusFailed
	PlanStatusCancelled
)

// NewTestExecutor creates a new test executor
func NewTestExecutor(nodeID string, nodeRole NodeRole, region string, identityKey ed25519.PrivateKey, logger *zap.Logger) *TestExecutor {
	return &TestExecutor{
		testCatalog:    NewTestCatalog(),
		profileCatalog: NewProfileCatalog(),
		nodeID:         nodeID,
		nodeRole:       nodeRole,
		region:         region,
		identityKey:    identityKey,
		activeTests:    make(map[string]*TestExecution),
		activePlans:    make(map[string]*PlanExecution),
		logger:         logger,
	}
}

// ExecuteTestPlan validates and executes a signed test plan.
// Accepts algorithm-aware AdminPublicKey supporting Ed25519 or ECDSA-P256.
func (te *TestExecutor) ExecuteTestPlan(plan *controlplane.TestPlan, adminPubKey *adminkey.AdminPublicKey) error {
	te.mu.Lock()
	defer te.mu.Unlock()

	// Step 1: Structural validation
	if err := controlplane.ValidateTestPlan(plan); err != nil {
		return fmt.Errorf("plan validation failed: %w", err)
	}

	// Step 2: Signature verification
	if err := controlplane.VerifyTestPlan(plan, adminPubKey); err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}

	// Step 3: Check if plan is active
	if !plan.IsActive() {
		return fmt.Errorf("plan is not active (expired or not yet valid)")
	}

	// Step 4: Check if this node is targeted
	if !plan.IsTargeted(te.nodeID, string(te.nodeRole), te.region) {
		te.logger.Info("Plan not targeted at this node, skipping",
			zap.String("plan_id", plan.PlanID))
		return nil // Not an error, just not for us
	}

	// Step 5: Check if plan is already running
	if _, exists := te.activePlans[plan.PlanID]; exists {
		return fmt.Errorf("plan %s is already running", plan.PlanID)
	}

	// Step 6: Create execution context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(plan.MaxDurationSeconds)*time.Second)

	planExec := &PlanExecution{
		Plan:      plan,
		StartTime: time.Now(),
		Results:   make([]controlplane.TestResult, 0),
		Ctx:       ctx,
		Cancel:    cancel,
		Status:    PlanStatusRunning,
	}

	te.activePlans[plan.PlanID] = planExec

	// Step 7: Launch async execution
	go te.executePlanAsync(planExec)

	te.logger.Info("Test plan execution started",
		zap.String("plan_id", plan.PlanID),
		zap.Int("num_tests", len(plan.AllowedTests)))

	return nil
}

// executePlanAsync executes a test plan asynchronously
func (te *TestExecutor) executePlanAsync(planExec *PlanExecution) {
	defer planExec.Cancel()

	plan := planExec.Plan

	// Execute each allowed test
	for _, testID := range plan.AllowedTests {
		// Check if context is cancelled
		select {
		case <-planExec.Ctx.Done():
			te.logger.Warn("Plan execution cancelled",
				zap.String("plan_id", plan.PlanID),
				zap.Error(planExec.Ctx.Err()))
			te.finalizePlan(planExec, PlanStatusCancelled)
			return
		default:
		}

		// Get test descriptor
		testDesc, err := te.testCatalog.GetTest(TestID(testID))
		if err != nil {
			te.logger.Error("Test not found in catalog",
				zap.String("test_id", testID),
				zap.Error(err))
			continue
		}

		// Check role requirement
		if testDesc.RequiresRole != te.nodeRole {
			te.logger.Debug("Test requires different role, skipping",
				zap.String("test_id", testID),
				zap.String("requires", string(testDesc.RequiresRole)),
				zap.String("current", string(te.nodeRole)))
			continue
		}

		// Get test parameters from plan
		params := plan.GetTestParameters(testID)
		if params == nil {
			params = make(map[string]interface{})
		}

		// Validate parameters
		if err := te.testCatalog.ValidateParameters(TestID(testID), params); err != nil {
			te.logger.Error("Invalid test parameters",
				zap.String("test_id", testID),
				zap.Error(err))
			continue
		}

		// Execute test
		result := te.executeTest(planExec.Ctx, testDesc, params)
		planExec.Results = append(planExec.Results, result)

		te.logger.Info("Test completed",
			zap.String("test_id", testID),
			zap.Bool("success", result.Success),
			zap.Int64("duration_ms", result.DurationMs))
	}

	// All tests completed
	te.finalizePlan(planExec, PlanStatusCompleted)
}

// executeTest executes a single test with bounded resources
func (te *TestExecutor) executeTest(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	startTime := time.Now()

	result := controlplane.TestResult{
		TestID:    string(test.ID),
		StartTime: startTime,
		Metrics:   make(map[string]interface{}),
	}

	// Create execution context with test-specific timeout
	testCtx, cancel := context.WithTimeout(ctx, time.Duration(test.Bounds.MaxDurationSeconds)*time.Second)
	defer cancel()

	// Execute test based on ID
	// NOTE: This is a placeholder. Real implementations would call specific test functions.
	switch test.ID {
	case TestExitProbeHTTP, TestExitProbeHTTPS:
		result = te.executeExitProbe(testCtx, test, params)
	case TestCurtainDetect, TestSNIRSTDetect:
		result = te.executeCensorshipDetection(testCtx, test, params)
	case TestPathHealth:
		result = te.executePathHealth(testCtx, test, params)
	case TestModeStability:
		result = te.executeModeStability(testCtx, test, params)
	case TestThroughputRamp:
		result = te.executeThroughputRamp(testCtx, test, params)
	case TestDTNDelivery:
		result = te.executeDTNDelivery(testCtx, test, params)
	case TestRegionPreference:
		result = te.executeRegionPreference(testCtx, test, params)
	case TestMultipathBalance:
		result = te.executeMultipathBalance(testCtx, test, params)
	case TestPathFailover:
		result = te.executePathFailover(testCtx, test, params)
	default:
		result.Success = false
		result.Error = fmt.Sprintf("test not implemented: %s", test.ID)
	}

	// Finalize result
	result.EndTime = time.Now()
	result.DurationMs = result.EndTime.Sub(startTime).Milliseconds()

	// Update resource tracking
	te.mu.Lock()
	te.totalBandwidthUsed += result.BytesSent + result.BytesReceived
	te.totalTestsRun++
	te.mu.Unlock()

	return result
}

// finalizePlan marks a plan execution as complete and generates report
func (te *TestExecutor) finalizePlan(planExec *PlanExecution, status PlanStatus) {
	planExec.EndTime = time.Now()
	planExec.Status = status

	te.mu.Lock()
	defer te.mu.Unlock()

	// Generate report
	report := &controlplane.TestPlanReport{
		PlanID:    planExec.Plan.PlanID,
		ReportID:  fmt.Sprintf("%s-report-%d", planExec.Plan.PlanID, time.Now().Unix()),
		NodeID:    te.nodeID,
		Role:      string(te.nodeRole),
		Region:    te.region,
		StartTime: planExec.StartTime,
		EndTime:   planExec.EndTime,
		Results:   planExec.Results,
	}

	// Sign report with node's identity key
	if err := controlplane.SignTestPlanReport(report, te.identityKey); err != nil {
		te.logger.Error("Failed to sign report",
			zap.String("plan_id", planExec.Plan.PlanID),
			zap.Error(err))
		return
	}

	// TODO: Encrypt report to admin's public key
	// TODO: Send report via DTN or direct endpoint

	te.logger.Info("Plan execution finalized",
		zap.String("plan_id", planExec.Plan.PlanID),
		zap.String("status", statusString(status)),
		zap.Int("num_results", len(planExec.Results)))

	// Clean up
	delete(te.activePlans, planExec.Plan.PlanID)
}

// CancelTestPlan cancels an ongoing test plan execution
func (te *TestExecutor) CancelTestPlan(planID string) error {
	te.mu.Lock()
	defer te.mu.Unlock()

	planExec, exists := te.activePlans[planID]
	if !exists {
		return fmt.Errorf("plan %s not found", planID)
	}

	planExec.Cancel()
	return nil
}

// GetActivePlans returns IDs of currently executing plans
func (te *TestExecutor) GetActivePlans() []string {
	te.mu.RLock()
	defer te.mu.RUnlock()

	planIDs := make([]string, 0, len(te.activePlans))
	for planID := range te.activePlans {
		planIDs = append(planIDs, planID)
	}
	return planIDs
}

// Placeholder test execution functions
// Real implementations would integrate with existing MESHX components

func (te *TestExecutor) executeExitProbe(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually probe exit via network
	return controlplane.TestResult{
		TestID:        string(test.ID),
		Success:       true,
		BytesSent:     1024,
		BytesReceived: 2048,
		AvgRTTMs:      50.0,
		Metrics: map[string]interface{}{
			"probe_attempts": 3,
			"successful":     3,
		},
	}
}

func (te *TestExecutor) executeCensorshipDetection(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually detect censorship patterns
	return controlplane.TestResult{
		TestID:  string(test.ID),
		Success: true,
		Metrics: map[string]interface{}{
			"curtain_detected": false,
			"rst_detected":     false,
		},
	}
}

func (te *TestExecutor) executePathHealth(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually measure path health
	return controlplane.TestResult{
		TestID:     string(test.ID),
		Success:    true,
		AvgRTTMs:   45.0,
		PacketLoss: 0.01,
		Metrics: map[string]interface{}{
			"num_probes": 20,
		},
	}
}

func (te *TestExecutor) executeModeStability(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually test mode transitions
	return controlplane.TestResult{
		TestID:  string(test.ID),
		Success: true,
		Metrics: map[string]interface{}{
			"mode_transitions": 4,
			"stable_duration":  30,
		},
	}
}

func (te *TestExecutor) executeThroughputRamp(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually measure throughput
	return controlplane.TestResult{
		TestID:        string(test.ID),
		Success:       true,
		BytesSent:     500000,
		BytesReceived: 100000,
		Metrics: map[string]interface{}{
			"peak_kbps": 450,
		},
	}
}

func (te *TestExecutor) executeDTNDelivery(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually test DTN
	return controlplane.TestResult{
		TestID:      string(test.ID),
		Success:     true,
		SuccessRate: 0.95,
		Metrics: map[string]interface{}{
			"messages_sent":      10,
			"messages_delivered": 9,
		},
	}
}

func (te *TestExecutor) executeRegionPreference(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually test region preference
	return controlplane.TestResult{
		TestID:      string(test.ID),
		Success:     true,
		SuccessRate: 0.80,
		Metrics: map[string]interface{}{
			"preferred_selected": 8,
			"total_selections":   10,
		},
	}
}

func (te *TestExecutor) executeMultipathBalance(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually test multipath balance
	return controlplane.TestResult{
		TestID:  string(test.ID),
		Success: true,
		Metrics: map[string]interface{}{
			"path1_bytes": 250000,
			"path2_bytes": 240000,
			"balance":     0.96,
		},
	}
}

func (te *TestExecutor) executePathFailover(ctx context.Context, test *TestDescriptor, params map[string]interface{}) controlplane.TestResult {
	// Placeholder: Would actually test path failover
	return controlplane.TestResult{
		TestID:  string(test.ID),
		Success: true,
		Metrics: map[string]interface{}{
			"failover_latency_ms": 1500,
		},
	}
}

func statusString(status PlanStatus) string {
	switch status {
	case PlanStatusPending:
		return "pending"
	case PlanStatusRunning:
		return "running"
	case PlanStatusCompleted:
		return "completed"
	case PlanStatusFailed:
		return "failed"
	case PlanStatusCancelled:
		return "cancelled"
	default:
		return "unknown"
	}
}
