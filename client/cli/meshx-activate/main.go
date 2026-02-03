// Command meshx-activate is the standalone CLI for MESHX node activation.
//
// This binary is the operator's interface for managing the activation
// lifecycle of admin-signed artifacts on a node.
//
// Every command is offline. No network access. No background processes.
// Artifacts must be explicitly ingested and explicitly activated.
//
// Commands:
//
//	meshx-activate ingest <artifact.json>           — Ingest a signed artifact (6-stage verification)
//	meshx-activate activate <intent_hash> --operator <id> — Activate a staged artifact
//	meshx-activate status [--json]                  — Show staged and activated artifacts
//	meshx-activate remove-old-key <hex> --operator <id> — Remove retired key after grace period
//	meshx-activate verify <artifact.json>           — Verify artifact without ingesting
//
// Security:
//
//	No artifact is ever applied without explicit activate command.
//	All operations are deterministic and auditable.
//	No network access. No background processes.
package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/activation"
	"github.com/iRavenIO/MESHX/client/admin"
)

// OutputFormat controls CLI output rendering.
type OutputFormat int

const (
	FormatHuman OutputFormat = iota
	FormatJSON
)

// CLIConfig holds parsed command-line configuration.
type CLIConfig struct {
	Command string
	Format  OutputFormat
	Args    map[string]string
}

func main() {
	cfg, err := parseArgs(os.Args[1:])
	if err != nil {
		printError(err)
		os.Exit(1)
	}

	if err := run(cfg); err != nil {
		printError(err)
		os.Exit(1)
	}
}

func run(cfg *CLIConfig) error {
	switch cfg.Command {
	case "ingest":
		return cmdIngest(cfg)
	case "activate":
		return cmdActivate(cfg)
	case "status":
		return cmdStatus(cfg)
	case "remove-old-key":
		return cmdRemoveOldKey(cfg)
	case "verify":
		return cmdVerify(cfg)
	case "help", "":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command: %q (run 'meshx-activate help' for usage)", cfg.Command)
	}
}

// --- in-memory store for CLI session ---
// In production, these would be backed by persistent storage.
// The CLI operates on in-memory state for the duration of the command.

var (
	trustedSigners *activation.TrustedSignerSet
	stagingStore   *activation.StagingStore
	pipeline       *activation.IngestionPipeline
)

func initStore(trustedKeyHex string) error {
	trustedSigners = activation.NewTrustedSignerSet()
	if trustedKeyHex != "" {
		keyBytes, err := hex.DecodeString(trustedKeyHex)
		if err != nil {
			return fmt.Errorf("--trusted_key: invalid hex: %w", err)
		}

		// Detect algorithm by key size
		var adminKey *core.AdminPublicKey
		switch len(keyBytes) {
		case 32: // Ed25519
			adminKey, err = core.NewAdminPublicKey(keyBytes, core.KeyAlgorithmEd25519)
		case 65: // ECDSA-P256
			adminKey, err = core.NewAdminPublicKey(keyBytes, core.KeyAlgorithmECDSA_P256)
		default:
			return fmt.Errorf("--trusted_key: invalid key size: %d bytes (expected 32 for Ed25519 or 65 for ECDSA-P256)", len(keyBytes))
		}
		if err != nil {
			return fmt.Errorf("--trusted_key: failed to create admin key: %w", err)
		}
		trustedSigners.Add(adminKey)
	}

	stagingStore = activation.NewStagingStore()
	pipeline = activation.NewIngestionPipeline(trustedSigners, stagingStore, 0) // 0 = no max age
	return nil
}

// --- Command implementations ---

func cmdIngest(cfg *CLIConfig) error {
	artifactFile := requireArg(cfg, "artifact")
	if artifactFile == "" {
		return fmt.Errorf("usage: meshx-activate ingest <artifact.json>")
	}

	if err := initStore(cfg.Args["trusted_key"]); err != nil {
		return err
	}

	data, err := os.ReadFile(artifactFile)
	if err != nil {
		return fmt.Errorf("cannot read artifact file %q: %w", artifactFile, err)
	}

	var artifact admin.SignedArtifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return fmt.Errorf("cannot parse artifact JSON: %w", err)
	}

	result := pipeline.Ingest(&artifact)

	output := map[string]interface{}{
		"file":        artifactFile,
		"action_type": result.ActionType,
		"intent_hash": result.IntentHash,
		"outcome":     result.Outcome,
		"stage":       result.Stage,
		"timestamp":   result.Timestamp.Format(time.RFC3339),
	}
	if result.Error != "" {
		output["error"] = result.Error
	}

	return outputResult(cfg, output)
}

func cmdActivate(cfg *CLIConfig) error {
	intentHash := requireArg(cfg, "intent_hash")
	if intentHash == "" {
		return fmt.Errorf("usage: meshx-activate activate <intent_hash> --operator <id>")
	}

	operator := requireArg(cfg, "operator")
	if operator == "" {
		return fmt.Errorf("--operator is required for activation")
	}

	if err := initStore(cfg.Args["trusted_key"]); err != nil {
		return err
	}

	// In production, this would load from persistent store.
	// CLI session is ephemeral — activation requires the artifact to be
	// ingested in the same session or loaded from persistent store.
	entry, err := stagingStore.Activate(intentHash, operator)
	if err != nil {
		return fmt.Errorf("activation failed: %w", err)
	}

	output := map[string]interface{}{
		"intent_hash":  entry.Artifact.IntentHash,
		"action_type":  entry.Artifact.ActionType,
		"operator":     entry.Operator,
		"activated_at": entry.ActivatedAt.Format(time.RFC3339),
		"status":       "ACTIVATED",
	}

	return outputResult(cfg, output)
}

func cmdStatus(cfg *CLIConfig) error {
	if err := initStore(cfg.Args["trusted_key"]); err != nil {
		return err
	}

	staged := stagingStore.AllStaged()
	activated := stagingStore.AllActivated()

	stagedList := make([]map[string]interface{}, 0, len(staged))
	for _, s := range staged {
		stagedList = append(stagedList, map[string]interface{}{
			"intent_hash": s.Artifact.IntentHash,
			"action_type": s.Artifact.ActionType,
			"staged_at":   s.StagedAt.Format(time.RFC3339),
		})
	}

	activatedList := make([]map[string]interface{}, 0, len(activated))
	for _, a := range activated {
		activatedList = append(activatedList, map[string]interface{}{
			"intent_hash":  a.Artifact.IntentHash,
			"action_type":  a.Artifact.ActionType,
			"activated_by": a.Operator,
			"activated_at": a.ActivatedAt.Format(time.RFC3339),
		})
	}

	output := map[string]interface{}{
		"staged_count":    len(staged),
		"activated_count": len(activated),
		"staged":          stagedList,
		"activated":       activatedList,
	}

	return outputResult(cfg, output)
}

func cmdRemoveOldKey(cfg *CLIConfig) error {
	keyHex := requireArg(cfg, "key_hex")
	if keyHex == "" {
		return fmt.Errorf("usage: meshx-activate remove-old-key <hex> --operator <id>")
	}

	operator := requireArg(cfg, "operator")
	if operator == "" {
		return fmt.Errorf("--operator is required for key removal")
	}

	if err := initStore(cfg.Args["trusted_key"]); err != nil {
		return err
	}

	if err := activation.RemoveOldKey(keyHex, trustedSigners); err != nil {
		return fmt.Errorf("key removal failed: %w", err)
	}

	output := map[string]interface{}{
		"removed_key": keyHex[:16] + "...",
		"operator":    operator,
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"status":      "REMOVED",
	}

	return outputResult(cfg, output)
}

func cmdVerify(cfg *CLIConfig) error {
	artifactFile := requireArg(cfg, "artifact")
	if artifactFile == "" {
		return fmt.Errorf("usage: meshx-activate verify <artifact.json>")
	}

	data, err := os.ReadFile(artifactFile)
	if err != nil {
		return fmt.Errorf("cannot read artifact file %q: %w", artifactFile, err)
	}

	var artifact admin.SignedArtifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return fmt.Errorf("cannot parse artifact JSON: %w", err)
	}

	// Optional: verify against a specific trusted key.
	var trustedKey []byte
	if keyHex, ok := cfg.Args["trusted_key"]; ok && keyHex != "" {
		keyBytes, err := hex.DecodeString(keyHex)
		if err != nil {
			return fmt.Errorf("--trusted_key: invalid hex: %w", err)
		}
		trustedKey = keyBytes
	}

	verifyErr := admin.VerifyArtifact(&artifact, trustedKey)

	output := map[string]interface{}{
		"file":        artifactFile,
		"action_type": artifact.ActionType,
		"operator":    artifact.Operator,
		"created_at":  artifact.CreatedAt.Format(time.RFC3339),
		"signer_pub":  truncateHex(artifact.SignerPub, 16) + "...",
	}

	if verifyErr != nil {
		output["valid"] = false
		output["error"] = verifyErr.Error()
	} else {
		output["valid"] = true
		output["error"] = nil
	}

	return outputResult(cfg, output)
}

// --- Argument parsing ---

func parseArgs(args []string) (*CLIConfig, error) {
	cfg := &CLIConfig{
		Format: FormatHuman,
		Args:   make(map[string]string),
	}

	if len(args) == 0 {
		cfg.Command = "help"
		return cfg, nil
	}

	cfg.Command = args[0]

	for i := 1; i < len(args); i++ {
		arg := args[i]

		switch arg {
		case "--json":
			cfg.Format = FormatJSON
			continue
		case "--human":
			cfg.Format = FormatHuman
			continue
		}

		if strings.HasPrefix(arg, "--") {
			key := strings.TrimPrefix(arg, "--")
			if i+1 >= len(args) {
				return nil, fmt.Errorf("--%s requires a value argument", key)
			}
			i++
			cfg.Args[key] = args[i]
		} else {
			// Positional argument.
			if cfg.Args["artifact"] == "" && cfg.Command == "ingest" || cfg.Command == "verify" {
				cfg.Args["artifact"] = arg
			} else if cfg.Args["intent_hash"] == "" && cfg.Command == "activate" {
				cfg.Args["intent_hash"] = arg
			} else if cfg.Args["key_hex"] == "" && cfg.Command == "remove-old-key" {
				cfg.Args["key_hex"] = arg
			}
		}
	}

	return cfg, nil
}

func requireArg(cfg *CLIConfig, name string) string {
	return cfg.Args[name]
}

// --- Output helpers ---

func printError(err error) {
	fmt.Fprintf(os.Stderr, "meshx-activate: %v\n", err)
}

func printUsage() {
	fmt.Print(`meshx-activate — MESHX node activation CLI (offline, explicit)

Usage:
  meshx-activate <command> [--json|--human] [options...]

Commands:
  ingest <file>              Ingest a signed artifact (6-stage verification → staging)
  activate <hash> --operator <id>  Activate a staged artifact (explicit operator action)
  status                     Show staged and activated artifacts
  remove-old-key <hex> --operator <id>  Remove retired key after grace period
  verify <file>              Verify artifact signature without ingesting
  help                       Show this help

Options:
  --trusted_key <hex>   Hex-encoded Ed25519 public key for trust verification
  --json                Machine-readable JSON output
  --human               Human-readable output (default)

Examples:
  meshx-activate ingest enrollment.json --trusted_key <hex>
  meshx-activate activate abc123... --operator alice
  meshx-activate status --json
  meshx-activate remove-old-key deadbeef... --operator bob
  meshx-activate verify artifact.json --trusted_key <hex>

Security:
  No artifact is activated without explicit 'activate' command.
  No network access. No background processes.
  All operations are deterministic and auditable.
`)
}

func outputResult(cfg *CLIConfig, result map[string]interface{}) error {
	if cfg.Format == FormatJSON {
		data, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(data))
	} else {
		for k, v := range result {
			fmt.Printf("  %-18s %v\n", k, v)
		}
	}
	return nil
}

func truncateHex(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
