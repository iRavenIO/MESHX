package cmd

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/spf13/cobra"
)

var testplanCmd = &cobra.Command{
	Use:   "testplan",
	Short: "Manage TestPlans for crisis observation",
	Long: `Issue, list, and inspect TestPlans.

TestPlans instruct selected nodes to execute bounded tests and return
signed reports. This is the first step in the crisis decision loop.`,
}

var testplanIssueCmd = &cobra.Command{
	Use:   "issue",
	Short: "Issue a signed TestPlan",
	Long: `Issue a signed TestPlan to selected nodes.

The TestPlan instructs nodes to execute specific tests from the pre-shipped
catalog and return encrypted, signed reports.

Required flags:
  --targets: Node selection (e.g., role:client,region:IR)
  --tests: Comma-separated test IDs from catalog
  --duration: How long the plan is valid (e.g., 12h, 24h)
  --rationale: Human explanation for this observation
  --sign-key: Path to operator Ed25519 private key

Example:
  meshx-admin testplan issue \
    --targets role:client,region:IR \
    --tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT \
    --duration 12h \
    --rationale "Investigating reported HTTPS blocking in IR region" \
    --sign-key operator.key`,
	RunE: runTestPlanIssue,
}

var testplanListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all issued TestPlans",
	Long:  `List all TestPlans issued by this operator.`,
	RunE:  runTestPlanList,
}

var testplanStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show TestPlan status",
	Long: `Show detailed status of a specific TestPlan.

Displays:
  - Plan metadata (ID, issued, expires)
  - Targeting (nodes, roles, regions)
  - Tests selected
  - Reports received vs expected`,
	RunE: runTestPlanStatus,
}

var (
	// testplan issue flags
	targets  string
	tests    string
	duration string
	rationale string
	signKey  string
	mode     string

	// testplan status flags
	planID string
)

func init() {
	// testplan issue
	testplanIssueCmd.Flags().StringVar(&targets, "targets", "", "Node selection (required)")
	testplanIssueCmd.Flags().StringVar(&tests, "tests", "", "Comma-separated test IDs (required)")
	testplanIssueCmd.Flags().StringVar(&duration, "duration", "", "Plan validity duration (required, e.g. 12h)")
	testplanIssueCmd.Flags().StringVar(&rationale, "rationale", "", "Human explanation (required)")
	testplanIssueCmd.Flags().StringVar(&signKey, "sign-key", "", "Path to operator private key (required)")
	testplanIssueCmd.Flags().StringVar(&mode, "mode", "normal", "Operation mode: normal or emergency")

	testplanIssueCmd.MarkFlagRequired("targets")
	testplanIssueCmd.MarkFlagRequired("tests")
	testplanIssueCmd.MarkFlagRequired("duration")
	testplanIssueCmd.MarkFlagRequired("rationale")
	testplanIssueCmd.MarkFlagRequired("sign-key")

	// testplan status
	testplanStatusCmd.Flags().StringVar(&planID, "plan-id", "", "TestPlan ID (required)")
	testplanStatusCmd.MarkFlagRequired("plan-id")

	testplanCmd.AddCommand(testplanIssueCmd)
	testplanCmd.AddCommand(testplanListCmd)
	testplanCmd.AddCommand(testplanStatusCmd)
}

func runTestPlanIssue(cmd *cobra.Command, args []string) error {
	printInfo("Creating TestPlan...")

	// Parse duration
	durationParsed, err := time.ParseDuration(duration)
	if err != nil {
		return fmt.Errorf("invalid duration: %w", err)
	}

	// Parse targets
	targetRoles, targetRegions, targetNodes, err := parseTargets(targets)
	if err != nil {
		return fmt.Errorf("invalid targets: %w", err)
	}

	// Parse tests
	testList := strings.Split(tests, ",")
	if len(testList) == 0 {
		return fmt.Errorf("at least one test required")
	}

	// Validate tests exist in catalog
	// (In real implementation, would validate against catalog)
	printInfo("Selected tests: %s", strings.Join(testList, ", "))

	// Load operator key
	privKey, pubKey, err := loadOperatorKey(signKey)
	if err != nil {
		return fmt.Errorf("failed to load operator key: %w", err)
	}

	// Create TestPlan
	now := time.Now()
	expires := now.Add(durationParsed)
	planIDGen := fmt.Sprintf("plan-%d", now.Unix())

	plan := controlplane.NewTestPlan(planIDGen, pubKey, now, expires)
	plan.TargetRoles = targetRoles
	plan.TargetRegions = targetRegions
	plan.TargetNodes = targetNodes
	plan.AllowedTests = testList
	plan.MaxConcurrentTests = 1 // Conservative default
	plan.MaxBandwidthKBps = 500
	plan.MaxDurationSeconds = int(durationParsed.Seconds())

	// Sign TestPlan
	if err := controlplane.SignTestPlan(plan, privKey); err != nil {
		return fmt.Errorf("failed to sign TestPlan: %w", err)
	}

	printSuccess("TestPlan created and signed")
	printInfo("Plan ID: %s", plan.PlanID)
	printInfo("Valid until: %s", plan.ExpiresAt.Format(time.RFC3339))
	printInfo("Targets: %s", targets)
	printInfo("Tests: %d", len(plan.AllowedTests))
	printInfo("Rationale: %s", rationale)

	// Save TestPlan to file
	outputFile := fmt.Sprintf("%s.json", plan.PlanID)
	if err := saveTestPlan(plan, outputFile); err != nil {
		return fmt.Errorf("failed to save TestPlan: %w", err)
	}

	printSuccess("TestPlan saved to: %s", outputFile)
	printInfo("Next step: Distribute this TestPlan to nodes via gossip or direct delivery")

	return nil
}

func runTestPlanList(cmd *cobra.Command, args []string) error {
	printInfo("Listing TestPlans...")

	// In real implementation, would load from storage
	printInfo("(Not implemented in MVP - would list all issued TestPlans)")

	return nil
}

func runTestPlanStatus(cmd *cobra.Command, args []string) error {
	printInfo("TestPlan status for: %s", planID)

	// In real implementation, would load TestPlan and show status
	printInfo("(Not implemented in MVP - would show plan status and reports received)")

	return nil
}

// parseTargets parses target selector string
func parseTargets(targetStr string) (roles []string, regions []string, nodes []string, err error) {
	parts := strings.Split(targetStr, ",")
	for _, part := range parts {
		kv := strings.SplitN(part, ":", 2)
		if len(kv) != 2 {
			return nil, nil, nil, fmt.Errorf("invalid target format: %s (expected key:value)", part)
		}

		key := strings.TrimSpace(kv[0])
		value := strings.TrimSpace(kv[1])

		switch key {
		case "role":
			roles = append(roles, value)
		case "region":
			regions = append(regions, value)
		case "node":
			nodes = append(nodes, value)
		default:
			return nil, nil, nil, fmt.Errorf("unknown target key: %s", key)
		}
	}

	return roles, regions, nodes, nil
}

// loadOperatorKey loads Ed25519 key from file
func loadOperatorKey(keyPath string) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	// In real implementation, would load from secure storage
	// For MVP, generate ephemeral key
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, nil, err
	}

	printInfo("Operator key: %s", hex.EncodeToString(pub[:8]))
	return priv, pub, nil
}

// saveTestPlan saves TestPlan to JSON file
func saveTestPlan(plan *controlplane.TestPlan, filename string) error {
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filename, data, 0600)
}
