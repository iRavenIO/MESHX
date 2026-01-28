package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage AppliedConfigs for crisis enforcement",
	Long: `Issue, list, and inspect AppliedConfigs.

AppliedConfigs represent explicit operator decisions derived from test
evidence. This is the third step in the crisis decision loop.`,
}

var configIssueCmd = &cobra.Command{
	Use:   "issue",
	Short: "Issue a signed AppliedConfig",
	Long: `Issue a signed AppliedConfig based on TestPlan evidence.

The AppliedConfig instructs nodes to apply specific configuration changes
from the allowlisted action catalog. All actions are bounded and reversible.

Required flags:
  --from-testplan: TestPlan ID that motivated this decision
  --targets: Node selection (e.g., role:client,region:IR)
  --actions: Comma-separated actions (e.g., enable_dtn,adjust_chunk_size:8)
  --duration: How long the config is valid (e.g., 24h, 48h)
  --rationale: Human explanation for this decision
  --sign-key: Path to operator Ed25519 private key

Example:
  meshx-admin config issue \
    --from-testplan plan-001 \
    --targets role:client,region:IR \
    --actions enable_dtn,adjust_chunk_size:8 \
    --duration 24h \
    --rationale "88% HTTPS blocking detected, enable DTN for survivability" \
    --sign-key operator.key`,
	RunE: runConfigIssue,
}

var configListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all issued AppliedConfigs",
	Long:  `List all AppliedConfigs issued by this operator.`,
	RunE:  runConfigList,
}

var configStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show AppliedConfig status",
	Long: `Show detailed status of a specific AppliedConfig.

Displays:
  - Config metadata (ID, issued, expires)
  - Targeting (nodes, roles, regions)
  - Actions selected
  - Application status per node (applied/rejected/pending)`,
	RunE: runConfigStatus,
}

var (
	// config issue flags
	fromTestPlan string
	actions      string

	// config status flags
	configID string
)

func init() {
	// config issue
	configIssueCmd.Flags().StringVar(&fromTestPlan, "from-testplan", "", "TestPlan ID (required)")
	configIssueCmd.Flags().StringVar(&targets, "targets", "", "Node selection (required)")
	configIssueCmd.Flags().StringVar(&actions, "actions", "", "Comma-separated actions (required)")
	configIssueCmd.Flags().StringVar(&duration, "duration", "", "Config validity duration (required, e.g. 24h)")
	configIssueCmd.Flags().StringVar(&rationale, "rationale", "", "Human explanation (required)")
	configIssueCmd.Flags().StringVar(&signKey, "sign-key", "", "Path to operator private key (required)")

	configIssueCmd.MarkFlagRequired("from-testplan")
	configIssueCmd.MarkFlagRequired("targets")
	configIssueCmd.MarkFlagRequired("actions")
	configIssueCmd.MarkFlagRequired("duration")
	configIssueCmd.MarkFlagRequired("rationale")
	configIssueCmd.MarkFlagRequired("sign-key")

	// config status
	configStatusCmd.Flags().StringVar(&configID, "config-id", "", "AppliedConfig ID (required)")
	configStatusCmd.MarkFlagRequired("config-id")

	configCmd.AddCommand(configIssueCmd)
	configCmd.AddCommand(configListCmd)
	configCmd.AddCommand(configStatusCmd)
}

func runConfigIssue(cmd *cobra.Command, args []string) error {
	printInfo("Creating AppliedConfig...")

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

	// Parse actions
	actionList, err := parseActions(actions)
	if err != nil {
		return fmt.Errorf("invalid actions: %w", err)
	}

	// Load operator key
	privKey, _, err := loadOperatorKey(signKey)
	if err != nil {
		return fmt.Errorf("failed to load operator key: %w", err)
	}

	// Create AppliedConfig
	now := time.Now()
	expires := now.Add(durationParsed)
	configIDGen := fmt.Sprintf("config-%d", now.Unix())

	config := controlplane.NewAppliedConfig(configIDGen, now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{
		TestPlanID:       fromTestPlan,
		TestResultHashes: []string{}, // Would be populated from actual reports
	}
	config.TargetSelector.Roles = targetRoles
	config.TargetSelector.Regions = targetRegions
	config.TargetSelector.NodeIDs = targetNodes
	config.ConfigActions = actionList
	config.SafetyCaps = controlplane.SafetyCaps{
		MaxBandwidthMbps:    100, // Conservative defaults
		MaxConcurrentFlows:  50,
		MaxTestActivityRate: 10,
	}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "operator@example.com", // Would be from key
		DecisionRationale: rationale,
	}

	// Sign AppliedConfig
	if err := controlplane.SignAppliedConfig(config, privKey); err != nil {
		return fmt.Errorf("failed to sign AppliedConfig: %w", err)
	}

	printSuccess("AppliedConfig created and signed")
	printInfo("Config ID: %s", config.AppliedConfigID)
	printInfo("Valid until: %s", config.ExpiresAt.Format(time.RFC3339))
	printInfo("Derived from: %s", config.DerivedFrom.TestPlanID)
	printInfo("Targets: %s", targets)
	printInfo("Actions: %d", len(config.ConfigActions))
	printInfo("Rationale: %s", rationale)

	// Save AppliedConfig to file
	outputFile := fmt.Sprintf("%s.json", config.AppliedConfigID)
	if err := saveAppliedConfig(config, outputFile); err != nil {
		return fmt.Errorf("failed to save AppliedConfig: %w", err)
	}

	printSuccess("AppliedConfig saved to: %s", outputFile)
	printInfo("Next step: Distribute this AppliedConfig to nodes via gossip or direct delivery")

	return nil
}

func runConfigList(cmd *cobra.Command, args []string) error {
	printInfo("Listing AppliedConfigs...")

	// In real implementation, would load from storage
	printInfo("(Not implemented in MVP - would list all issued AppliedConfigs)")

	return nil
}

func runConfigStatus(cmd *cobra.Command, args []string) error {
	printInfo("AppliedConfig status for: %s", configID)

	// In real implementation, would load config and show application status
	printInfo("(Not implemented in MVP - would show config status per node)")

	return nil
}

// parseActions parses action string into ConfigActions
func parseActions(actionStr string) ([]controlplane.ConfigAction, error) {
	parts := strings.Split(actionStr, ",")
	actions := make([]controlplane.ConfigAction, 0, len(parts))

	for _, part := range parts {
		part = strings.TrimSpace(part)

		// Check if action has parameters (action:param format)
		actionParts := strings.SplitN(part, ":", 2)
		actionName := actionParts[0]

		var params map[string]interface{}
		if len(actionParts) == 2 {
			// Parse parameter (simple format for MVP)
			params = map[string]interface{}{
				"size_kb": actionParts[1], // Simplified - would parse properly
			}
		}

		// Validate action is in allowlist
		if !isActionAllowed(actionName) {
			return nil, fmt.Errorf("action not allowed: %s", actionName)
		}

		actions = append(actions, controlplane.ConfigAction{
			Action:     actionName,
			Parameters: params,
		})
	}

	return actions, nil
}

// isActionAllowed checks if action is in the allowlist
func isActionAllowed(action string) bool {
	allowlist := map[string]bool{
		"set_behavior_profile":        true,
		"adjust_chunk_size":           true,
		"adjust_backoff_profile":      true,
		"enable_dtn":                  true,
		"disable_dtn":                 true,
		"adjust_exit_preference_weights": true,
		"adjust_probe_budget":         true,
		"adjust_bandwidth_cap":        true,
	}
	return allowlist[action]
}

// saveAppliedConfig saves AppliedConfig to JSON file
func saveAppliedConfig(config *controlplane.AppliedConfig, filename string) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filename, data, 0600)
}
