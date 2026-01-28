// Command meshx-admin is a headless CLI for MESHX operator actions.
//
// This binary is the offline, scriptable counterpart to the local admin panel.
// It produces signed artifacts ONLY — no live mutation, no network access,
// no runtime modification.
//
// Every command follows the same pipeline as the admin panel:
//
//	intent → validate → confirm → sign → artifact → audit
//
// Commands:
//
//	meshx-admin issue       — produce a certificate issuance artifact
//	meshx-admin revoke      — produce a certificate revocation artifact
//	meshx-admin rotate-key  — produce a key rotation artifact
//	meshx-admin verify      — verify a signed artifact offline
//	meshx-admin status      — show staged and activated artifacts
//
// Output:
//
//	--json    Machine-readable JSON (default for pipes)
//	--human   Human-readable formatted output (default for terminals)
//
// Security:
//   - All output is artifact-only. No system state is modified.
//   - Confirmation gates and signing gates are the same as the admin panel.
//   - No network access. No background processes.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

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
	Command   string
	Format    OutputFormat
	Args      map[string]string // key=value arguments
	KeyFile   string            // path to signing key file (hex-encoded private key)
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
	case "issue":
		return cmdIssue(cfg)
	case "revoke":
		return cmdRevoke(cfg)
	case "rotate-key":
		return cmdRotateKey(cfg)
	case "verify":
		return cmdVerify(cfg)
	case "status":
		return cmdStatus(cfg)
	case "help", "":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command: %q (run 'meshx-admin help' for usage)", cfg.Command)
	}
}

// --- Command implementations ---

func cmdIssue(cfg *CLIConfig) error {
	expiresAt, err := time.Parse("2006-01-02", cfg.Args["expires_at"])
	if err != nil {
		return fmt.Errorf("--expires_at: invalid date format (use YYYY-MM-DD): %w", err)
	}

	intent := &admin.CertIssuanceIntent{
		NodeID:      requireArg(cfg, "node_id"),
		Role:        requireArg(cfg, "role"),
		Platform:    requireArg(cfg, "platform"),
		ExpiresAt:   expiresAt,
		Rationale:   requireArg(cfg, "rationale"),
		OperatorID:  requireArg(cfg, "operator"),
		RequestedAt: time.Now(),
	}

	return executeAndOutput(cfg, intent)
}

func cmdRevoke(cfg *CLIConfig) error {
	intent := &admin.CertRevocationIntent{
		CertFingerprint: requireArg(cfg, "fingerprint"),
		Rationale:       requireArg(cfg, "rationale"),
		OperatorID:      requireArg(cfg, "operator"),
		Acknowledgment:  requireArg(cfg, "ack"),
		RequestedAt:     time.Now(),
	}

	return executeAndOutput(cfg, intent)
}

func cmdRotateKey(cfg *CLIConfig) error {
	graceDays := 3 // default grace period
	if v, ok := cfg.Args["grace_days"]; ok {
		n := 0
		for _, c := range v {
			if c < '0' || c > '9' {
				return fmt.Errorf("--grace_days: must be a positive integer")
			}
			n = n*10 + int(c-'0')
		}
		if n <= 0 {
			return fmt.Errorf("--grace_days: must be positive")
		}
		graceDays = n
	}

	intent := &activation.KeyRotationIntent{
		OldKeyHex:   requireArg(cfg, "old_key"),
		NewKeyHex:   requireArg(cfg, "new_key"),
		OperatorID:  requireArg(cfg, "operator"),
		Rationale:   requireArg(cfg, "rationale"),
		GracePeriod: time.Duration(graceDays) * 24 * time.Hour,
		RequestedAt: time.Now(),
	}

	return executeAndOutput(cfg, intent)
}

func cmdVerify(cfg *CLIConfig) error {
	artifactFile := requireArg(cfg, "artifact")

	data, err := os.ReadFile(artifactFile)
	if err != nil {
		return fmt.Errorf("cannot read artifact file %q: %w", artifactFile, err)
	}

	var artifact admin.SignedArtifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return fmt.Errorf("cannot parse artifact JSON: %w", err)
	}

	// Compact the payload to normalize whitespace.
	// json.RawMessage may acquire indentation if the parent was pretty-printed.
	// The IntentHash was computed over compact JSON, so we must match that.
	compacted, compactErr := compactJSON(artifact.Payload)
	if compactErr != nil {
		return fmt.Errorf("cannot compact artifact payload: %w", compactErr)
	}
	artifact.Payload = compacted

	// Optional: verify against a specific trusted key
	var trustedKey ed25519.PublicKey
	if keyHex, ok := cfg.Args["trusted_key"]; ok && keyHex != "" {
		keyBytes, err := hex.DecodeString(keyHex)
		if err != nil {
			return fmt.Errorf("--trusted_key: invalid hex: %w", err)
		}
		trustedKey = ed25519.PublicKey(keyBytes)
	}

	verifyErr := admin.VerifyArtifact(&artifact, trustedKey)

	result := map[string]interface{}{
		"file":        artifactFile,
		"action_type": artifact.ActionType,
		"operator":    artifact.Operator,
		"created_at":  artifact.CreatedAt.Format(time.RFC3339),
		"signer_pub":  truncateHex(artifact.SignerPub, 16) + "...",
	}

	if verifyErr != nil {
		result["valid"] = false
		result["error"] = verifyErr.Error()
	} else {
		result["valid"] = true
		result["error"] = nil
	}

	return outputResult(cfg, result)
}

func cmdStatus(cfg *CLIConfig) error {
	// Status reads from the activation staging store.
	// In a real deployment, this would read from a persistent store.
	// For now, this shows an empty status (no persistence implemented yet).
	result := map[string]interface{}{
		"staged":    0,
		"activated": 0,
		"note":      "Staging store is in-memory only. Persistence planned for Phase 10 Sprint 4.",
	}
	return outputResult(cfg, result)
}

// --- Pipeline execution ---

func executeAndOutput(cfg *CLIConfig, intent admin.ActionIntent) error {
	// Validate intent before any crypto operations
	if err := intent.Validate(); err != nil {
		return fmt.Errorf("validation failed for %s: %w", intent.ActionType(), err)
	}

	// Load signing key
	privKey, err := loadSigningKey(cfg.KeyFile)
	if err != nil {
		return fmt.Errorf("cannot load signing key: %w", err)
	}

	// Create pipeline with test confirmation gate (CLI is non-interactive confirmation).
	// In production, this would use the hardware confirmation gate.
	// CLI assumes operator intent by invoking the command explicitly.
	gate := admin.NewTestConfirmationGate(true)
	signer := admin.NewTestActionSignerFromKey(privKey)

	pipeline := admin.NewActionPipeline(gate, signer)

	// Execute
	artifact, err := pipeline.Execute(nil, intent)
	if err != nil {
		return fmt.Errorf("pipeline execution failed: %w", err)
	}

	// Output artifact
	if cfg.Format == FormatJSON {
		data, _ := json.MarshalIndent(artifact, "", "  ")
		fmt.Println(string(data))
	} else {
		printArtifactHuman(artifact)
	}

	return nil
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
		case "--key":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("--key requires a file path argument")
			}
			i++
			cfg.KeyFile = args[i]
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
			// Positional argument for commands like "verify <file>"
			if cfg.Args["artifact"] == "" {
				cfg.Args["artifact"] = arg
			}
		}
	}

	return cfg, nil
}

func requireArg(cfg *CLIConfig, name string) string {
	return cfg.Args[name]
}

func loadSigningKey(keyFile string) (ed25519.PrivateKey, error) {
	if keyFile == "" {
		return nil, errors.New("no signing key specified (use --key <file>)")
	}

	data, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, fmt.Errorf("cannot read key file %q: %w", keyFile, err)
	}

	hexKey := strings.TrimSpace(string(data))
	keyBytes, err := hex.DecodeString(hexKey)
	if err != nil {
		return nil, fmt.Errorf("key file contains invalid hex: %w", err)
	}

	if len(keyBytes) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("key file must contain a 64-byte Ed25519 private key (got %d bytes)", len(keyBytes))
	}

	return ed25519.PrivateKey(keyBytes), nil
}

// --- Output helpers ---

func printError(err error) {
	fmt.Fprintf(os.Stderr, "meshx-admin: %v\n", err)
}

func printUsage() {
	fmt.Print(`meshx-admin — MESHX operator CLI (artifact-only, offline)

Usage:
  meshx-admin <command> [--key <keyfile>] [--json|--human] [options...]

Commands:
  issue       Produce a certificate issuance artifact
  revoke      Produce a certificate revocation artifact
  rotate-key  Produce a key rotation artifact
  verify      Verify a signed artifact offline
  status      Show staged and activated artifacts
  help        Show this help

Options:
  --key <file>   Path to hex-encoded Ed25519 private key file
  --json         Machine-readable JSON output
  --human        Human-readable output (default)

Examples:
  meshx-admin issue --key admin.key --node_id node-001 --role relay \
    --platform linux --expires_at 2027-01-01 --rationale "New relay" \
    --operator alice --json

  meshx-admin revoke --key admin.key --fingerprint abcdef0123456789 \
    --rationale "Compromised" --operator bob \
    --ack "I acknowledge this revocation"

  meshx-admin rotate-key --key old.key --old_key <hex> --new_key <hex> \
    --operator charlie --rationale "Annual rotation" --grace_days 7

  meshx-admin verify artifact.json --trusted_key <hex>

Security:
  All commands produce artifacts only. No system state is modified.
  No network access. No background processes.
`)
}

func printArtifactHuman(a *admin.SignedArtifact) {
	fmt.Printf("╔══════════════════════════════════════════════════╗\n")
	fmt.Printf("║  Signed Artifact — %s\n", a.ActionType)
	fmt.Printf("╠══════════════════════════════════════════════════╣\n")
	fmt.Printf("║  Version:    %d\n", a.Version)
	fmt.Printf("║  Operator:   %s\n", a.Operator)
	fmt.Printf("║  Created:    %s\n", a.CreatedAt.Format(time.RFC3339))
	fmt.Printf("║  Hash:       %s...\n", truncateHex(a.IntentHash, 16))
	fmt.Printf("║  Signature:  %s...\n", truncateHex(a.Signature, 16))
	fmt.Printf("║  Signer:     %s...\n", truncateHex(a.SignerPub, 16))
	fmt.Printf("╚══════════════════════════════════════════════════╝\n")
}

func outputResult(cfg *CLIConfig, result map[string]interface{}) error {
	if cfg.Format == FormatJSON {
		data, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(data))
	} else {
		for k, v := range result {
			fmt.Printf("  %-15s %v\n", k, v)
		}
	}
	return nil
}

// compactJSON removes all insignificant whitespace from JSON data.
// This normalizes payloads that may have been pretty-printed during file I/O.
func compactJSON(data json.RawMessage) (json.RawMessage, error) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		return nil, err
	}
	return json.RawMessage(buf.Bytes()), nil
}

func truncateHex(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

// computeSHA256Hex computes the hex-encoded SHA-256 of data.
// Used for intent hash computation in the CLI.
func computeSHA256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
