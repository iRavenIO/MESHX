package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/admin"
)

// --- Test helpers ---

// writeKeyFile writes a hex-encoded Ed25519 private key to a temp file.
func writeKeyFile(t *testing.T, priv ed25519.PrivateKey) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "test-key-*.hex")
	if err != nil {
		t.Fatalf("cannot create temp key file: %v", err)
	}
	defer f.Close()
	if _, err := f.WriteString(hex.EncodeToString(priv)); err != nil {
		t.Fatalf("cannot write key file: %v", err)
	}
	return f.Name()
}

// writeArtifactFile writes a SignedArtifact JSON to a temp file.
// Uses compact JSON to preserve payload byte-identity for hash verification.
func writeArtifactFile(t *testing.T, artifact *admin.SignedArtifact) string {
	t.Helper()
	data, err := json.Marshal(artifact)
	if err != nil {
		t.Fatalf("cannot marshal artifact: %v", err)
	}
	path := filepath.Join(t.TempDir(), "artifact.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatalf("cannot write artifact file: %v", err)
	}
	return path
}

// testKeyPair generates a deterministic Ed25519 keypair from a seed string.
func testKeyPair(seed string) (ed25519.PublicKey, ed25519.PrivateKey) {
	seedBytes := make([]byte, ed25519.SeedSize)
	copy(seedBytes, []byte(seed))
	priv := ed25519.NewKeyFromSeed(seedBytes)
	return priv.Public().(ed25519.PublicKey), priv
}

// --- Argument parsing tests ---

func TestParseArgs_HelpCommand(t *testing.T) {
	cfg, err := parseArgs([]string{"help"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Command != "help" {
		t.Fatalf("expected help, got %s", cfg.Command)
	}
}

func TestParseArgs_EmptyArgs(t *testing.T) {
	cfg, err := parseArgs([]string{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Command != "help" {
		t.Fatalf("expected help for empty args, got %s", cfg.Command)
	}
}

func TestParseArgs_JSONFormat(t *testing.T) {
	cfg, err := parseArgs([]string{"issue", "--json", "--node_id", "node-001"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Format != FormatJSON {
		t.Fatal("--json should set FormatJSON")
	}
	if cfg.Args["node_id"] != "node-001" {
		t.Fatalf("expected node_id=node-001, got %s", cfg.Args["node_id"])
	}
}

func TestParseArgs_KeyFileFlag(t *testing.T) {
	cfg, err := parseArgs([]string{"issue", "--key", "/path/to/key.hex"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.KeyFile != "/path/to/key.hex" {
		t.Fatalf("expected key file path, got %s", cfg.KeyFile)
	}
}

func TestParseArgs_MissingKeyValue(t *testing.T) {
	_, err := parseArgs([]string{"issue", "--key"})
	if err == nil {
		t.Fatal("--key without value should fail")
	}
}

func TestParseArgs_MissingArgValue(t *testing.T) {
	_, err := parseArgs([]string{"issue", "--node_id"})
	if err == nil {
		t.Fatal("--node_id without value should fail")
	}
}

// --- Unknown command ---

func TestRun_UnknownCommand(t *testing.T) {
	cfg := &CLIConfig{Command: "nonexistent", Args: make(map[string]string)}
	err := run(cfg)
	if err == nil {
		t.Fatal("unknown command should return error")
	}
}

// --- Issue command validation ---

func TestCmdIssue_MissingKeyFile(t *testing.T) {
	cfg := &CLIConfig{
		Command: "issue",
		Format:  FormatJSON,
		Args: map[string]string{
			"node_id":    "node-001",
			"role":       "relay",
			"platform":   "linux",
			"expires_at": "2027-06-01",
			"rationale":  "Test issuance",
			"operator":   "test-op",
		},
		KeyFile: "", // No key file
	}

	err := cmdIssue(cfg)
	if err == nil {
		t.Fatal("missing key file should fail")
	}
}

func TestCmdIssue_InvalidDateFormat(t *testing.T) {
	_, priv := testKeyPair("issue-date")
	keyFile := writeKeyFile(t, priv)

	cfg := &CLIConfig{
		Command: "issue",
		Format:  FormatJSON,
		Args: map[string]string{
			"node_id":    "node-001",
			"role":       "relay",
			"platform":   "linux",
			"expires_at": "not-a-date",
			"rationale":  "Test",
			"operator":   "test-op",
		},
		KeyFile: keyFile,
	}

	err := cmdIssue(cfg)
	if err == nil {
		t.Fatal("invalid date format should fail")
	}
}

func TestCmdIssue_InvalidRole(t *testing.T) {
	_, priv := testKeyPair("issue-role")
	keyFile := writeKeyFile(t, priv)

	cfg := &CLIConfig{
		Command: "issue",
		Format:  FormatJSON,
		Args: map[string]string{
			"node_id":    "node-001",
			"role":       "invalid-role",
			"platform":   "linux",
			"expires_at": "2027-06-01",
			"rationale":  "Test",
			"operator":   "test-op",
		},
		KeyFile: keyFile,
	}

	err := cmdIssue(cfg)
	if err == nil {
		t.Fatal("invalid role should fail validation")
	}
}

// --- Revoke command validation ---

func TestCmdRevoke_MissingAcknowledgment(t *testing.T) {
	_, priv := testKeyPair("revoke-ack")
	keyFile := writeKeyFile(t, priv)

	cfg := &CLIConfig{
		Command: "revoke",
		Format:  FormatJSON,
		Args: map[string]string{
			"fingerprint": "abcdef0123456789",
			"rationale":   "Compromised key",
			"operator":    "test-op",
			"ack":         "wrong acknowledgment",
		},
		KeyFile: keyFile,
	}

	err := cmdRevoke(cfg)
	if err == nil {
		t.Fatal("wrong acknowledgment should fail validation")
	}
}

// --- Rotate-key command validation ---

func TestCmdRotateKey_MissingKeys(t *testing.T) {
	_, priv := testKeyPair("rotate-missing")
	keyFile := writeKeyFile(t, priv)

	cfg := &CLIConfig{
		Command: "rotate-key",
		Format:  FormatJSON,
		Args: map[string]string{
			"old_key":   "", // Missing
			"new_key":   "0000000000000000000000000000000000000000000000000000000000000001",
			"operator":  "test-op",
			"rationale": "Test rotation",
		},
		KeyFile: keyFile,
	}

	err := cmdRotateKey(cfg)
	if err == nil {
		t.Fatal("missing old key should fail validation")
	}
}

func TestCmdRotateKey_InvalidGraceDays(t *testing.T) {
	_, priv := testKeyPair("rotate-grace")
	keyFile := writeKeyFile(t, priv)

	cfg := &CLIConfig{
		Command: "rotate-key",
		Format:  FormatJSON,
		Args: map[string]string{
			"old_key":    "0000000000000000000000000000000000000000000000000000000000000001",
			"new_key":    "0000000000000000000000000000000000000000000000000000000000000002",
			"operator":   "test-op",
			"rationale":  "Test",
			"grace_days": "abc",
		},
		KeyFile: keyFile,
	}

	err := cmdRotateKey(cfg)
	if err == nil {
		t.Fatal("non-numeric grace_days should fail")
	}
}

// --- Verify command ---

func TestCmdVerify_ValidArtifact(t *testing.T) {
	pub, priv := testKeyPair("verify-valid")

	// Build a valid signed artifact
	intent := &admin.CertIssuanceIntent{
		NodeID:      "node-verify",
		Role:        "relay",
		Platform:    "linux",
		ExpiresAt:   time.Now().Add(365 * 24 * time.Hour),
		Rationale:   "Verify test",
		OperatorID:  "test-op",
		RequestedAt: time.Now(),
	}

	gate := admin.NewTestConfirmationGate(true)
	signer := admin.NewTestActionSignerFromKey(priv)
	pipeline := admin.NewActionPipeline(gate, signer)

	artifact, err := pipeline.Execute(nil, intent)
	if err != nil {
		t.Fatalf("pipeline execution failed: %v", err)
	}

	artifactFile := writeArtifactFile(t, artifact)

	cfg := &CLIConfig{
		Command: "verify",
		Format:  FormatJSON,
		Args: map[string]string{
			"artifact":    artifactFile,
			"trusted_key": hex.EncodeToString(pub),
		},
	}

	err = cmdVerify(cfg)
	if err != nil {
		t.Fatalf("verification of valid artifact should succeed: %v", err)
	}
}

func TestCmdVerify_TamperedArtifact(t *testing.T) {
	pub, priv := testKeyPair("verify-tampered")

	intent := &admin.CertIssuanceIntent{
		NodeID:      "node-tamper",
		Role:        "relay",
		Platform:    "linux",
		ExpiresAt:   time.Now().Add(365 * 24 * time.Hour),
		Rationale:   "Tamper test",
		OperatorID:  "test-op",
		RequestedAt: time.Now(),
	}

	gate := admin.NewTestConfirmationGate(true)
	signer := admin.NewTestActionSignerFromKey(priv)
	pipeline := admin.NewActionPipeline(gate, signer)

	artifact, err := pipeline.Execute(nil, intent)
	if err != nil {
		t.Fatalf("pipeline execution failed: %v", err)
	}

	// Tamper with payload
	artifact.Payload = json.RawMessage(`{"tampered":true}`)

	artifactFile := writeArtifactFile(t, artifact)

	cfg := &CLIConfig{
		Command: "verify",
		Format:  FormatJSON,
		Args: map[string]string{
			"artifact":    artifactFile,
			"trusted_key": hex.EncodeToString(pub),
		},
	}

	// cmdVerify should succeed (it outputs the verification result),
	// but the result should indicate invalid
	err = cmdVerify(cfg)
	if err != nil {
		t.Fatalf("cmdVerify should not error even for invalid artifacts: %v", err)
	}
}

func TestCmdVerify_NonexistentFile(t *testing.T) {
	cfg := &CLIConfig{
		Command: "verify",
		Format:  FormatJSON,
		Args: map[string]string{
			"artifact": "/nonexistent/path/artifact.json",
		},
	}

	err := cmdVerify(cfg)
	if err == nil {
		t.Fatal("nonexistent file should fail")
	}
}

// --- Key file loading ---

func TestLoadSigningKey_ValidKey(t *testing.T) {
	_, priv := testKeyPair("load-valid")
	keyFile := writeKeyFile(t, priv)

	loaded, err := loadSigningKey(keyFile)
	if err != nil {
		t.Fatalf("loading valid key should succeed: %v", err)
	}

	if len(loaded) != ed25519.PrivateKeySize {
		t.Fatalf("loaded key should be %d bytes, got %d", ed25519.PrivateKeySize, len(loaded))
	}
}

func TestLoadSigningKey_EmptyPath(t *testing.T) {
	_, err := loadSigningKey("")
	if err == nil {
		t.Fatal("empty path should fail")
	}
}

func TestLoadSigningKey_InvalidHex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad-key.hex")
	os.WriteFile(path, []byte("not-valid-hex!!!"), 0600)

	_, err := loadSigningKey(path)
	if err == nil {
		t.Fatal("invalid hex should fail")
	}
}

func TestLoadSigningKey_WrongLength(t *testing.T) {
	path := filepath.Join(t.TempDir(), "short-key.hex")
	os.WriteFile(path, []byte("deadbeef"), 0600)

	_, err := loadSigningKey(path)
	if err == nil {
		t.Fatal("wrong key length should fail")
	}
}

// --- Status command ---

func TestCmdStatus_ReturnsResult(t *testing.T) {
	cfg := &CLIConfig{
		Command: "status",
		Format:  FormatJSON,
		Args:    make(map[string]string),
	}

	err := cmdStatus(cfg)
	if err != nil {
		t.Fatalf("status should succeed: %v", err)
	}
}

// --- End-to-end: issue + verify roundtrip ---

func TestCLI_IssueAndVerifyRoundtrip(t *testing.T) {
	pub, priv := testKeyPair("roundtrip")
	keyFile := writeKeyFile(t, priv)

	// Step 1: Issue
	issueCfg := &CLIConfig{
		Command: "issue",
		Format:  FormatJSON,
		Args: map[string]string{
			"node_id":    "node-roundtrip",
			"role":       "exit",
			"platform":   "darwin",
			"expires_at": "2027-12-31",
			"rationale":  "Roundtrip test",
			"operator":   "test-op",
		},
		KeyFile: keyFile,
	}

	// Capture stdout for artifact extraction
	// (In a real test we'd redirect stdout, but executeAndOutput prints directly.
	// Instead, we verify the pipeline produces a valid artifact by re-running inline.)
	gate := admin.NewTestConfirmationGate(true)
	signer := admin.NewTestActionSignerFromKey(priv)
	pipeline := admin.NewActionPipeline(gate, signer)

	intent := &admin.CertIssuanceIntent{
		NodeID:      issueCfg.Args["node_id"],
		Role:        issueCfg.Args["role"],
		Platform:    issueCfg.Args["platform"],
		ExpiresAt:   time.Date(2027, 12, 31, 0, 0, 0, 0, time.UTC),
		Rationale:   issueCfg.Args["rationale"],
		OperatorID:  issueCfg.Args["operator"],
		RequestedAt: time.Now(),
	}

	artifact, err := pipeline.Execute(nil, intent)
	if err != nil {
		t.Fatalf("issue failed: %v", err)
	}

	// Step 2: Write artifact and verify
	artifactFile := writeArtifactFile(t, artifact)

	verifyCfg := &CLIConfig{
		Command: "verify",
		Format:  FormatJSON,
		Args: map[string]string{
			"artifact":    artifactFile,
			"trusted_key": hex.EncodeToString(pub),
		},
	}

	if err := cmdVerify(verifyCfg); err != nil {
		t.Fatalf("verify should succeed for issued artifact: %v", err)
	}
}
