package cli

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/iRavenIO/MESHX/admin/core"
)

var (
	verifyArtifactKeyFile  string
	verifyArtifactFile     string
)

var verifyArtifactCmd = &cobra.Command{
	Use:   "verify-artifact",
	Short: "Verify an artifact's signature and validity",
	Long: `Verify that an artifact:
  - Has a valid Ed25519 signature
  - Is signed by the expected admin key
  - Passes all validation checks (epoch, timestamp, payload)

This command does NOT check:
  - Epoch monotonicity (requires admin state)
  - Node authorization status (requires network state)

Use this to verify artifacts before distributing them to the network.

Example:
  # Verify with admin public key
  meshx-admin verify-artifact --key admin.pub --artifact add-node-1.json

  # Verify with admin private key
  meshx-admin verify-artifact --key admin.key --artifact revoke-node-10.json
`,
	RunE: runVerifyArtifact,
}

func init() {
	rootCmd.AddCommand(verifyArtifactCmd)

	verifyArtifactCmd.Flags().StringVarP(&verifyArtifactKeyFile, "key", "k", "", "admin key file (public or private, required)")
	verifyArtifactCmd.Flags().StringVarP(&verifyArtifactFile, "artifact", "a", "", "artifact file to verify (required)")

	verifyArtifactCmd.MarkFlagRequired("key")
	verifyArtifactCmd.MarkFlagRequired("artifact")
}

func runVerifyArtifact(cmd *cobra.Command, args []string) error {
	printVerbose("Verifying artifact: %s", verifyArtifactFile)

	// Read artifact file
	artifactBytes, err := os.ReadFile(verifyArtifactFile)
	if err != nil {
		return fmt.Errorf("failed to read artifact file: %w", err)
	}

	// Deserialize artifact
	artifact, err := core.DeserializeArtifact(artifactBytes)
	if err != nil {
		return fmt.Errorf("failed to deserialize artifact: %w", err)
	}

	printVerbose("Artifact type: %s, epoch: %d", artifact.Type.String(), artifact.Epoch)

	// Validate artifact
	if err := artifact.Validate(); err != nil {
		return fmt.Errorf("artifact validation failed: %w", err)
	}

	printVerbose("Artifact validation passed")

	// Load admin key (try public first, then private)
	keyBytes, err := os.ReadFile(verifyArtifactKeyFile)
	if err != nil {
		return fmt.Errorf("failed to read key file: %w", err)
	}

	var adminPubKey *core.AdminPublicKey

	// Try loading as public key first
	if pubKey, err := core.LoadAdminPublicKey(keyBytes); err == nil {
		adminPubKey = pubKey
		printVerbose("Loaded admin public key")
	} else {
		// Try loading as private key
		admin, err := core.LoadAdminIdentity(keyBytes)
		if err != nil {
			return fmt.Errorf("failed to load key (tried both public and private): %w", err)
		}
		adminPubKey = admin.PublicOnly()
		printVerbose("Loaded admin private key (using public portion)")
	}

	printVerbose("Admin key ID: %s", adminPubKey.KeyID().String())

	// Verify signature
	if err := artifact.Verify(adminPubKey); err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}

	printVerbose("Signature verification passed")

	// Decode payload based on type
	var payloadSummary map[string]interface{}

	switch artifact.Type {
	case core.ArtifactTypeAddNode:
		payload, err := core.DecodeAddNodePayload(artifact.Payload)
		if err != nil {
			return fmt.Errorf("failed to decode AddNode payload: %w", err)
		}
		payloadSummary = map[string]interface{}{
			"node_id":       hex.EncodeToString(payload.NodeID[:]),
			"role":          payload.Role.String(),
			"region":        payload.RegionTag,
			"asn":           payload.ASNTag,
			"max_bandwidth": payload.MaxBandwidth,
			"notes":         payload.Notes,
		}

	case core.ArtifactTypeRevokeNode:
		payload, err := core.DecodeRevokeNodePayload(artifact.Payload)
		if err != nil {
			return fmt.Errorf("failed to decode RevokeNode payload: %w", err)
		}
		payloadSummary = map[string]interface{}{
			"node_id": hex.EncodeToString(payload.NodeID[:]),
			"reason":  payload.Reason,
		}

	case core.ArtifactTypeUpdatePolicy:
		payload, err := core.DecodeUpdatePolicyPayload(artifact.Payload)
		if err != nil {
			return fmt.Errorf("failed to decode UpdatePolicy payload: %w", err)
		}
		payloadSummary = map[string]interface{}{
			"policy_key":   payload.PolicyKey,
			"policy_value": hex.EncodeToString(payload.PolicyValue),
			"description":  payload.Description,
		}

	default:
		payloadSummary = map[string]interface{}{
			"payload_size": len(artifact.Payload),
		}
	}

	// Output
	if outputFormat == "json" {
		jsonOutput := map[string]interface{}{
			"valid":       true,
			"type":        artifact.Type.String(),
			"epoch":       artifact.Epoch,
			"timestamp":   artifact.Timestamp.UTC().Format("2006-01-02T15:04:05Z"),
			"artifact_id": artifact.ID().String(),
			"admin_key_id": adminPubKey.KeyID().String(),
			"payload":     payloadSummary,
		}

		jsonBytes, _ := json.MarshalIndent(jsonOutput, "", "  ")
		fmt.Println(string(jsonBytes))
	} else {
		printSuccess("Artifact is valid")
		fmt.Printf("\nType:         %s\n", artifact.Type.String())
		fmt.Printf("Artifact ID:  %s\n", artifact.ID().String())
		fmt.Printf("Epoch:        %d\n", artifact.Epoch)
		fmt.Printf("Timestamp:    %s\n", artifact.Timestamp.UTC().Format("2006-01-02 15:04:05 UTC"))
		fmt.Printf("Signed by:    %s\n", adminPubKey.KeyID().String())

		fmt.Printf("\nPayload:\n")
		for k, v := range payloadSummary {
			fmt.Printf("  %s: %v\n", k, v)
		}
	}

	return nil
}
