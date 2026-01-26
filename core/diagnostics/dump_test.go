package diagnostics

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDumpState_NoSecrets(t *testing.T) {
	diag := NewDiagnostics(
		func() string { return "test-node-id" },
		func() string { return "client" },
		func() string { return "STEADY" },
		func() string { return "FRESH" },
		func() time.Duration { return 1 * time.Hour },
		func() uint64 { return 1000 },
		func() string { return "suh-123" },
		func() []NeighborSnapshot { return []NeighborSnapshot{} },
		func() []PathSnapshot { return []PathSnapshot{} },
		func() int { return 5 },
	)

	data, err := diag.DumpState()
	if err != nil {
		t.Fatalf("DumpState failed: %v", err)
	}

	// Parse JSON
	var result map[string]interface{}
	err = json.Unmarshal(data, &result)
	if err != nil {
		t.Fatalf("JSON unmarshal failed: %v", err)
	}

	// Check for forbidden fields (case-insensitive)
	forbiddenFields := []string{
		"key", "private", "secret", "password", "token",
		"e2e", "master", "chain", "aead", "ticket",
		"CK_up", "CK_down", "E2EMasterKey",
	}

	jsonStr := strings.ToLower(string(data))

	for _, forbidden := range forbiddenFields {
		if strings.Contains(jsonStr, strings.ToLower(forbidden)) {
			t.Errorf("DumpState contains forbidden field or substring: %s", forbidden)
		}
	}
}

func TestDumpState_ContainsExpectedFields(t *testing.T) {
	diag := NewDiagnostics(
		func() string { return "test-node-id" },
		func() string { return "client" },
		func() string { return "STEADY" },
		func() string { return "FRESH" },
		func() time.Duration { return 1 * time.Hour },
		func() uint64 { return 1000 },
		func() string { return "suh-123" },
		func() []NeighborSnapshot { return []NeighborSnapshot{} },
		func() []PathSnapshot { return []PathSnapshot{} },
		func() int { return 5 },
	)

	snapshot, err := diag.GetSnapshot()
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}

	// Verify expected fields
	if snapshot.NodeID != "test-node-id" {
		t.Errorf("Expected NodeID 'test-node-id', got '%s'", snapshot.NodeID)
	}

	if snapshot.Role != "client" {
		t.Errorf("Expected Role 'client', got '%s'", snapshot.Role)
	}

	if snapshot.State != "STEADY" {
		t.Errorf("Expected State 'STEADY', got '%s'", snapshot.State)
	}

	if snapshot.Staleness != "FRESH" {
		t.Errorf("Expected Staleness 'FRESH', got '%s'", snapshot.Staleness)
	}

	if snapshot.MaxEpoch != 1000 {
		t.Errorf("Expected MaxEpoch 1000, got %d", snapshot.MaxEpoch)
	}

	if snapshot.ActiveFlows != 5 {
		t.Errorf("Expected ActiveFlows 5, got %d", snapshot.ActiveFlows)
	}
}

func TestFlowSnapshot_NoForbiddenFields(t *testing.T) {
	// Use reflection to ensure FlowSnapshot has no forbidden fields
	flowType := reflect.TypeOf(FlowSnapshot{})

	forbiddenFieldNames := []string{
		"E2EMasterKey",
		"CK_up",
		"CK_down",
		"PrivateKey",
		"Secret",
		"Key",
		"Token",
		"Ticket",
	}

	for i := 0; i < flowType.NumField(); i++ {
		field := flowType.Field(i)
		for _, forbidden := range forbiddenFieldNames {
			if strings.Contains(field.Name, forbidden) {
				t.Errorf("FlowSnapshot contains forbidden field: %s", field.Name)
			}
		}
	}
}

func TestDumpStateSnapshot_NoForbiddenFields(t *testing.T) {
	// Use reflection to ensure DumpStateSnapshot has no forbidden fields
	snapshotType := reflect.TypeOf(DumpStateSnapshot{})

	forbiddenFieldNames := []string{
		"PrivateKey",
		"SecretKey",
		"MasterKey",
		"ChainKey",
		"Token",
	}

	for i := 0; i < snapshotType.NumField(); i++ {
		field := snapshotType.Field(i)
		for _, forbidden := range forbiddenFieldNames {
			if strings.Contains(field.Name, forbidden) {
				t.Errorf("DumpStateSnapshot contains forbidden field: %s", field.Name)
			}
		}
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		duration time.Duration
		contains string // Expected substring in output
	}{
		{50 * time.Millisecond, "ms"},
		{1 * time.Second, "s"},
		{90 * time.Second, "1m"},
		{1 * time.Hour, "1h"},
		{25 * time.Hour, "25h"},
	}

	for _, tt := range tests {
		result := FormatDuration(tt.duration)
		if !strings.Contains(result, tt.contains) {
			t.Errorf("FormatDuration(%v): expected to contain '%s', got '%s'",
				tt.duration, tt.contains, result)
		}
	}
}

func TestFormatDuration_Negative(t *testing.T) {
	result := FormatDuration(-10 * time.Second)
	if result != "0s" {
		t.Errorf("FormatDuration(-10s): expected '0s', got '%s'", result)
	}
}

func TestFormatTimestamp(t *testing.T) {
	now := time.Now()
	result := FormatTimestamp(now)

	// Parse back to verify it's valid RFC3339
	parsed, err := time.Parse(time.RFC3339, result)
	if err != nil {
		t.Errorf("FormatTimestamp produced invalid RFC3339: %s", result)
	}

	// Should be within 1 second of original
	if parsed.Sub(now).Abs() > time.Second {
		t.Errorf("FormatTimestamp: parsed time differs from original by >1s")
	}
}

func TestFormatDurationUntil_Expired(t *testing.T) {
	past := time.Now().Add(-1 * time.Hour)
	result := FormatDurationUntil(past)

	if result != "expired" {
		t.Errorf("FormatDurationUntil(past): expected 'expired', got '%s'", result)
	}
}

func TestFormatDurationUntil_Future(t *testing.T) {
	future := time.Now().Add(1 * time.Hour)
	result := FormatDurationUntil(future)

	if !strings.Contains(result, "h") {
		t.Errorf("FormatDurationUntil(future): expected duration with 'h', got '%s'", result)
	}

	if result == "expired" {
		t.Errorf("FormatDurationUntil(future): should not be 'expired'")
	}
}
