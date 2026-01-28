package node

import (
	"fmt"
	"time"
)

// TestID uniquely identifies a pre-shipped test
// Stable IDs allow AdminPolicy to reference tests safely
type TestID string

// Pre-shipped test catalog (Phase 7)
// These tests are bounded, safe, and compile-time defined
const (
	// Exit probing tests
	TestExitProbeHTTP  TestID = "TEST_EXIT_PROBE_HTTP"
	TestExitProbeHTTPS TestID = "TEST_EXIT_PROBE_HTTPS"

	// Censorship detection tests
	TestCurtainDetect TestID = "TEST_CURTAIN_DETECT" // SNI-based blocking
	TestSNIRSTDetect  TestID = "TEST_SNI_RST_DETECT" // RST injection

	// Network health tests
	TestPathHealth      TestID = "TEST_PATH_HEALTH"      // Path RTT + loss
	TestModeStability   TestID = "TEST_MODE_STABILITY"   // Mode transitions
	TestThroughputRamp  TestID = "TEST_THROUGHPUT_RAMP"  // Ramp-up behavior
	TestDTNDelivery     TestID = "TEST_DTN_DELIVERY"     // DTN queue delivery
	TestRegionPreference TestID = "TEST_REGION_PREFERENCE" // Exit selection

	// Multi-path tests
	TestMultipathBalance TestID = "TEST_MULTIPATH_BALANCE" // Load distribution
	TestPathFailover     TestID = "TEST_PATH_FAILOVER"     // Failover latency
)

// TestBounds defines resource limits for a test
// All tests are bounded to prevent runaway resource consumption
type TestBounds struct {
	MaxDurationSeconds int      // Max test duration
	MaxBandwidthKBps   int      // Max bandwidth consumption
	MaxAttempts        int      // Max number of attempts
	MaxConcurrency     int      // Max concurrent operations
	AllowedDestinations []string // Permitted probe destinations (operator-owned only)
}

// TestParameter defines a tunable parameter for a test
type TestParameter struct {
	Name         string
	Type         string // "int", "bool", "string", "duration"
	DefaultValue interface{}
	MinValue     interface{} // For numeric types
	MaxValue     interface{} // For numeric types
	AllowedValues []interface{} // For enum types
}

// TestDescriptor describes a pre-shipped test
type TestDescriptor struct {
	ID          TestID
	Name        string
	Description string
	Bounds      TestBounds
	Parameters  []TestParameter
	RequiresRole NodeRole // Which role can execute this test
}

// TestCatalog is the registry of all pre-shipped tests
type TestCatalog struct {
	tests map[TestID]*TestDescriptor
}

// NewTestCatalog creates the canonical test catalog
func NewTestCatalog() *TestCatalog {
	tc := &TestCatalog{
		tests: make(map[TestID]*TestDescriptor),
	}

	// Register all pre-shipped tests
	tc.registerExitProbeTests()
	tc.registerCensorshipDetectionTests()
	tc.registerNetworkHealthTests()
	tc.registerMultipathTests()

	return tc
}

// GetTest retrieves a test descriptor by ID
func (tc *TestCatalog) GetTest(id TestID) (*TestDescriptor, error) {
	test, exists := tc.tests[id]
	if !exists {
		return nil, fmt.Errorf("test not found: %s", id)
	}
	return test, nil
}

// ListTests returns all available test IDs
func (tc *TestCatalog) ListTests() []TestID {
	ids := make([]TestID, 0, len(tc.tests))
	for id := range tc.tests {
		ids = append(ids, id)
	}
	return ids
}

// ValidateParameters checks if provided parameters are within bounds
func (tc *TestCatalog) ValidateParameters(testID TestID, params map[string]interface{}) error {
	test, err := tc.GetTest(testID)
	if err != nil {
		return err
	}

	for _, paramDef := range test.Parameters {
		value, provided := params[paramDef.Name]
		if !provided {
			continue // Use default
		}

		// Type check
		if paramDef.Type == "int" {
			intVal, ok := value.(int)
			if !ok {
				return fmt.Errorf("parameter %s must be int", paramDef.Name)
			}
			// Range check
			if paramDef.MinValue != nil && intVal < paramDef.MinValue.(int) {
				return fmt.Errorf("parameter %s below minimum %d", paramDef.Name, paramDef.MinValue)
			}
			if paramDef.MaxValue != nil && intVal > paramDef.MaxValue.(int) {
				return fmt.Errorf("parameter %s exceeds maximum %d", paramDef.Name, paramDef.MaxValue)
			}
		}

		// Add more type validations as needed
	}

	return nil
}

// registerExitProbeTests adds exit probing tests to catalog
func (tc *TestCatalog) registerExitProbeTests() {
	// TEST_EXIT_PROBE_HTTP: Probe HTTP connectivity via exit
	tc.tests[TestExitProbeHTTP] = &TestDescriptor{
		ID:          TestExitProbeHTTP,
		Name:        "HTTP Exit Probe",
		Description: "Probe operator-owned HTTP endpoint via exit to verify connectivity",
		Bounds: TestBounds{
			MaxDurationSeconds: 30,
			MaxBandwidthKBps:   100, // 100 KB total
			MaxAttempts:        3,
			MaxConcurrency:     1,
			AllowedDestinations: []string{"probe.operator.example"}, // Operator-owned only
		},
		Parameters: []TestParameter{
			{
				Name:         "timeout_ms",
				Type:         "int",
				DefaultValue: 5000,
				MinValue:     1000,
				MaxValue:     10000,
			},
		},
		RequiresRole: NodeRoleClient,
	}

	// TEST_EXIT_PROBE_HTTPS: Probe HTTPS connectivity via exit
	tc.tests[TestExitProbeHTTPS] = &TestDescriptor{
		ID:          TestExitProbeHTTPS,
		Name:        "HTTPS Exit Probe",
		Description: "Probe operator-owned HTTPS endpoint via exit to verify TLS connectivity",
		Bounds: TestBounds{
			MaxDurationSeconds: 30,
			MaxBandwidthKBps:   100,
			MaxAttempts:        3,
			MaxConcurrency:     1,
			AllowedDestinations: []string{"probe.operator.example"},
		},
		Parameters: []TestParameter{
			{
				Name:         "timeout_ms",
				Type:         "int",
				DefaultValue: 5000,
				MinValue:     1000,
				MaxValue:     10000,
			},
			{
				Name:         "verify_cert",
				Type:         "bool",
				DefaultValue: true,
			},
		},
		RequiresRole: NodeRoleClient,
	}
}

// registerCensorshipDetectionTests adds censorship detection tests
func (tc *TestCatalog) registerCensorshipDetectionTests() {
	// TEST_CURTAIN_DETECT: Detect SNI-based blocking
	tc.tests[TestCurtainDetect] = &TestDescriptor{
		ID:          TestCurtainDetect,
		Name:        "Curtain Detection",
		Description: "Detect SNI-based blocking by comparing outcomes with/without SNI obfuscation",
		Bounds: TestBounds{
			MaxDurationSeconds: 60,
			MaxBandwidthKBps:   200,
			MaxAttempts:        5,
			MaxConcurrency:     2,
			AllowedDestinations: []string{"probe.operator.example"},
		},
		Parameters: []TestParameter{
			{
				Name:         "probe_domain",
				Type:         "string",
				DefaultValue: "probe.operator.example",
				AllowedValues: []interface{}{"probe.operator.example"}, // Operator-owned only
			},
		},
		RequiresRole: NodeRoleClient,
	}

	// TEST_SNI_RST_DETECT: Detect RST injection
	tc.tests[TestSNIRSTDetect] = &TestDescriptor{
		ID:          TestSNIRSTDetect,
		Name:        "SNI RST Detection",
		Description: "Detect TCP RST injection in response to specific SNI values",
		Bounds: TestBounds{
			MaxDurationSeconds: 60,
			MaxBandwidthKBps:   100,
			MaxAttempts:        10,
			MaxConcurrency:     1,
			AllowedDestinations: []string{"probe.operator.example"},
		},
		Parameters: []TestParameter{
			{
				Name:         "sni_value",
				Type:         "string",
				DefaultValue: "probe.operator.example",
				AllowedValues: []interface{}{"probe.operator.example"},
			},
		},
		RequiresRole: NodeRoleClient,
	}
}

// registerNetworkHealthTests adds network health tests
func (tc *TestCatalog) registerNetworkHealthTests() {
	// TEST_PATH_HEALTH: Measure path RTT and loss
	tc.tests[TestPathHealth] = &TestDescriptor{
		ID:          TestPathHealth,
		Name:        "Path Health",
		Description: "Measure RTT and packet loss on active paths",
		Bounds: TestBounds{
			MaxDurationSeconds: 30,
			MaxBandwidthKBps:   50,
			MaxAttempts:        20,
			MaxConcurrency:     3,
		},
		Parameters: []TestParameter{
			{
				Name:         "probe_interval_ms",
				Type:         "int",
				DefaultValue: 1000,
				MinValue:     500,
				MaxValue:     5000,
			},
		},
		RequiresRole: NodeRoleClient,
	}

	// TEST_MODE_STABILITY: Test mode transition stability
	tc.tests[TestModeStability] = &TestDescriptor{
		ID:          TestModeStability,
		Name:        "Mode Stability",
		Description: "Measure stability of mode transitions (A/B/C/D)",
		Bounds: TestBounds{
			MaxDurationSeconds: 120,
			MaxBandwidthKBps:   500,
			MaxAttempts:        1,
			MaxConcurrency:     1,
		},
		Parameters: []TestParameter{
			{
				Name:         "min_duration_per_mode_sec",
				Type:         "int",
				DefaultValue: 10,
				MinValue:     5,
				MaxValue:     30,
			},
		},
		RequiresRole: NodeRoleClient,
	}

	// TEST_THROUGHPUT_RAMP: Measure throughput ramp-up
	tc.tests[TestThroughputRamp] = &TestDescriptor{
		ID:          TestThroughputRamp,
		Name:        "Throughput Ramp",
		Description: "Measure throughput ramp-up behavior with different parameters",
		Bounds: TestBounds{
			MaxDurationSeconds: 60,
			MaxBandwidthKBps:   1000,
			MaxAttempts:        3,
			MaxConcurrency:     1,
		},
		Parameters: []TestParameter{
			{
				Name:         "target_kbps",
				Type:         "int",
				DefaultValue: 500,
				MinValue:     100,
				MaxValue:     1000,
			},
		},
		RequiresRole: NodeRoleClient,
	}

	// TEST_DTN_DELIVERY: Test DTN queue delivery
	tc.tests[TestDTNDelivery] = &TestDescriptor{
		ID:          TestDTNDelivery,
		Name:        "DTN Delivery",
		Description: "Test store-and-forward delivery success rate",
		Bounds: TestBounds{
			MaxDurationSeconds: 300, // 5 minutes
			MaxBandwidthKBps:   200,
			MaxAttempts:        10,
			MaxConcurrency:     1,
		},
		Parameters: []TestParameter{
			{
				Name:         "queue_size_kb",
				Type:         "int",
				DefaultValue: 100,
				MinValue:     10,
				MaxValue:     500,
			},
		},
		RequiresRole: NodeRoleClient,
	}

	// TEST_REGION_PREFERENCE: Test exit region preference logic
	tc.tests[TestRegionPreference] = &TestDescriptor{
		ID:          TestRegionPreference,
		Name:        "Region Preference",
		Description: "Measure exit selection behavior with region preferences",
		Bounds: TestBounds{
			MaxDurationSeconds: 60,
			MaxBandwidthKBps:   100,
			MaxAttempts:        20,
			MaxConcurrency:     1,
		},
		Parameters: []TestParameter{
			{
				Name:         "preferred_region",
				Type:         "string",
				DefaultValue: "US",
			},
			{
				Name:         "sample_size",
				Type:         "int",
				DefaultValue: 10,
				MinValue:     5,
				MaxValue:     20,
			},
		},
		RequiresRole: NodeRoleClient,
	}
}

// registerMultipathTests adds multipath tests
func (tc *TestCatalog) registerMultipathTests() {
	// TEST_MULTIPATH_BALANCE: Test load balancing across paths
	tc.tests[TestMultipathBalance] = &TestDescriptor{
		ID:          TestMultipathBalance,
		Name:        "Multipath Balance",
		Description: "Measure load distribution across multiple paths",
		Bounds: TestBounds{
			MaxDurationSeconds: 120,
			MaxBandwidthKBps:   1000,
			MaxAttempts:        1,
			MaxConcurrency:     4,
		},
		Parameters: []TestParameter{
			{
				Name:         "num_paths",
				Type:         "int",
				DefaultValue: 2,
				MinValue:     2,
				MaxValue:     4,
			},
		},
		RequiresRole: NodeRoleClient,
	}

	// TEST_PATH_FAILOVER: Test path failover behavior
	tc.tests[TestPathFailover] = &TestDescriptor{
		ID:          TestPathFailover,
		Name:        "Path Failover",
		Description: "Measure failover latency when primary path fails",
		Bounds: TestBounds{
			MaxDurationSeconds: 60,
			MaxBandwidthKBps:   500,
			MaxAttempts:        5,
			MaxConcurrency:     2,
		},
		Parameters: []TestParameter{
			{
				Name:         "failover_timeout_ms",
				Type:         "int",
				DefaultValue: 2000,
				MinValue:     1000,
				MaxValue:     5000,
			},
		},
		RequiresRole: NodeRoleClient,
	}
}

// Execution context for a test run
type TestExecution struct {
	TestID      TestID
	Parameters  map[string]interface{}
	StartTime   time.Time
	DeadlineAt  time.Time
	MaxBandwidth int // Bytes per second
	Cancelled   bool
}

// NewTestExecution creates a bounded execution context
func NewTestExecution(test *TestDescriptor, params map[string]interface{}) *TestExecution {
	now := time.Now()
	return &TestExecution{
		TestID:       test.ID,
		Parameters:   params,
		StartTime:    now,
		DeadlineAt:   now.Add(time.Duration(test.Bounds.MaxDurationSeconds) * time.Second),
		MaxBandwidth: test.Bounds.MaxBandwidthKBps * 1024, // Convert to bytes/sec
		Cancelled:    false,
	}
}

// IsExpired checks if execution has exceeded deadline
func (te *TestExecution) IsExpired() bool {
	return time.Now().After(te.DeadlineAt)
}

// RemainingTime returns time until deadline
func (te *TestExecution) RemainingTime() time.Duration {
	remaining := time.Until(te.DeadlineAt)
	if remaining < 0 {
		return 0
	}
	return remaining
}
