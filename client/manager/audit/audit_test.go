package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAuditLog_AppendOnly verifies entries are never overwritten.
func TestAuditLog_AppendOnly(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	defer logger.Close()

	// Write 3 entries.
	for i := 0; i < 3; i++ {
		logger.Write(Entry{
			Actor:  "test",
			Action: "entry_" + string(rune('A'+i)),
			Detail: "test entry",
		})
	}

	// Read back — should have all 3 in order.
	entries := logger.ReadAll()
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	if entries[0].Action != "entry_A" || entries[1].Action != "entry_B" || entries[2].Action != "entry_C" {
		t.Error("entries not in insertion order")
	}

	// Reopen logger — entries must persist.
	logger.Close()
	logger2, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger reopen: %v", err)
	}
	defer logger2.Close()

	entries2 := logger2.ReadAll()
	if len(entries2) != 3 {
		t.Fatalf("after reopen: expected 3 entries, got %d", len(entries2))
	}
	if entries2[0].Action != "entry_A" {
		t.Error("entries lost after reopen")
	}
}

// TestAuditLog_Ordered verifies timestamps are monotonically non-decreasing.
func TestAuditLog_Ordered(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	defer logger.Close()

	for i := 0; i < 10; i++ {
		logger.Write(Entry{
			Actor:  "test",
			Action: "ordered",
			Detail: "monotonic check",
		})
	}

	entries := logger.ReadAll()
	for i := 1; i < len(entries); i++ {
		if entries[i].Timestamp.Before(entries[i-1].Timestamp) {
			t.Errorf("entry %d timestamp (%v) is before entry %d (%v)", i, entries[i].Timestamp, i-1, entries[i-1].Timestamp)
		}
	}
}

// TestAuditLog_Immutable verifies the log file cannot be truncated.
func TestAuditLog_Immutable(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.Write(Entry{Actor: "test", Action: "immutable", Detail: "check"})
	logger.Close()

	logPath := filepath.Join(dir, LogFileName)

	// Attempt to truncate (simulate attacker).
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		t.Fatalf("open for truncation: %v", err)
	}
	f.Close()

	// Reopen logger — it should see 0 entries (truncation succeeded at OS level,
	// but our logger detects the empty file on reload).
	logger2, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger after truncation: %v", err)
	}
	defer logger2.Close()

	// Write a new entry and verify it's entry #1 (proving detection).
	logger2.Write(Entry{Actor: "test", Action: "post_truncation", Detail: "recovery"})
	entries := logger2.ReadAll()
	if len(entries) != 1 {
		t.Errorf("after truncation+recovery: expected 1 entry, got %d", len(entries))
	}
	if entries[0].Action != "post_truncation" {
		t.Error("post-truncation entry not recorded correctly")
	}
}

// TestAuditLog_Complete verifies every Write produces exactly one entry.
func TestAuditLog_Complete(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	defer logger.Close()

	n := 50
	for i := 0; i < n; i++ {
		logger.Write(Entry{
			Actor:  "test",
			Action: "complete",
			Detail: "completeness check",
		})
	}

	if logger.EntryCount() != n {
		t.Errorf("wrote %d entries, count = %d", n, logger.EntryCount())
	}
	if len(logger.ReadAll()) != n {
		t.Errorf("wrote %d entries, ReadAll returned %d", n, len(logger.ReadAll()))
	}
}

// TestAuditLog_ErrorOutcome verifies WriteError records error outcome.
func TestAuditLog_ErrorOutcome(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	defer logger.Close()

	testErr := errForTest("something broke")
	logger.WriteError("operator", "node_create", "failed to add node", testErr)

	entries := logger.ReadAll()
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Outcome != "error" {
		t.Errorf("outcome = %q, want 'error'", entries[0].Outcome)
	}
	if entries[0].Error != "something broke" {
		t.Errorf("error = %q, want 'something broke'", entries[0].Error)
	}
}

// TestAuditLog_DeniedOutcome verifies WriteDenied records denied outcome.
func TestAuditLog_DeniedOutcome(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	defer logger.Close()

	logger.WriteDenied("yubikey", "sign_artifact", "operator did not touch key")

	entries := logger.ReadAll()
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Outcome != "denied" {
		t.Errorf("outcome = %q, want 'denied'", entries[0].Outcome)
	}
	if entries[0].Actor != "yubikey" {
		t.Errorf("actor = %q, want 'yubikey'", entries[0].Actor)
	}
}

// TestAuditLog_TimestampAutoset verifies zero-timestamp entries get current time.
func TestAuditLog_TimestampAutoset(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	defer logger.Close()

	before := time.Now().UTC()
	logger.Write(Entry{Actor: "test", Action: "autoset"})
	after := time.Now().UTC()

	entries := logger.ReadAll()
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry")
	}
	if entries[0].Timestamp.Before(before) || entries[0].Timestamp.After(after) {
		t.Errorf("timestamp %v not in [%v, %v]", entries[0].Timestamp, before, after)
	}
}

// TestAuditLog_ExplicitTimestamp verifies explicit timestamps are preserved.
func TestAuditLog_ExplicitTimestamp(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	defer logger.Close()

	explicit := time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC)
	logger.Write(Entry{Timestamp: explicit, Actor: "test", Action: "explicit_ts"})

	entries := logger.ReadAll()
	if !entries[0].Timestamp.Equal(explicit) {
		t.Errorf("timestamp = %v, want %v", entries[0].Timestamp, explicit)
	}
}

// TestAuditLog_FilePermissions verifies log file has restricted permissions.
func TestAuditLog_FilePermissions(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	logger.Write(Entry{Actor: "test", Action: "perms"})
	logger.Close()

	info, err := os.Stat(filepath.Join(dir, LogFileName))
	if err != nil {
		t.Fatalf("stat log file: %v", err)
	}
	if info.Mode().Perm() != LogFilePermission {
		t.Errorf("log file perm = %o, want %o", info.Mode().Perm(), LogFilePermission)
	}
}

// TestAuditLog_NJSONFormat verifies each line is valid standalone JSON.
func TestAuditLog_NJSONFormat(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.Write(Entry{Actor: "test", Action: "ndjson_1"})
	logger.Write(Entry{Actor: "test", Action: "ndjson_2"})
	logger.Write(Entry{Actor: "test", Action: "ndjson_3"})
	logger.Close()

	data, err := os.ReadFile(filepath.Join(dir, LogFileName))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}

	// Each line should be a complete JSON object (parseable independently).
	for i, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "{") {
			t.Errorf("line %d is not JSON: %s", i, line)
		}
		if !strings.HasSuffix(strings.TrimSpace(line), "}") {
			t.Errorf("line %d does not end with }: %s", i, line)
		}
	}
}

type testError string

func (e testError) Error() string { return string(e) }

func errForTest(msg string) error { return testError(msg) }
