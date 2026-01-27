package cli

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip"
)

var (
	revokeNodeKeyFile    string
	revokeNodeFile string
	revokeNodeEpoch      uint64
	revokeNodeID         string
	revokeNodeReason     string
)

var revokeNodeCmd = &cobra.Command{
	Use:   "revoke-node",
	Short: "Create a RevokeNode artifact to remove a node from the network",
	Long: `Create a signed RevokeNode artifact to revoke a node's authorization.

Revocation is irreversible and immediate once propagated via gossip.
All peers will reject connections from the revoked node.

Reasons for revocation:
  - Key compromise (node's private key leaked)
  - Operator request (node owner wants to leave network)
  - Malicious behavior (detected attack or abuse)
  - Operational issue (node misconfigured or unstable)

IMPORTANT: Always include a clear reason for audit purposes.

Example:
  # Revoke a compromised node
  meshx-admin revoke-node \
    --key admin.key \
    --epoch 10 \
    --node-id <hex> \
    --reason "Private key compromised, detected unauthorized access" \
    --output revoke-node-10.json

  # Revoke on operator request
  meshx-admin revoke-node \
    --key admin.key \
    --epoch 11 \
    --node-id <hex> \
    --reason "Operator requested removal" \
    --output revoke-node-11.json
`,
	RunE: runRevokeNode,
}

func init() {
	rootCmd.AddCommand(revokeNodeCmd)

	revokeNodeCmd.Flags().StringVarP(&revokeNodeKeyFile, "key", "k", "", "admin private key file (required)")
	revokeNodeCmd.Flags().StringVar(&revokeNodeFile, "file", "revoke-node.json", "output artifact file")
	revokeNodeCmd.Flags().Uint64VarP(&revokeNodeEpoch, "epoch", "e", 1, "artifact epoch (monotonically increasing)")
	revokeNodeCmd.Flags().StringVar(&revokeNodeID, "node-id", "", "node ID to revoke (hex, required)")
	revokeNodeCmd.Flags().StringVarP(&revokeNodeReason, "reason", "r", "", "revocation reason (required for audit)")

	revokeNodeCmd.MarkFlagRequired("key")
	revokeNodeCmd.MarkFlagRequired("node-id")
	revokeNodeCmd.MarkFlagRequired("reason")
}

func runRevokeNode(cmd *cobra.Command, args []string) error {
	printVerbose("Creating RevokeNode artifact...")

	// Load admin key
	printVerbose("Loading admin key from %s", revokeNodeKeyFile)
	keyBytes, err := os.ReadFile(revokeNodeKeyFile)
	if err != nil {
		return fmt.Errorf("failed to read admin key: %w", err)
	}

	admin, err := core.LoadAdminIdentity(keyBytes)
	if err != nil {
		return fmt.Errorf("failed to load admin identity: %w", err)
	}

	printVerbose("Admin key ID: %s", admin.KeyID().String())

	// Parse node ID
	nodeIDBytes, err := hex.DecodeString(revokeNodeID)
	if err != nil {
		return fmt.Errorf("invalid node ID (must be hex): %w", err)
	}

	if len(nodeIDBytes) != 32 {
		return fmt.Errorf("invalid node ID length: expected 32 bytes, got %d", len(nodeIDBytes))
	}

	var nodeID gossip.NodeID
	copy(nodeID[:], nodeIDBytes)

	printVerbose("Node ID: %s", hex.EncodeToString(nodeID[:]))

	// Validate reason is provided
	if revokeNodeReason == "" {
		return fmt.Errorf("revocation reason is required for audit purposes")
	}

	// Create payload
	payload := &core.RevokeNodePayload{
		NodeID: nodeID,
		Reason: revokeNodeReason,
	}

	// Encode payload
	payloadBytes, err := core.EncodeRevokeNodePayload(payload)
	if err != nil {
		return fmt.Errorf("failed to encode payload: %w", err)
	}

	// Create artifact
	artifact := core.NewArtifact(core.ArtifactTypeRevokeNode, revokeNodeEpoch, payloadBytes)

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
	if err := os.WriteFile(revokeNodeFile, serialized, 0644); err != nil {
		return fmt.Errorf("failed to write output file: %w", err)
	}

	// Output
	if outputFormat == "json" {
		jsonOutput := map[string]interface{}{
			"type":        "RevokeNode",
			"epoch":       artifact.Epoch,
			"timestamp":   artifact.Timestamp.UTC().Format("2006-01-02T15:04:05Z"),
			"node_id":     hex.EncodeToString(nodeID[:]),
			"reason":      revokeNodeReason,
			"artifact_id": artifact.ID().String(),
			"file":        revokeNodeFile,
		}

		jsonBytes, _ := json.MarshalIndent(jsonOutput, "", "  ")
		fmt.Println(string(jsonBytes))
	} else {
		printSuccess("RevokeNode artifact created")
		fmt.Printf("\nArtifact ID: %s\n", artifact.ID().String())
		fmt.Printf("Epoch:       %d\n", artifact.Epoch)
		fmt.Printf("Node ID:     %s\n", hex.EncodeToString(nodeID[:]))
		fmt.Printf("Reason:      %s\n", revokeNodeReason)
		fmt.Printf("File:        %s\n", revokeNodeFile)
		fmt.Printf("\nWARNING: This revocation is irreversible once propagated.\n")
	}

	return nil
}
