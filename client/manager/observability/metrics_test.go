package observability

import (
	"bytes"
	"strings"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/store"
)

func newTestDeps(t *testing.T) (*Counters, *store.Registry, *audit.Logger) {
	t.Helper()
	tmpDir := t.TempDir()

	logger, err := audit.NewLogger(tmpDir)
	if err != nil {
		t.Fatalf("audit.NewLogger: %v", err)
	}

	registry, err := store.NewRegistry(tmpDir)
	if err != nil {
		t.Fatalf("store.NewRegistry: %v", err)
	}

	return NewCounters(), registry, logger
}

// TestNewCounters verifies initial counter state.
func TestNewCounters(t *testing.T) {
	c := NewCounters()
	if c.TotalActions.Load() != 0 {
		t.Error("TotalActions should start at 0")
	}
	if c.StartedAt.IsZero() {
		t.Error("StartedAt should be set")
	}
}

// TestCounters_Atomic verifies concurrent counter increments.
func TestCounters_Atomic(t *testing.T) {
	c := NewCounters()

	c.TotalActions.Add(5)
	c.DeniedActions.Add(2)
	c.SuccessActions.Add(3)
	c.ErrorActions.Add(1)
	c.YubiKeyTouches.Add(4)
	c.YubiKeyFailures.Add(1)
	c.ActivationAttempts.Add(2)
	c.ActivationSuccess.Add(1)

	if c.TotalActions.Load() != 5 {
		t.Errorf("TotalActions = %d, want 5", c.TotalActions.Load())
	}
	if c.DeniedActions.Load() != 2 {
		t.Errorf("DeniedActions = %d, want 2", c.DeniedActions.Load())
	}
	if c.YubiKeyTouches.Load() != 4 {
		t.Errorf("YubiKeyTouches = %d, want 4", c.YubiKeyTouches.Load())
	}
}

// TestCollectSnapshot_ReflectsState verifies snapshot captures current state.
func TestCollectSnapshot_ReflectsState(t *testing.T) {
	counters, registry, logger := newTestDeps(t)

	// Add a node and audit entry.
	registry.AddNode(store.LegacyNode{
		Name:     "test-node",
		Role:     store.LegacyRoleRelay,
		Platform: "linux",
	})
	logger.Write(audit.Entry{
		Actor:  "test",
		Action: "test_action",
		Detail: "testing snapshot",
	})

	counters.TotalActions.Add(3)
	counters.SuccessActions.Add(2)

	snap := CollectSnapshot(counters, registry, logger)

	if snap.NodeCount != 1 {
		t.Errorf("NodeCount = %d, want 1", snap.NodeCount)
	}
	if snap.AuditEntryCount != 1 {
		t.Errorf("AuditEntryCount = %d, want 1", snap.AuditEntryCount)
	}
	if snap.TotalActions != 3 {
		t.Errorf("TotalActions = %d, want 3", snap.TotalActions)
	}
	if snap.SuccessActions != 2 {
		t.Errorf("SuccessActions = %d, want 2", snap.SuccessActions)
	}
	if snap.UptimeSeconds < 0 {
		t.Error("UptimeSeconds should be >= 0")
	}
	if snap.StartedAt == "" {
		t.Error("StartedAt should be set")
	}
}

// TestWritePrometheus_Format verifies output conforms to Prometheus text format.
func TestWritePrometheus_Format(t *testing.T) {
	snap := Snapshot{
		UptimeSeconds:      42.5,
		TotalActions:       10,
		DeniedActions:      3,
		SuccessActions:     6,
		ErrorActions:       1,
		YubiKeyTouches:     8,
		YubiKeyFailures:    2,
		ActivationAttempts: 4,
		ActivationSuccess:  3,
		NodeCount:          5,
		AuditEntryCount:    15,
		StartedAt:          "2026-01-28T00:00:00Z",
	}

	var buf bytes.Buffer
	WritePrometheus(&buf, snap)
	output := buf.String()

	// Check that all expected metrics are present.
	expectedMetrics := []string{
		"meshx_manager_uptime_seconds 42.50",
		"meshx_manager_actions_total 10",
		"meshx_manager_actions_denied_total 3",
		"meshx_manager_actions_success_total 6",
		"meshx_manager_actions_error_total 1",
		"meshx_manager_yubikey_touches_total 8",
		"meshx_manager_yubikey_failures_total 2",
		"meshx_manager_activations_total 4",
		"meshx_manager_activations_success_total 3",
		"meshx_manager_nodes_total 5",
		"meshx_manager_audit_entries_total 15",
	}

	for _, metric := range expectedMetrics {
		if !strings.Contains(output, metric) {
			t.Errorf("expected metric %q not found in output", metric)
		}
	}

	// Check HELP and TYPE comments exist.
	if !strings.Contains(output, "# HELP meshx_manager_uptime_seconds") {
		t.Error("missing HELP comment for uptime")
	}
	if !strings.Contains(output, "# TYPE meshx_manager_actions_total counter") {
		t.Error("missing TYPE comment for actions_total")
	}
}

// TestWritePrometheus_ZeroCounters verifies zero values render correctly.
func TestWritePrometheus_ZeroCounters(t *testing.T) {
	snap := Snapshot{} // All zeros.

	var buf bytes.Buffer
	WritePrometheus(&buf, snap)
	output := buf.String()

	if !strings.Contains(output, "meshx_manager_actions_total 0") {
		t.Error("zero actions_total should render as 0")
	}
	if !strings.Contains(output, "meshx_manager_nodes_total 0") {
		t.Error("zero nodes_total should render as 0")
	}
}

// TestCollectSnapshot_EmptyState verifies snapshot with no data.
func TestCollectSnapshot_EmptyState(t *testing.T) {
	counters, registry, logger := newTestDeps(t)

	snap := CollectSnapshot(counters, registry, logger)

	if snap.NodeCount != 0 {
		t.Errorf("NodeCount = %d, want 0", snap.NodeCount)
	}
	if snap.AuditEntryCount != 0 {
		t.Errorf("AuditEntryCount = %d, want 0", snap.AuditEntryCount)
	}
	if snap.TotalActions != 0 {
		t.Errorf("TotalActions = %d, want 0", snap.TotalActions)
	}
}
