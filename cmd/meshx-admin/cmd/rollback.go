package cmd

import (
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/spf13/cobra"
)

var rollbackCmd = &cobra.Command{
	Use:   "rollback",
	Short: "Rollback and revoke AppliedConfigs",
	Long: `Issue rollback configs or revoke active configs to restore baseline state.

This is the fifth step in the crisis decision loop, used when:
  • A config had unintended side effects
  • The crisis has passed and baseline behavior should resume
  • An operator needs to cancel enforcement before expiration

All rollback operations are signed and create an explicit audit record.`,
}

var rollbackIssueCmd = &cobra.Command{
	Use:   "issue",
	Short: "Issue a rollback AppliedConfig",
	Long: `Issue a rollback AppliedConfig to reverse previous enforcement actions.

A rollback config:
  • References the original config being reversed
  • Contains inverse actions (e.g., disable_dtn reverses enable_dtn)
  • Is signed and time-bounded like any other config
  • Creates an explicit audit trail

Required flags:
  --original-config: Config ID being rolled back
  --targets: Node selection (should match original config)
  --rationale: Human explanation for rollback
  --sign-key: Path to operator Ed25519 private key
  --duration: How long the rollback config is valid (default: 1h)

Example:
  meshx-admin rollback issue \
    --original-config config-001 \
    --targets role:client,region:IR \
    --rationale "Excessive queue growth observed, reverting DTN enablement" \
    --sign-key operator.key \
    --duration 1h`,
	RunE: runRollbackIssue,
}

var rollbackRevokeCmd = &cobra.Command{
	Use:   "revoke",
	Short: "Revoke an active AppliedConfig",
	Long: `Immediately revoke an active AppliedConfig before its natural expiration.

Revocation:
  • Issues a special "revoke" config with priority enforcement
  • Instructs nodes to immediately stop applying the original config
  • Does NOT roll back state - just stops further application
  • Creates audit record of early termination

Use this when:
  • You need to stop enforcement immediately
  • The config is still active but no longer needed
  • You want to cancel without waiting for expiration

Required flags:
  --config-id: AppliedConfig ID to revoke
  --rationale: Human explanation for revocation
  --sign-key: Path to operator Ed25519 private key

Example:
  meshx-admin rollback revoke \
    --config-id config-001 \
    --rationale "False positive in test results, stopping enforcement" \
    --sign-key operator.key`,
	RunE: runRollbackRevoke,
}

var rollbackVerifyCmd = &cobra.Command{
	Use:   "verify",
	Short: "Verify rollback completion",
	Long: `Verify that a rollback config was successfully applied across target nodes.

Checks:
  • All target nodes received the rollback config
  • All nodes successfully applied inverse actions
  • Original config is no longer active
  • Node state matches expected baseline

Required flags:
  --rollback-config: Rollback config ID to verify
  --original-config: Original config ID that was rolled back

Example:
  meshx-admin rollback verify \
    --rollback-config rollback-config-001 \
    --original-config config-001`,
	RunE: runRollbackVerify,
}

var (
	// rollback issue flags
	originalConfig string

	// rollback revoke flags
	revokeConfigID string

	// rollback verify flags
	rollbackConfigID string
	verifyOriginalConfig string
)

func init() {
	// rollback issue
	rollbackIssueCmd.Flags().StringVar(&originalConfig, "original-config", "", "Config ID being rolled back (required)")
	rollbackIssueCmd.Flags().StringVar(&targets, "targets", "", "Node selection (required)")
	rollbackIssueCmd.Flags().StringVar(&rationale, "rationale", "", "Human explanation (required)")
	rollbackIssueCmd.Flags().StringVar(&signKey, "sign-key", "", "Path to operator private key (required)")
	rollbackIssueCmd.Flags().StringVar(&duration, "duration", "1h", "Rollback config validity (default: 1h)")

	rollbackIssueCmd.MarkFlagRequired("original-config")
	rollbackIssueCmd.MarkFlagRequired("targets")
	rollbackIssueCmd.MarkFlagRequired("rationale")
	rollbackIssueCmd.MarkFlagRequired("sign-key")

	// rollback revoke
	rollbackRevokeCmd.Flags().StringVar(&revokeConfigID, "config-id", "", "AppliedConfig ID to revoke (required)")
	rollbackRevokeCmd.Flags().StringVar(&rationale, "rationale", "", "Human explanation (required)")
	rollbackRevokeCmd.Flags().StringVar(&signKey, "sign-key", "", "Path to operator private key (required)")

	rollbackRevokeCmd.MarkFlagRequired("config-id")
	rollbackRevokeCmd.MarkFlagRequired("rationale")
	rollbackRevokeCmd.MarkFlagRequired("sign-key")

	// rollback verify
	rollbackVerifyCmd.Flags().StringVar(&rollbackConfigID, "rollback-config", "", "Rollback config ID (required)")
	rollbackVerifyCmd.Flags().StringVar(&verifyOriginalConfig, "original-config", "", "Original config ID (required)")

	rollbackVerifyCmd.MarkFlagRequired("rollback-config")
	rollbackVerifyCmd.MarkFlagRequired("original-config")

	rollbackCmd.AddCommand(rollbackIssueCmd)
	rollbackCmd.AddCommand(rollbackRevokeCmd)
	rollbackCmd.AddCommand(rollbackVerifyCmd)
}

func runRollbackIssue(cmd *cobra.Command, args []string) error {
	printInfo("Creating rollback AppliedConfig...")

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

	// Load operator key
	privKey, _, err := loadOperatorKey(signKey)
	if err != nil {
		return fmt.Errorf("failed to load operator key: %w", err)
	}

	// In real implementation, would:
	// 1. Load original config to determine inverse actions
	// 2. Validate rollback is appropriate for original config
	// 3. Generate inverse action list
	printInfo("Loading original config: %s", originalConfig)
	printInfo("(In real implementation, would compute inverse actions)")

	// For MVP, create rollback config with placeholder actions
	now := time.Now()
	expires := now.Add(durationParsed)
	rollbackConfigID := fmt.Sprintf("rollback-%s-%d", originalConfig, now.Unix())

	config := controlplane.NewAppliedConfig(rollbackConfigID, now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{
		TestPlanID: fmt.Sprintf("rollback-of-%s", originalConfig),
		TestResultHashes: []string{},
	}
	config.TargetSelector.Roles = targetRoles
	config.TargetSelector.Regions = targetRegions
	config.TargetSelector.NodeIDs = targetNodes

	// Example inverse actions (in real implementation, derived from original)
	config.ConfigActions = []controlplane.ConfigAction{
		{
			Action:     "disable_dtn",
			Parameters: nil,
		},
		{
			Action: "set_behavior_profile",
			Parameters: map[string]interface{}{
				"profile": "baseline",
			},
		},
	}

	config.SafetyCaps = controlplane.SafetyCaps{
		MaxBandwidthMbps:    100,
		MaxConcurrentFlows:  50,
		MaxTestActivityRate: 10,
	}
	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "operator@example.com",
		DecisionRationale: fmt.Sprintf("ROLLBACK: %s", rationale),
	}

	// Sign rollback config
	if err := controlplane.SignAppliedConfig(config, privKey); err != nil {
		return fmt.Errorf("failed to sign rollback config: %w", err)
	}

	printSuccess("Rollback AppliedConfig created and signed")
	printInfo("Rollback Config ID: %s", config.AppliedConfigID)
	printInfo("Rolling back: %s", originalConfig)
	printInfo("Valid until: %s", config.ExpiresAt.Format(time.RFC3339))
	printInfo("Targets: %s", targets)
	printInfo("Inverse actions: %d", len(config.ConfigActions))
	printInfo("Rationale: %s", rationale)

	// Save rollback config
	outputFile := fmt.Sprintf("%s.json", config.AppliedConfigID)
	if err := saveAppliedConfig(config, outputFile); err != nil {
		return fmt.Errorf("failed to save rollback config: %w", err)
	}

	printSuccess("Rollback config saved to: %s", outputFile)
	printWarning("IMPORTANT: This rollback config must be distributed to target nodes")
	printInfo("Next step: Distribute via gossip or direct delivery, then verify with:")
	printInfo("  meshx-admin rollback verify --rollback-config %s --original-config %s",
		config.AppliedConfigID, originalConfig)

	return nil
}

func runRollbackRevoke(cmd *cobra.Command, args []string) error {
	printInfo("Revoking AppliedConfig: %s", revokeConfigID)

	// Load operator key
	privKey, _, err := loadOperatorKey(signKey)
	if err != nil {
		return fmt.Errorf("failed to load operator key: %w", err)
	}

	// In real implementation, would:
	// 1. Load original config to get target selector
	// 2. Create special "revoke" config with immediate effect
	// 3. Sign and distribute
	printInfo("(In real implementation, would load config and create revoke directive)")

	// For MVP, create revoke config
	now := time.Now()
	expires := now.Add(1 * time.Hour) // Revoke configs stay active for 1h to ensure propagation
	revokeConfigIDGen := fmt.Sprintf("revoke-%s-%d", revokeConfigID, now.Unix())

	config := controlplane.NewAppliedConfig(revokeConfigIDGen, now, expires)
	config.DerivedFrom = controlplane.DerivedFrom{
		TestPlanID: fmt.Sprintf("revoke-of-%s", revokeConfigID),
		TestResultHashes: []string{},
	}

	// Special revoke action (not in standard allowlist, handled specially by nodes)
	config.ConfigActions = []controlplane.ConfigAction{
		{
			Action: "revoke_config",
			Parameters: map[string]interface{}{
				"target_config_id": revokeConfigID,
			},
		},
	}

	config.OperatorMeta = controlplane.OperatorMeta{
		OperatorID:        "operator@example.com",
		DecisionRationale: fmt.Sprintf("REVOKE: %s", rationale),
	}

	// Sign revoke config
	if err := controlplane.SignAppliedConfig(config, privKey); err != nil {
		return fmt.Errorf("failed to sign revoke config: %w", err)
	}

	printSuccess("Revoke config created and signed")
	printInfo("Revoke Config ID: %s", config.AppliedConfigID)
	printInfo("Revoking: %s", revokeConfigID)
	printInfo("Rationale: %s", rationale)

	// Save revoke config
	outputFile := fmt.Sprintf("%s.json", config.AppliedConfigID)
	if err := saveAppliedConfig(config, outputFile); err != nil {
		return fmt.Errorf("failed to save revoke config: %w", err)
	}

	printSuccess("Revoke config saved to: %s", outputFile)
	printWarning("IMPORTANT: This revoke config must be distributed IMMEDIATELY")
	printInfo("Next step: Priority distribution to all target nodes")

	return nil
}

func runRollbackVerify(cmd *cobra.Command, args []string) error {
	printInfo("Verifying rollback completion...")
	printInfo("Rollback config: %s", rollbackConfigID)
	printInfo("Original config: %s", verifyOriginalConfig)

	// In real implementation, would:
	// 1. Query control plane for rollback config application status
	// 2. Query each target node for active config list
	// 3. Verify original config is no longer active
	// 4. Verify rollback actions were successfully applied
	// 5. Check node state matches expected baseline

	printInfo("(Not implemented in MVP - would query nodes for status)")
	printInfo("")
	printInfo("Would check:")
	printInfo("  ✓ All target nodes received rollback config")
	printInfo("  ✓ All nodes applied inverse actions successfully")
	printInfo("  ✓ Original config is no longer in active config list")
	printInfo("  ✓ Node state matches baseline expectations")
	printInfo("")
	printWarning("Manual verification required in MVP:")
	printInfo("  meshx-admin node inspect --node-id <node> --show-active-configs")

	return nil
}
