package cli

import (
	"encoding/hex"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/iRavenIO/MESHX/admin/core"
)

var (
	inspectKeyFile   string
	inspectPublicOnly bool
)

var inspectKeyCmd = &cobra.Command{
	Use:   "inspect-key",
	Short: "Inspect an admin key file",
	Long: `Display information about an admin key file.

Shows:
  - Key ID (first 8 bytes of public key, hex-encoded)
  - Public key (full 32-byte Ed25519 public key, hex-encoded)
  - Key type (private or public-only)

This command never displays the private key itself.
Use --public to inspect a public-only key file.

Example:
  meshx-admin inspect-key --key admin.key
  meshx-admin inspect-key --key admin.pub --public
`,
	RunE: runInspectKey,
}

func init() {
	rootCmd.AddCommand(inspectKeyCmd)

	inspectKeyCmd.Flags().StringVarP(&inspectKeyFile, "key", "k", "", "admin key file (required)")
	inspectKeyCmd.Flags().BoolVarP(&inspectPublicOnly, "public", "p", false, "inspect public-only key file")
	inspectKeyCmd.MarkFlagRequired("key")
}

func runInspectKey(cmd *cobra.Command, args []string) error {
	printVerbose("Reading key file: %s", inspectKeyFile)

	// Read key file
	keyBytes, err := os.ReadFile(inspectKeyFile)
	if err != nil {
		return fmt.Errorf("failed to read key file: %w", err)
	}

	var keyID core.KeyID
	var publicKey []byte
	var keyType string

	if inspectPublicOnly {
		// Load as public key
		pubKey, err := core.LoadAdminPublicKey(keyBytes)
		if err != nil {
			return fmt.Errorf("failed to load public key: %w", err)
		}

		keyID = pubKey.KeyID()
		publicKey = pubKey.Bytes()
		keyType = "public-only"
	} else {
		// Load as private key
		admin, err := core.LoadAdminIdentity(keyBytes)
		if err != nil {
			return fmt.Errorf("failed to load private key: %w", err)
		}

		keyID = admin.KeyID()
		publicKey = admin.PublicKey
		keyType = "private"
	}

	publicKeyHex := hex.EncodeToString(publicKey)

	if outputFormat == "json" {
		fmt.Printf(`{
  "key_id": "%s",
  "public_key": "%s",
  "key_type": "%s",
  "file": "%s"
}
`, keyID.String(), publicKeyHex, keyType, inspectKeyFile)
	} else {
		fmt.Printf("Key ID:     %s\n", keyID.String())
		fmt.Printf("Public Key: %s\n", publicKeyHex)
		fmt.Printf("Key Type:   %s\n", keyType)
		fmt.Printf("File:       %s\n", inspectKeyFile)
	}

	return nil
}
