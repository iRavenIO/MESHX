package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/spf13/cobra"
)

var (
	// Global flags
	keyFile    string
	outputFile string

	// Command-specific flags
	nodeID    string
	role      string
	epoch     uint64
	notBefore int64
	notAfter  int64
	updatesDir string
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "admin-tool",
		Short: "MESHX Admin Tool - Manage overlay network administration",
		Long:  "CLI tool for generating admin keys, creating updates, and signing batches for MESHX overlay network",
	}

	// keygen command
	keygenCmd := &cobra.Command{
		Use:   "keygen",
		Short: "Generate a new admin Ed25519 keypair",
		RunE:  runKeygen,
	}
	keygenCmd.Flags().StringVarP(&outputFile, "output", "o", "admin.key", "Output file for private key")
	rootCmd.AddCommand(keygenCmd)

	// add-node command
	addNodeCmd := &cobra.Command{
		Use:   "add-node",
		Short: "Create an AddNode update",
		RunE:  runAddNode,
	}
	addNodeCmd.Flags().StringVar(&keyFile, "key", "admin.key", "Admin private key file")
	addNodeCmd.Flags().StringVar(&nodeID, "node-id", "", "Node ID (hex encoded)")
	addNodeCmd.Flags().StringVar(&role, "role", "relay", "Node role (client, relay, exit)")
	addNodeCmd.Flags().Uint64Var(&epoch, "epoch", 1, "Epoch number")
	addNodeCmd.Flags().Int64Var(&notBefore, "not-before", 0, "Not before timestamp (Unix seconds, 0 = now)")
	addNodeCmd.Flags().Int64Var(&notAfter, "not-after", 0, "Not after timestamp (Unix seconds, 0 = +1 year)")
	addNodeCmd.Flags().StringVarP(&outputFile, "out", "o", "add-node.json", "Output file")
	addNodeCmd.MarkFlagRequired("node-id")
	rootCmd.AddCommand(addNodeCmd)

	// revoke-node command
	revokeNodeCmd := &cobra.Command{
		Use:   "revoke-node",
		Short: "Create a RevokeNode update",
		RunE:  runRevokeNode,
	}
	revokeNodeCmd.Flags().StringVar(&keyFile, "key", "admin.key", "Admin private key file")
	revokeNodeCmd.Flags().StringVar(&nodeID, "node-id", "", "Node ID to revoke (hex encoded)")
	revokeNodeCmd.Flags().Uint64Var(&epoch, "epoch", 1, "Epoch number")
	revokeNodeCmd.Flags().Int64Var(&notBefore, "not-before", 0, "Not before timestamp (Unix seconds, 0 = now)")
	revokeNodeCmd.Flags().StringVarP(&outputFile, "out", "o", "revoke-node.json", "Output file")
	revokeNodeCmd.MarkFlagRequired("node-id")
	revokeNodeCmd.MarkFlagRequired("epoch")
	rootCmd.AddCommand(revokeNodeCmd)

	// sign-batch command
	signBatchCmd := &cobra.Command{
		Use:   "sign-batch",
		Short: "Sign a batch of updates (SUH)",
		RunE:  runSignBatch,
	}
	signBatchCmd.Flags().StringVar(&keyFile, "key", "admin.key", "Admin private key file")
	signBatchCmd.Flags().StringVar(&updatesDir, "updates", "updates/", "Directory containing update JSON files")
	signBatchCmd.Flags().StringVarP(&outputFile, "out", "o", "batch.json", "Output file")
	rootCmd.AddCommand(signBatchCmd)

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runKeygen(cmd *cobra.Command, args []string) error {
	key, err := crypto.GenerateIdentityKey()
	if err != nil {
		return fmt.Errorf("failed to generate key: %w", err)
	}

	// Save private key
	if err := os.WriteFile(outputFile, key.PrivateKey, 0600); err != nil {
		return fmt.Errorf("failed to write private key: %w", err)
	}

	// Save public key
	pubFile := outputFile + ".pub"
	pubHex := hex.EncodeToString(key.PublicKey)
	if err := os.WriteFile(pubFile, []byte(pubHex), 0644); err != nil {
		return fmt.Errorf("failed to write public key: %w", err)
	}

	// Compute and display NodeID
	nodeID := crypto.DeriveNodeID(key.PublicKey)

	fmt.Printf("Admin keypair generated successfully:\n")
	fmt.Printf("  Private key: %s (keep this secret!)\n", outputFile)
	fmt.Printf("  Public key:  %s\n", pubFile)
	fmt.Printf("  Public key (hex): %s\n", pubHex)
	fmt.Printf("  Admin NodeID: %s\n", hex.EncodeToString(nodeID[:]))
	fmt.Printf("\nDistribute the public key to all nodes for signature verification.\n")

	return nil
}

func runAddNode(cmd *cobra.Command, args []string) error {
	// Load admin private key
	privKey, err := loadPrivateKey(keyFile)
	if err != nil {
		return err
	}

	// Parse NodeID
	nodeIDBytes, err := hex.DecodeString(nodeID)
	if err != nil {
		return fmt.Errorf("invalid node-id hex: %w", err)
	}
	if len(nodeIDBytes) != 32 {
		return fmt.Errorf("node-id must be 32 bytes (64 hex chars)")
	}
	var nid crypto.NodeID
	copy(nid[:], nodeIDBytes)

	// Validate role
	if role != "client" && role != "relay" && role != "exit" {
		return fmt.Errorf("invalid role: %s (must be client, relay, or exit)", role)
	}

	// Set timestamps
	var nb, na time.Time
	if notBefore == 0 {
		nb = time.Now()
	} else {
		nb = time.Unix(notBefore, 0)
	}
	if notAfter == 0 {
		na = time.Now().Add(365 * 24 * time.Hour)
	} else {
		na = time.Unix(notAfter, 0)
	}

	// Create AddNode update
	payload := &controlplane.AddNodePayload{
		NodeID: nid,
		Role:   role,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal payload: %w", err)
	}

	update := &controlplane.AdminUpdate{
		Proto:     1,
		Type:      controlplane.UpdateTypeAddNode,
		Epoch:     epoch,
		NotBefore: nb,
		NotAfter:  na,
		Payload:   payloadBytes,
	}

	// Sign update
	if err := controlplane.SignUpdate(privKey, update); err != nil {
		return fmt.Errorf("failed to sign update: %w", err)
	}

	// Write to file
	data, err := json.MarshalIndent(update, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal update: %w", err)
	}

	if err := os.WriteFile(outputFile, data, 0644); err != nil {
		return fmt.Errorf("failed to write output: %w", err)
	}

	fmt.Printf("AddNode update created successfully:\n")
	fmt.Printf("  File: %s\n", outputFile)
	fmt.Printf("  NodeID: %s\n", nodeID)
	fmt.Printf("  Role: %s\n", role)
	fmt.Printf("  Epoch: %d\n", epoch)
	fmt.Printf("  Valid: %s to %s\n", nb.Format(time.RFC3339), na.Format(time.RFC3339))

	return nil
}

func runRevokeNode(cmd *cobra.Command, args []string) error {
	// Load admin private key
	privKey, err := loadPrivateKey(keyFile)
	if err != nil {
		return err
	}

	// Parse NodeID
	nodeIDBytes, err := hex.DecodeString(nodeID)
	if err != nil {
		return fmt.Errorf("invalid node-id hex: %w", err)
	}
	if len(nodeIDBytes) != 32 {
		return fmt.Errorf("node-id must be 32 bytes (64 hex chars)")
	}
	var nid crypto.NodeID
	copy(nid[:], nodeIDBytes)

	// Set timestamps
	var nb time.Time
	if notBefore == 0 {
		nb = time.Now()
	} else {
		nb = time.Unix(notBefore, 0)
	}

	// Create RevokeNode update
	payload := &controlplane.RevokeNodePayload{
		NodeID: nid,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal payload: %w", err)
	}

	update := &controlplane.AdminUpdate{
		Proto:     1,
		Type:      controlplane.UpdateTypeRevokeNode,
		Epoch:     epoch,
		NotBefore: nb,
		NotAfter:  time.Time{}, // Revocations don't expire (zero time)
		Payload:   payloadBytes,
	}

	// Sign update
	if err := controlplane.SignUpdate(privKey, update); err != nil {
		return fmt.Errorf("failed to sign update: %w", err)
	}

	// Write to file
	data, err := json.MarshalIndent(update, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal update: %w", err)
	}

	if err := os.WriteFile(outputFile, data, 0644); err != nil {
		return fmt.Errorf("failed to write output: %w", err)
	}

	fmt.Printf("RevokeNode update created successfully:\n")
	fmt.Printf("  File: %s\n", outputFile)
	fmt.Printf("  NodeID: %s\n", nodeID)
	fmt.Printf("  Epoch: %d\n", epoch)
	fmt.Printf("  Effective: %s\n", nb.Format(time.RFC3339))

	return nil
}

func runSignBatch(cmd *cobra.Command, args []string) error {
	// Load admin private key
	privKey, err := loadPrivateKey(keyFile)
	if err != nil {
		return err
	}

	// Load all updates from directory
	entries, err := os.ReadDir(updatesDir)
	if err != nil {
		return fmt.Errorf("failed to read updates directory: %w", err)
	}

	var updates []*controlplane.AdminUpdate
	var epochMin, epochMax uint64 = ^uint64(0), 0

	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		path := filepath.Join(updatesDir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", path, err)
		}

		var update controlplane.AdminUpdate
		if err := json.Unmarshal(data, &update); err != nil {
			return fmt.Errorf("failed to parse %s: %w", path, err)
		}

		updates = append(updates, &update)

		if update.Epoch < epochMin {
			epochMin = update.Epoch
		}
		if update.Epoch > epochMax {
			epochMax = update.Epoch
		}
	}

	if len(updates) == 0 {
		return fmt.Errorf("no updates found in %s", updatesDir)
	}

	// Compute Merkle root (simplified - just hash all update IDs)
	merkleRoot := make([]byte, 32)
	for _, update := range updates {
		updateID, err := controlplane.ComputeUpdateID(update)
		if err != nil {
			return fmt.Errorf("failed to compute update ID: %w", err)
		}
		for i := 0; i < 32; i++ {
			merkleRoot[i] ^= updateID[i]
		}
	}

	// Create batch
	batch := &controlplane.AdminBatch{
		BatchID:    fmt.Sprintf("batch-%d", time.Now().Unix()),
		EpochMin:   epochMin,
		EpochMax:   epochMax,
		MerkleRoot: merkleRoot,
		Timestamp:  time.Now(),
	}

	// Sign batch
	canonical, err := controlplane.CanonicalEncodeBatch(batch)
	if err != nil {
		return fmt.Errorf("failed to encode batch: %w", err)
	}
	batch.Signature = ed25519.Sign(privKey, canonical)

	// Write batch
	data, err := json.MarshalIndent(batch, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal batch: %w", err)
	}

	if err := os.WriteFile(outputFile, data, 0644); err != nil {
		return fmt.Errorf("failed to write output: %w", err)
	}

	fmt.Printf("Batch (SUH) signed successfully:\n")
	fmt.Printf("  File: %s\n", outputFile)
	fmt.Printf("  Batch ID: %s\n", batch.BatchID)
	fmt.Printf("  Updates: %d\n", len(updates))
	fmt.Printf("  Epoch range: %d-%d\n", epochMin, epochMax)
	fmt.Printf("  Merkle root: %x\n", merkleRoot)

	return nil
}

func loadPrivateKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read private key: %w", err)
	}

	if len(data) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("invalid private key size: %d (expected %d)", len(data), ed25519.PrivateKeySize)
	}

	return ed25519.PrivateKey(data), nil
}
