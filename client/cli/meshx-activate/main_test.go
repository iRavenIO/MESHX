package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/admin"
)

func writeArtifactFile(t *testing.T, artifact *admin.SignedArtifact) string {
	t.Helper()

	data, err := json.Marshal(artifact)
	if err != nil {
		t.Fatalf("cannot marshal artifact: %v", err)
	}

	path := t.TempDir() + "/artifact.json"
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatalf("cannot write artifact: %v", err)
	}
	return path
}

func makeSignedArtifact(t *testing.T) (*admin.SignedArtifact, ed25519.PublicKey) {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	signer := admin.NewTestActionSignerFromKey(priv)
	gate := admin.NewTestConfirmationGate(true)
	pipeline := admin.NewActionPipeline(gate, signer)

	intent := &admin.CertIssuanceIntent{
		NodeID:      "node-001",
		Role:        "relay",
		Platform:    "linux",
		ExpiresAt:   time.Now().Add(365 * 24 * time.Hour),
		Rationale:   "test artifact for activate CLI",
		OperatorID:  "test-operator",
		RequestedAt: time.Now(),
	}

	artifact, err := pipeline.Execute(nil, intent)
	if err != nil {
		t.Fatalf("cannot generate test artifact: %v", err)
	}

	return artifact, pub
}

// --- parseArgs tests ---

func TestParseArgs_Help(t *testing.T) {
	cfg, err := parseArgs([]string{})
	if err != nil {
		t.Fatalf("empty args should default to help: %v", err)
	}
	if cfg.Command != "help" {
		t.Errorf("expected help, got %s", cfg.Command)
	}
}

func TestParseArgs_Ingest(t *testing.T) {
	cfg, err := parseArgs([]string{"ingest", "artifact.json", "--trusted_key", "aabbcc"})
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if cfg.Command != "ingest" {
		t.Errorf("expected ingest, got %s", cfg.Command)
	}
	if cfg.Args["artifact"] != "artifact.json" {
		t.Errorf("artifact arg: %s", cfg.Args["artifact"])
	}
	if cfg.Args["trusted_key"] != "aabbcc" {
		t.Errorf("trusted_key arg: %s", cfg.Args["trusted_key"])
	}
}

func TestParseArgs_Activate(t *testing.T) {
	cfg, err := parseArgs([]string{"activate", "abc123", "--operator", "alice"})
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if cfg.Command != "activate" {
		t.Errorf("expected activate, got %s", cfg.Command)
	}
	if cfg.Args["intent_hash"] != "abc123" {
		t.Errorf("intent_hash: %s", cfg.Args["intent_hash"])
	}
	if cfg.Args["operator"] != "alice" {
		t.Errorf("operator: %s", cfg.Args["operator"])
	}
}

func TestParseArgs_RemoveOldKey(t *testing.T) {
	cfg, err := parseArgs([]string{"remove-old-key", "deadbeef1234", "--operator", "bob"})
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if cfg.Command != "remove-old-key" {
		t.Errorf("expected remove-old-key, got %s", cfg.Command)
	}
	if cfg.Args["key_hex"] != "deadbeef1234" {
		t.Errorf("key_hex: %s", cfg.Args["key_hex"])
	}
}

func TestParseArgs_JsonFormat(t *testing.T) {
	cfg, err := parseArgs([]string{"status", "--json"})
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if cfg.Format != FormatJSON {
		t.Error("--json flag not parsed")
	}
}

func TestParseArgs_MissingValue(t *testing.T) {
	_, err := parseArgs([]string{"ingest", "--trusted_key"})
	if err == nil {
		t.Error("missing value for --trusted_key should error")
	}
}

func TestParseArgs_UnknownCommand(t *testing.T) {
	cfg, err := parseArgs([]string{"unknown-cmd"})
	if err != nil {
		t.Fatalf("parseArgs should not error on unknown command: %v", err)
	}
	if err := run(cfg); err == nil {
		t.Error("unknown command should produce error in run()")
	}
}

// --- verify command tests ---

func TestCmdVerify_ValidArtifact(t *testing.T) {
	artifact, pub := makeSignedArtifact(t)
	path := writeArtifactFile(t, artifact)

	cfg := &CLIConfig{
		Command: "verify",
		Format:  FormatJSON,
		Args: map[string]string{
			"artifact":    path,
			"trusted_key": hex.EncodeToString(pub),
		},
	}

	if err := run(cfg); err != nil {
		t.Fatalf("verify of valid artifact failed: %v", err)
	}
}

func TestCmdVerify_TamperedArtifact(t *testing.T) {
	artifact, pub := makeSignedArtifact(t)
	artifact.Signature = "tampered_signature_value"
	path := writeArtifactFile(t, artifact)

	cfg := &CLIConfig{
		Command: "verify",
		Format:  FormatJSON,
		Args: map[string]string{
			"artifact":    path,
			"trusted_key": hex.EncodeToString(pub),
		},
	}

	// Verify should succeed (no error) but report invalid.
	if err := run(cfg); err != nil {
		t.Fatalf("verify should not return error for tampered artifact (reports invalid): %v", err)
	}
}

func TestCmdVerify_MissingFile(t *testing.T) {
	cfg := &CLIConfig{
		Command: "verify",
		Format:  FormatHuman,
		Args:    map[string]string{"artifact": "/nonexistent/path.json"},
	}

	if err := run(cfg); err == nil {
		t.Error("missing file should produce error")
	}
}

func TestCmdVerify_NoArtifactArg(t *testing.T) {
	cfg := &CLIConfig{
		Command: "verify",
		Format:  FormatHuman,
		Args:    map[string]string{},
	}

	if err := run(cfg); err == nil {
		t.Error("missing artifact argument should produce error")
	}
}

// --- ingest command tests ---

func TestCmdIngest_MissingFile(t *testing.T) {
	cfg := &CLIConfig{
		Command: "ingest",
		Format:  FormatHuman,
		Args:    map[string]string{"artifact": "/nonexistent.json"},
	}

	if err := run(cfg); err == nil {
		t.Error("missing file should produce error")
	}
}

func TestCmdIngest_NoArtifactArg(t *testing.T) {
	cfg := &CLIConfig{
		Command: "ingest",
		Format:  FormatHuman,
		Args:    map[string]string{},
	}

	if err := run(cfg); err == nil {
		t.Error("missing artifact argument should produce error")
	}
}

func TestCmdIngest_InvalidJSON(t *testing.T) {
	path := t.TempDir() + "/bad.json"
	os.WriteFile(path, []byte("not json at all"), 0600)

	cfg := &CLIConfig{
		Command: "ingest",
		Format:  FormatHuman,
		Args:    map[string]string{"artifact": path},
	}

	if err := run(cfg); err == nil {
		t.Error("invalid JSON should produce error")
	}
}

func TestCmdIngest_ValidArtifact(t *testing.T) {
	artifact, pub := makeSignedArtifact(t)
	path := writeArtifactFile(t, artifact)

	cfg := &CLIConfig{
		Command: "ingest",
		Format:  FormatJSON,
		Args: map[string]string{
			"artifact":    path,
			"trusted_key": hex.EncodeToString(pub),
		},
	}

	// Ingest should succeed and report STAGED outcome.
	if err := run(cfg); err != nil {
		t.Fatalf("ingest of valid artifact failed: %v", err)
	}
}

// --- activate command tests ---

func TestCmdActivate_NoOperator(t *testing.T) {
	cfg := &CLIConfig{
		Command: "activate",
		Format:  FormatHuman,
		Args:    map[string]string{"intent_hash": "abc123"},
	}

	if err := run(cfg); err == nil {
		t.Error("missing operator should produce error")
	}
}

func TestCmdActivate_NoHash(t *testing.T) {
	cfg := &CLIConfig{
		Command: "activate",
		Format:  FormatHuman,
		Args:    map[string]string{"operator": "alice"},
	}

	if err := run(cfg); err == nil {
		t.Error("missing intent hash should produce error")
	}
}

func TestCmdActivate_NotStaged(t *testing.T) {
	cfg := &CLIConfig{
		Command: "activate",
		Format:  FormatHuman,
		Args: map[string]string{
			"intent_hash": "nonexistent_hash",
			"operator":    "alice",
		},
	}

	// Should fail because nothing is staged with that hash.
	if err := run(cfg); err == nil {
		t.Error("activating non-staged artifact should produce error")
	}
}

// --- remove-old-key tests ---

func TestCmdRemoveOldKey_NoOperator(t *testing.T) {
	cfg := &CLIConfig{
		Command: "remove-old-key",
		Format:  FormatHuman,
		Args:    map[string]string{"key_hex": "deadbeef"},
	}

	if err := run(cfg); err == nil {
		t.Error("missing operator should produce error")
	}
}

func TestCmdRemoveOldKey_NoKeyHex(t *testing.T) {
	cfg := &CLIConfig{
		Command: "remove-old-key",
		Format:  FormatHuman,
		Args:    map[string]string{"operator": "bob"},
	}

	if err := run(cfg); err == nil {
		t.Error("missing key hex should produce error")
	}
}

// --- status command tests ---

func TestCmdStatus_EmptyStore(t *testing.T) {
	cfg := &CLIConfig{
		Command: "status",
		Format:  FormatJSON,
		Args:    map[string]string{},
	}

	if err := run(cfg); err != nil {
		t.Fatalf("status on empty store should succeed: %v", err)
	}
}

// --- help tests ---

func TestCmdHelp(t *testing.T) {
	cfg := &CLIConfig{
		Command: "help",
		Format:  FormatHuman,
		Args:    map[string]string{},
	}

	if err := run(cfg); err != nil {
		t.Fatalf("help should not error: %v", err)
	}
}

// --- truncateHex ---

func TestTruncateHex_Short(t *testing.T) {
	if truncateHex("abcd", 8) != "abcd" {
		t.Error("short string should not be truncated")
	}
}

func TestTruncateHex_Long(t *testing.T) {
	result := truncateHex("abcdefghijklmnop", 8)
	if result != "abcdefgh" {
		t.Errorf("expected abcdefgh, got %s", result)
	}
}
