package cli

import (
	"encoding/hex"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/iRavenIO/MESHX/admin/core"
)

var (
	keygenFile  string
	keygenForce bool
)

var keygenCmd = &cobra.Command{
	Use:   "keygen",
	Short: "Generate a new admin key",
	Long: `Generate a new Ed25519 admin keypair for signing MESHX artifacts.

The private key is saved to the specified file with restrictive permissions (0600).
The public key can be extracted using 'meshx-admin inspect-key'.

WARNING: The admin key is the root of trust for the MESHX network.
         Store it securely (ideally on a hardware key or offline device).
         If compromised, use 'meshx-admin rotate-key' immediately.

Security Best Practices:
  - Store the key offline (USB drive, hardware key)
  - Use strong filesystem encryption
  - Set file permissions to 0600 (owner read/write only)
  - Never transmit the private key over the network
  - Maintain offline backups in secure locations

Example:
  meshx-admin keygen --output admin.key
  meshx-admin keygen --output /secure/usb/admin.key --force
`,
	RunE: runKeygen,
}

func init() {
	rootCmd.AddCommand(keygenCmd)

	keygenCmd.Flags().StringVarP(&keygenFile, "file", "f", "admin.key", "output file for private key")
	keygenCmd.Flags().BoolVar(&keygenForce, "force", false, "overwrite existing key file")
}

func runKeygen(cmd *cobra.Command, args []string) error {
	printVerbose("Generating new admin key...")

	// Check if file exists
	if _, err := os.Stat(keygenFile); err == nil && !keygenForce {
		return fmt.Errorf("key file already exists: %s (use --force to overwrite)", keygenFile)
	}

	// Generate key
	admin, err := core.GenerateAdminKey()
	if err != nil {
		return fmt.Errorf("failed to generate key: %w", err)
	}

	printVerbose("Key generated successfully")

	// Save to file with restrictive permissions
	keyBytes := admin.Bytes()
	if err := os.WriteFile(keygenFile, keyBytes, 0600); err != nil {
		return fmt.Errorf("failed to write key file: %w", err)
	}

	printVerbose("Key saved to %s with permissions 0600", keygenFile)

	// Display key info
	keyID := admin.KeyID()
	publicKeyHex := hex.EncodeToString(admin.PublicKey)

	if outputFormat == "json" {
		fmt.Printf(`{
  "key_id": "%s",
  "public_key": "%s",
  "file": "%s"
}
`, keyID.String(), publicKeyHex, keygenFile)
	} else {
		printSuccess("Admin key generated")
		fmt.Printf("\nKey ID:     %s\n", keyID.String())
		fmt.Printf("Public Key: %s\n", publicKeyHex)
		fmt.Printf("File:       %s\n", keygenFile)
		fmt.Printf("\nWARNING: Keep this key secure! It is the root of trust for your MESHX network.\n")
	}

	return nil
}
