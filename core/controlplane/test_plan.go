package controlplane

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// TestPlanVersion is the current version of the TestPlan format
const TestPlanVersion = 1

// TestPlan is an admin-signed instruction to execute specific tests on selected nodes
// TestPlans are time-bounded, cryptographically signed, and reference only pre-shipped tests
//
// Philosophy:
// - Admin has final authority over what tests to run
// - Nodes execute only pre-shipped, bounded tests (no arbitrary code)
// - Results are encrypted and returned asynchronously
type TestPlan struct {
	// Versioning and identity
	Version int    `json:"version"`
	PlanID  string `json:"plan_id"` // UUID for this test plan

	// Time bounds
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`

	// Targeting (which nodes should execute this plan)
	TargetNodes []string `json:"target_nodes,omitempty"` // Specific node IDs (empty = all authorized nodes)
	TargetRoles []string `json:"target_roles,omitempty"` // Target by role: "client", "relay", "exit"
	TargetRegions []string `json:"target_regions,omitempty"` // Target by region: "IR", "US", etc.

	// Test selection (from pre-shipped catalog only)
	AllowedTests []string `json:"allowed_tests"` // Test IDs from catalog (e.g., "TEST_EXIT_PROBE_HTTP")
	AllowedProfiles []string `json:"allowed_profiles,omitempty"` // Profile IDs from catalog (e.g., "PROFILE_WEB_OBJECT_HTTPS")

	// Test parameters (optional overrides within bounds)
	TestParameters map[string]map[string]interface{} `json:"test_parameters,omitempty"` // testID -> params

	// Resource bounds (override catalog defaults if more conservative)
	MaxConcurrentTests int `json:"max_concurrent_tests,omitempty"` // Default: 1
	MaxBandwidthKBps   int `json:"max_bandwidth_kbps,omitempty"`   // Total bandwidth cap
	MaxDurationSeconds int `json:"max_duration_seconds,omitempty"` // Total plan duration

	// Result reporting
	ReportEncryptionKey string `json:"report_encryption_key"` // Admin's public key (base64)
	ReportEndpoint      string `json:"report_endpoint,omitempty"` // Where to send results (optional, DTN if empty)

	// Signature (Ed25519)
	Signature []byte `json:"signature"`
}

// NewTestPlan creates a new TestPlan with default values
func NewTestPlan(planID string, adminKey ed25519.PublicKey, issuedAt, expiresAt time.Time) *TestPlan {
	return &TestPlan{
		Version:            TestPlanVersion,
		PlanID:             planID,
		IssuedAt:           issuedAt,
		ExpiresAt:          expiresAt,
		MaxConcurrentTests: 1, // Conservative default
		ReportEncryptionKey: fmt.Sprintf("%x", adminKey), // Hex-encoded public key
	}
}

// SignTestPlan signs a test plan with the admin's private key
func SignTestPlan(plan *TestPlan, adminPrivKey ed25519.PrivateKey) error {
	// Clear signature field before signing
	plan.Signature = nil

	// Canonical encoding
	canonical, err := canonicalEncodeTestPlan(plan)
	if err != nil {
		return fmt.Errorf("canonical encoding failed: %w", err)
	}

	// Sign
	sig := ed25519.Sign(adminPrivKey, canonical)
	plan.Signature = sig

	return nil
}

// VerifyTestPlan verifies a test plan's signature.
// Supports both Ed25519 and ECDSA-P256 signatures via algorithm-aware AdminPublicKey.
func VerifyTestPlan(plan *TestPlan, adminPubKey *adminkey.AdminPublicKey) error {
	if adminPubKey == nil {
		return fmt.Errorf("admin public key is nil")
	}

	// ECDSA signatures are variable length due to ASN.1 DER encoding, so only check for presence
	if plan.Signature == nil || len(plan.Signature) == 0 {
		return fmt.Errorf("missing signature")
	}

	// Store signature
	sig := plan.Signature

	// Clear signature for verification
	plan.Signature = nil

	// Canonical encoding
	canonical, err := canonicalEncodeTestPlan(plan)
	if err != nil {
		return fmt.Errorf("canonical encoding failed: %w", err)
	}

	// Restore signature
	plan.Signature = sig

	// Verify using algorithm-aware method
	if !adminPubKey.Verify(canonical, sig) {
		return fmt.Errorf("signature verification failed (algorithm: %s)", adminPubKey.Algorithm())
	}

	return nil
}

// IsActive checks if the test plan is currently active (not expired)
func (tp *TestPlan) IsActive() bool {
	now := time.Now()
	return now.After(tp.IssuedAt) && now.Before(tp.ExpiresAt)
}

// IsTargeted checks if a specific node should execute this plan
func (tp *TestPlan) IsTargeted(nodeID string, role string, region string) bool {
	// If TargetNodes is specified, check if this node is in the list
	if len(tp.TargetNodes) > 0 {
		for _, targetID := range tp.TargetNodes {
			if targetID == nodeID {
				return true
			}
		}
		return false // Not in explicit list
	}

	// If TargetRoles is specified, check if this node's role matches
	if len(tp.TargetRoles) > 0 {
		roleMatches := false
		for _, targetRole := range tp.TargetRoles {
			if targetRole == role {
				roleMatches = true
				break
			}
		}
		if !roleMatches {
			return false
		}
	}

	// If TargetRegions is specified, check if this node's region matches
	if len(tp.TargetRegions) > 0 {
		regionMatches := false
		for _, targetRegion := range tp.TargetRegions {
			if targetRegion == region {
				regionMatches = true
				break
			}
		}
		if !regionMatches {
			return false
		}
	}

	// If no specific targeting, or all checks passed, this node is targeted
	return true
}

// GetTestParameters retrieves parameters for a specific test
func (tp *TestPlan) GetTestParameters(testID string) map[string]interface{} {
	if tp.TestParameters == nil {
		return nil
	}
	return tp.TestParameters[testID]
}

// IsTestAllowed checks if a specific test is allowed in this plan
func (tp *TestPlan) IsTestAllowed(testID string) bool {
	for _, allowedID := range tp.AllowedTests {
		if allowedID == testID {
			return true
		}
	}
	return false
}

// IsProfileAllowed checks if a specific profile is allowed in this plan
func (tp *TestPlan) IsProfileAllowed(profileID string) bool {
	if len(tp.AllowedProfiles) == 0 {
		return false // No profiles specified
	}
	for _, allowedID := range tp.AllowedProfiles {
		if allowedID == profileID {
			return true
		}
	}
	return false
}

// ValidateTestPlan performs structural validation of a test plan
func ValidateTestPlan(plan *TestPlan) error {
	// Version check
	if plan.Version != TestPlanVersion {
		return fmt.Errorf("unsupported version: %d", plan.Version)
	}

	// PlanID must be present
	if plan.PlanID == "" {
		return fmt.Errorf("plan_id is required")
	}

	// Time bounds
	if plan.IssuedAt.IsZero() {
		return fmt.Errorf("issued_at is required")
	}
	if plan.ExpiresAt.IsZero() {
		return fmt.Errorf("expires_at is required")
	}
	if plan.ExpiresAt.Before(plan.IssuedAt) {
		return fmt.Errorf("expires_at must be after issued_at")
	}

	// At least one test must be specified
	if len(plan.AllowedTests) == 0 {
		return fmt.Errorf("at least one test must be specified")
	}

	// Report encryption key must be present
	if plan.ReportEncryptionKey == "" {
		return fmt.Errorf("report_encryption_key is required")
	}

	// Signature must be present
	if plan.Signature == nil || len(plan.Signature) != ed25519.SignatureSize {
		return fmt.Errorf("valid signature is required")
	}

	return nil
}

// canonicalEncodeTestPlan produces a deterministic byte encoding for signing
func canonicalEncodeTestPlan(plan *TestPlan) ([]byte, error) {
	// Create a copy without signature
	planCopy := *plan
	planCopy.Signature = nil

	// JSON encode with sorted keys
	encoded, err := json.Marshal(&planCopy)
	if err != nil {
		return nil, err
	}

	// Hash for determinism (prevents length extension)
	hash := sha256.Sum256(encoded)
	return hash[:], nil
}

// TestResult represents the outcome of a single test execution
type TestResult struct {
	// Test identification
	TestID    string `json:"test_id"`
	ProfileID string `json:"profile_id,omitempty"`

	// Execution metadata
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	DurationMs  int64     `json:"duration_ms"`

	// Outcome
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`

	// Aggregate metrics (NO USER DATA)
	BytesSent     uint64  `json:"bytes_sent"`
	BytesReceived uint64  `json:"bytes_received"`
	AvgRTTMs      float64 `json:"avg_rtt_ms,omitempty"`
	PacketLoss    float64 `json:"packet_loss,omitempty"`
	SuccessRate   float64 `json:"success_rate,omitempty"`

	// Test-specific metrics (structured, no free-form)
	Metrics map[string]interface{} `json:"metrics,omitempty"`
}

// TestPlanReport is the encrypted report sent back to admin
type TestPlanReport struct {
	// Report identity
	PlanID   string `json:"plan_id"`
	ReportID string `json:"report_id"` // UUID for this report

	// Node identity (from identity key)
	NodeID string `json:"node_id"`
	Role   string `json:"role"`
	Region string `json:"region,omitempty"`

	// Execution summary
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`

	// Results (one per test executed)
	Results []TestResult `json:"results"`

	// Node signature (proves report authenticity)
	NodeSignature []byte `json:"node_signature"`
}

// SignTestPlanReport signs a report with the node's identity key
func SignTestPlanReport(report *TestPlanReport, nodePrivKey ed25519.PrivateKey) error {
	// Clear signature field before signing
	report.NodeSignature = nil

	// Canonical encoding
	encoded, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encoding failed: %w", err)
	}

	hash := sha256.Sum256(encoded)

	// Sign
	sig := ed25519.Sign(nodePrivKey, hash[:])
	report.NodeSignature = sig

	return nil
}

// VerifyTestPlanReport verifies a report's node signature
func VerifyTestPlanReport(report *TestPlanReport, nodePubKey ed25519.PublicKey) error {
	if report.NodeSignature == nil || len(report.NodeSignature) != ed25519.SignatureSize {
		return fmt.Errorf("invalid signature")
	}

	// Store signature
	sig := report.NodeSignature

	// Clear signature for verification
	report.NodeSignature = nil

	// Canonical encoding
	encoded, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encoding failed: %w", err)
	}

	hash := sha256.Sum256(encoded)

	// Restore signature
	report.NodeSignature = sig

	// Verify
	if !ed25519.Verify(nodePubKey, hash[:], sig) {
		return fmt.Errorf("signature verification failed")
	}

	return nil
}
