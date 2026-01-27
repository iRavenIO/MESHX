package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	// Global flags
	cfgFile    string
	outputFormat string
	verbose    bool
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "meshx-admin",
	Short: "MESHX Admin Tooling - Offline-first network governance",
	Long: `meshx-admin is the administrative tool for MESHX network governance.

It provides offline-first commands for:
  - Node admission (add-node)
  - Node revocation (revoke-node)
  - Bootstrap material generation (create-bootstrap)
  - Emergency operations (rotate-key)
  - Audit log management (audit-log)

All operations are cryptographically signed and produce auditable artifacts.
The network operates independently of admin tooling - this is governance only.

Security Model:
  - Ed25519 signatures (128-bit security)
  - Deterministic canonical encoding
  - Hash-chained audit log
  - Offline-first by design

Examples:
  # Generate new admin key
  meshx-admin keygen --output admin.key

  # Add a new relay node
  meshx-admin add-node --key admin.key --node-id <id> --role relay --region us-west-1

  # Revoke a compromised node
  meshx-admin revoke-node --key admin.key --node-id <id> --reason "key compromise"

  # Verify an artifact
  meshx-admin verify-artifact --key admin.pub --artifact add-node.json

  # Display audit log
  meshx-admin audit-log --log audit.log

For more information: https://github.com/iRavenIO/MESHX
`,
	SilenceUsage:  true,
	SilenceErrors: true,
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() error {
	return rootCmd.Execute()
}

func init() {
	// Global flags
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default: $HOME/.meshx-admin.yaml)")
	rootCmd.PersistentFlags().StringVarP(&outputFormat, "output", "o", "json", "output format (json|human)")
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "verbose output")
}

// Helper functions for CLI commands

// exitError prints an error and exits with code 1
func exitError(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "Error: "+format+"\n", args...)
	os.Exit(1)
}

// printVerbose prints verbose output if --verbose flag is set
func printVerbose(format string, args ...interface{}) {
	if verbose {
		fmt.Fprintf(os.Stderr, "[VERBOSE] "+format+"\n", args...)
	}
}

// printSuccess prints a success message
func printSuccess(format string, args ...interface{}) {
	fmt.Fprintf(os.Stdout, "✓ "+format+"\n", args...)
}
