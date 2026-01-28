package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	// Global flags
	verbose bool
	debug   bool
)

var rootCmd = &cobra.Command{
	Use:   "meshx-admin",
	Short: "MESHX Phase 7 Crisis Operations CLI",
	Long: `meshx-admin: Operator control surface for MESHX crisis mode.

This tool provides explicit, auditable control over the crisis decision loop:
  • Issue signed TestPlans to selected nodes
  • Collect and verify encrypted reports
  • Generate signed AppliedConfigs based on evidence
  • Control enforcement and monitor application status
  • Handle rollback and revocation

Philosophy:
  • No implicit actions - every operation is explicit
  • No hidden defaults - all parameters must be specified
  • No unsigned operations - all actions are cryptographically signed
  • Operator mistakes fail loudly, not silently

Examples:
  # Issue a test plan
  meshx-admin testplan issue --targets role:client,region:IR \
    --tests TEST_EXIT_PROBE_HTTPS --duration 12h \
    --rationale "Investigating reported blocking" \
    --sign-key operator.key

  # Review aggregated results
  meshx-admin reports aggregate --plan-id plan-001

  # Issue applied config based on evidence
  meshx-admin config issue --from-testplan plan-001 \
    --targets role:client,region:IR \
    --actions enable_dtn,adjust_chunk_size:8 \
    --duration 24h \
    --rationale "88% blocking detected, enable DTN" \
    --sign-key operator.key

  # Rollback a config
  meshx-admin rollback --config-id config-001 \
    --rationale "Excessive queue growth observed" \
    --sign-key operator.key

For more information: docs/PHASE_7_CRISIS_DECISION_FLOW.md`,
	Version: "1.0.0-phase7",
}

// Execute runs the root command
func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "Verbose output")
	rootCmd.PersistentFlags().BoolVar(&debug, "debug", false, "Debug output")

	// Add subcommands
	rootCmd.AddCommand(enrollCmd)    // Phase 8: Secure enrollment
	rootCmd.AddCommand(testplanCmd)
	rootCmd.AddCommand(reportsCmd)
	rootCmd.AddCommand(configCmd)
	rootCmd.AddCommand(rollbackCmd)
	rootCmd.AddCommand(nodeCmd)
}

// Output helpers
func printSuccess(message string, args ...interface{}) {
	fmt.Fprintf(os.Stdout, "✓ "+message+"\n", args...)
}

func printError(message string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "✗ "+message+"\n", args...)
}

func printInfo(message string, args ...interface{}) {
	fmt.Fprintf(os.Stdout, "  "+message+"\n", args...)
}

func printWarning(message string, args ...interface{}) {
	fmt.Fprintf(os.Stdout, "⚠ "+message+"\n", args...)
}
