package cli

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip"
)

var (
	addNodeKeyFile   string
	addNodeFile string
	addNodeEpoch     uint64
	addNodeRole      string
	addNodePublicKey string
	addNodeRegion    string
	addNodeASN       string
	addNodeBandwidth uint64
	addNodeNotes     string
)

var addNodeCmd = &cobra.Command{
	Use:   "add-node",
	Short: "Create an AddNode artifact to authorize a new node",
	Long: `Create a signed AddNode artifact to authorize a new node to join the network.

The artifact includes:
  - Node ID (derived from public key)
  - Node role (client, relay, or exit)
  - Geographic region and ASN (for diversity)
  - Optional bandwidth limit
  - Optional notes (operator name, contact, etc.)

The artifact is signed with the admin private key and saved to a file.
Distribute the artifact to seed nodes or include in bootstrap bundles.

Example:
  # Add a relay node
  meshx-admin add-node \
    --key admin.key \
    --epoch 1 \
    --public-key <hex> \
    --role relay \
    --region us-west-1 \
    --asn AS12345 \
    --bandwidth 1000000000 \
    --notes "Relay operated by Alice" \
    --output add-node-1.json

  # Add an exit node
  meshx-admin add-node \
    --key admin.key \
    --epoch 2 \
    --public-key <hex> \
    --role exit \
    --region eu-central-1 \
    --asn AS67890 \
    --output add-node-2.json
`,
	RunE: runAddNode,
}

func init() {
	rootCmd.AddCommand(addNodeCmd)

	addNodeCmd.Flags().StringVarP(&addNodeKeyFile, "key", "k", "", "admin private key file (required)")
	addNodeCmd.Flags().StringVar(&addNodeFile, "file", "add-node.json", "output artifact file")
	addNodeCmd.Flags().Uint64VarP(&addNodeEpoch, "epoch", "e", 1, "artifact epoch (monotonically increasing)")
	addNodeCmd.Flags().StringVarP(&addNodeRole, "role", "r", "", "node role: client, relay, or exit (required)")
	addNodeCmd.Flags().StringVarP(&addNodePublicKey, "public-key", "p", "", "node Ed25519 public key (hex, required)")
	addNodeCmd.Flags().StringVar(&addNodeRegion, "region", "", "geographic region (e.g., us-west-1)")
	addNodeCmd.Flags().StringVar(&addNodeASN, "asn", "", "autonomous system number (e.g., AS12345)")
	addNodeCmd.Flags().Uint64VarP(&addNodeBandwidth, "bandwidth", "b", 0, "max bandwidth in bytes/sec (0 = unlimited)")
	addNodeCmd.Flags().StringVarP(&addNodeNotes, "notes", "n", "", "human-readable notes (operator, contact, etc.)")

	addNodeCmd.MarkFlagRequired("key")
	addNodeCmd.MarkFlagRequired("role")
	addNodeCmd.MarkFlagRequired("public-key")
}

func runAddNode(cmd *cobra.Command, args []string) error {
	printVerbose("Creating AddNode artifact...")

	// Load admin key
	printVerbose("Loading admin key from %s", addNodeKeyFile)
	keyBytes, err := os.ReadFile(addNodeKeyFile)
	if err != nil {
		return fmt.Errorf("failed to read admin key: %w", err)
	}

	admin, err := core.LoadAdminIdentity(keyBytes)
	if err != nil {
		return fmt.Errorf("failed to load admin identity: %w", err)
	}

	printVerbose("Admin key ID: %s", admin.KeyID().String())

	// Parse role
	role, err := core.ParseNodeRole(addNodeRole)
	if err != nil {
		return fmt.Errorf("invalid role: %w", err)
	}

	// Parse public key
	publicKeyBytes, err := hex.DecodeString(addNodePublicKey)
	if err != nil {
		return fmt.Errorf("invalid public key (must be hex): %w", err)
	}

	if len(publicKeyBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid public key length: expected %d bytes, got %d",
			ed25519.PublicKeySize, len(publicKeyBytes))
	}

	publicKey := ed25519.PublicKey(publicKeyBytes)

	// Derive node ID from public key
	var nodeID gossip.NodeID
	copy(nodeID[:], publicKey)

	printVerbose("Node ID: %s", hex.EncodeToString(nodeID[:]))

	// Create payload
	payload := &core.AddNodePayload{
		NodeID:       nodeID,
		PublicKey:    publicKey,
		Role:         role,
		RegionTag:    addNodeRegion,
		ASNTag:       addNodeASN,
		MaxBandwidth: addNodeBandwidth,
		Notes:        addNodeNotes,
	}

	// Encode payload
	payloadBytes, err := core.EncodeAddNodePayload(payload)
	if err != nil {
		return fmt.Errorf("failed to encode payload: %w", err)
	}

	// Create artifact
	artifact := core.NewArtifact(core.ArtifactTypeAddNode, addNodeEpoch, payloadBytes)

	// Sign artifact
	if err := artifact.Sign(admin); err != nil {
		return fmt.Errorf("failed to sign artifact: %w", err)
	}

	printVerbose("Artifact signed successfully")

	// Validate artifact
	if err := artifact.Validate(); err != nil {
		return fmt.Errorf("artifact validation failed: %w", err)
	}

	printVerbose("Artifact validation passed")

	// Serialize artifact
	serialized, err := core.SerializeArtifact(artifact)
	if err != nil {
		return fmt.Errorf("failed to serialize artifact: %w", err)
	}

	// Save to file
	if err := os.WriteFile(addNodeFile, serialized, 0644); err != nil {
		return fmt.Errorf("failed to write output file: %w", err)
	}

	// Also save JSON representation for readability
	if outputFormat == "json" {
		jsonOutput := map[string]interface{}{
			"type":      "AddNode",
			"epoch":     artifact.Epoch,
			"timestamp": artifact.Timestamp.UTC().Format("2006-01-02T15:04:05Z"),
			"node_id":   hex.EncodeToString(nodeID[:]),
			"role":      role.String(),
			"region":    addNodeRegion,
			"asn":       addNodeASN,
			"bandwidth": addNodeBandwidth,
			"notes":     addNodeNotes,
			"artifact_id": artifact.ID().String(),
			"file":      addNodeFile,
		}

		jsonBytes, _ := json.MarshalIndent(jsonOutput, "", "  ")
		fmt.Println(string(jsonBytes))
	} else {
		printSuccess("AddNode artifact created")
		fmt.Printf("\nArtifact ID: %s\n", artifact.ID().String())
		fmt.Printf("Epoch:       %d\n", artifact.Epoch)
		fmt.Printf("Node ID:     %s\n", hex.EncodeToString(nodeID[:]))
		fmt.Printf("Role:        %s\n", role.String())
		if addNodeRegion != "" {
			fmt.Printf("Region:      %s\n", addNodeRegion)
		}
		if addNodeASN != "" {
			fmt.Printf("ASN:         %s\n", addNodeASN)
		}
		if addNodeBandwidth > 0 {
			fmt.Printf("Bandwidth:   %d bytes/sec\n", addNodeBandwidth)
		}
		if addNodeNotes != "" {
			fmt.Printf("Notes:       %s\n", addNodeNotes)
		}
		fmt.Printf("File:        %s\n", addNodeFile)
	}

	return nil
}
