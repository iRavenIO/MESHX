package observability

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestObservabilityController_Current(t *testing.T) {
	// Create poller with test Exit
	exitPub, exitPriv, _ := ed25519.GenerateKey(nil)
	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	server := createTestExitServer(t, exitID, exitPriv)
	defer server.Close()

	cfg := DefaultPollerConfig()
	exits := []ExitEndpoint{
		{ExitID: exitID, URL: server.URL, PublicKey: exitPub},
	}

	poller, err := NewPoller(cfg, exits)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	// Poll once to get data
	poller.pollAllExits()

	// Create controller
	exitNames := map[[32]byte]string{
		exitID: "Test Exit 1",
	}

	controller := NewObservabilityController(poller, exitNames)

	// Manually trigger aggregation (simulate background loop)
	reports := poller.GetSuccessfulReports()
	exitHealth := poller.GetExitHealth()
	controller.aggregator.MergeReports(reports, exitHealth)

	// Get snapshot
	snapshot := controller.Current()

	if snapshot == nil {
		t.Fatal("expected snapshot")
	}

	if snapshot.Summary.TotalNodes != 1 {
		t.Errorf("expected 1 node, got %d", snapshot.Summary.TotalNodes)
	}

	if len(snapshot.ExitHealth) != 1 {
		t.Errorf("expected 1 exit health entry, got %d", len(snapshot.ExitHealth))
	}

	// Check exit name mapping
	if len(snapshot.ExitHealth) > 0 {
		if snapshot.ExitHealth[0].ExitName != "Test Exit 1" {
			t.Errorf("expected exit name 'Test Exit 1', got %s", snapshot.ExitHealth[0].ExitName)
		}
	}

	if !snapshot.IsComplete {
		t.Error("expected complete visibility")
	}
}

func TestObservabilityController_IsEnabled(t *testing.T) {
	poller, _ := NewPoller(DefaultPollerConfig(), []ExitEndpoint{})

	controller := NewObservabilityController(poller, nil)

	if !controller.IsEnabled() {
		t.Error("expected controller to be enabled by default")
	}
}

func TestObservabilityController_GetWarnings_PartialVisibility(t *testing.T) {
	// Create two exits, one reachable, one unreachable
	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	exit2Pub, _, _ := ed25519.GenerateKey(nil)

	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	var exit2ID [32]byte
	copy(exit2ID[:], exit2Pub[:32])

	server1 := createTestExitServer(t, exit1ID, exit1Priv)
	defer server1.Close()

	cfg := DefaultPollerConfig()
	cfg.RequestTimeout = 100 * time.Millisecond

	exits := []ExitEndpoint{
		{ExitID: exit1ID, URL: server1.URL, PublicKey: exit1Pub},
		{ExitID: exit2ID, URL: "http://unreachable:9999", PublicKey: exit2Pub},
	}

	poller, _ := NewPoller(cfg, exits)
	poller.pollAllExits()

	controller := NewObservabilityController(poller, nil)

	// Manually trigger aggregation
	reports := poller.GetSuccessfulReports()
	exitHealth := poller.GetExitHealth()
	controller.aggregator.MergeReports(reports, exitHealth)

	warnings := controller.GetWarnings()

	// Should have partial visibility warning
	found := false
	for _, w := range warnings {
		if w.Code == "PARTIAL_VISIBILITY" {
			found = true
			if w.Level != WarningLevelWarning {
				t.Errorf("expected warning level, got %v", w.Level)
			}
		}
	}

	if !found {
		t.Error("expected PARTIAL_VISIBILITY warning")
	}
}

func TestObservabilityController_GetWarnings_NoExitsReachable(t *testing.T) {
	exit1Pub, _, _ := ed25519.GenerateKey(nil)
	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	cfg := DefaultPollerConfig()
	cfg.RequestTimeout = 100 * time.Millisecond

	exits := []ExitEndpoint{
		{ExitID: exit1ID, URL: "http://unreachable:9999", PublicKey: exit1Pub},
	}

	poller, _ := NewPoller(cfg, exits)
	poller.pollAllExits()

	controller := NewObservabilityController(poller, nil)

	// Manually trigger aggregation
	reports := poller.GetSuccessfulReports()
	exitHealth := poller.GetExitHealth()
	controller.aggregator.MergeReports(reports, exitHealth)

	warnings := controller.GetWarnings()

	// Should have no exits reachable error
	found := false
	for _, w := range warnings {
		if w.Code == "NO_EXITS_REACHABLE" {
			found = true
			if w.Level != WarningLevelError {
				t.Errorf("expected error level, got %v", w.Level)
			}
		}
	}

	if !found {
		t.Error("expected NO_EXITS_REACHABLE warning")
	}
}

func TestObservabilityController_GetWarnings_NoActiveNodes(t *testing.T) {
	exitPub, exitPriv, _ := ed25519.GenerateKey(nil)
	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create server with empty report
	server := httptest.NewServer(createEmptyReportHandler(t, exitID, exitPriv))
	defer server.Close()

	cfg := DefaultPollerConfig()
	exits := []ExitEndpoint{
		{ExitID: exitID, URL: server.URL, PublicKey: exitPub},
	}

	poller, _ := NewPoller(cfg, exits)
	poller.pollAllExits()

	controller := NewObservabilityController(poller, nil)

	// Manually trigger aggregation
	reports := poller.GetSuccessfulReports()
	exitHealth := poller.GetExitHealth()
	controller.aggregator.MergeReports(reports, exitHealth)

	warnings := controller.GetWarnings()

	// Should have no active nodes warning
	found := false
	for _, w := range warnings {
		if w.Code == "NO_ACTIVE_NODES" {
			found = true
			if w.Level != WarningLevelInfo {
				t.Errorf("expected info level, got %v", w.Level)
			}
		}
	}

	if !found {
		t.Error("expected NO_ACTIVE_NODES warning")
	}
}

func TestObservabilityController_StartStop(t *testing.T) {
	poller, _ := NewPoller(DefaultPollerConfig(), []ExitEndpoint{})

	controller := NewObservabilityController(poller, nil)

	controller.Start()

	// Allow aggregation loop to start
	time.Sleep(10 * time.Millisecond)

	if !controller.IsEnabled() {
		t.Error("expected controller to be enabled after start")
	}

	controller.Stop()

	// Allow time for graceful shutdown
	time.Sleep(10 * time.Millisecond)

	if controller.IsEnabled() {
		t.Error("expected controller to be disabled after stop")
	}
}

func TestWarningLevel_String(t *testing.T) {
	tests := []struct {
		level    WarningLevel
		expected string
	}{
		{WarningLevelInfo, "INFO"},
		{WarningLevelWarning, "WARNING"},
		{WarningLevelError, "ERROR"},
		{WarningLevel(99), "UNKNOWN"},
	}

	for _, tt := range tests {
		result := tt.level.String()
		if result != tt.expected {
			t.Errorf("WarningLevel(%d).String() = %s, want %s", tt.level, result, tt.expected)
		}
	}
}

func TestFormatExitID(t *testing.T) {
	var exitID [32]byte
	exitID[0] = 0xAB
	exitID[1] = 0xCD
	exitID[2] = 0xEF
	exitID[3] = 0x12

	formatted := FormatExitID(exitID)

	// Should be 8 hex characters (4 bytes)
	if len(formatted) != 8 {
		t.Errorf("expected 8 characters, got %d: %s", len(formatted), formatted)
	}

	if formatted != "abcdef12" {
		t.Errorf("expected abcdef12, got %s", formatted)
	}
}

func TestSnapshot_ToJSON(t *testing.T) {
	snapshot := &Snapshot{
		Summary: NetworkSummary{
			ActiveClients: 10,
			ActiveRelays:  5,
			ActiveExits:   2,
			TotalNodes:    17,
		},
		ExitHealth: []ExitHealthDetail{
			{
				ExitName:  "Exit1",
				Success:   true,
				NodesSeen: 17,
			},
		},
		TopRegions: []RegionCount{
			{Region: "us-west", Count: 10},
		},
		TopASNs: []ASNCount{
			{ASN: "AS1234", Count: 5},
		},
		Warnings: []Warning{
			{
				Level:   WarningLevelInfo,
				Code:    "TEST",
				Message: "test warning",
			},
		},
		Timestamp:  time.Now(),
		IsComplete: true,
	}

	jsonData := snapshot.ToJSON()

	// Check top-level keys
	if _, ok := jsonData["summary"]; !ok {
		t.Error("expected summary key")
	}

	if _, ok := jsonData["exit_health"]; !ok {
		t.Error("expected exit_health key")
	}

	if _, ok := jsonData["top_regions"]; !ok {
		t.Error("expected top_regions key")
	}

	if _, ok := jsonData["top_asns"]; !ok {
		t.Error("expected top_asns key")
	}

	if _, ok := jsonData["warnings"]; !ok {
		t.Error("expected warnings key")
	}

	if _, ok := jsonData["timestamp"]; !ok {
		t.Error("expected timestamp key")
	}

	if _, ok := jsonData["is_complete"]; !ok {
		t.Error("expected is_complete key")
	}

	// Check summary content
	summary := jsonData["summary"].(map[string]interface{})
	if summary["active_clients"] != 10 {
		t.Errorf("expected 10 active_clients, got %v", summary["active_clients"])
	}
}

// Helper function to create an empty report handler
func createEmptyReportHandler(t *testing.T, exitID [32]byte, exitPriv ed25519.PrivateKey) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ps := NewPresenceStore(DefaultPresenceStoreConfig())
		defer ps.Close()

		// No nodes added - empty report

		gen := NewReportGenerator(exitID, exitPriv, DefaultReportGeneratorConfig())
		report, err := gen.GenerateReport(ps)
		if err != nil {
			t.Fatalf("failed to generate empty report: %v", err)
		}

		response := &proto.PresenceReportResponse{
			Result: &proto.PresenceReportResponse_Report{
				Report: report,
			},
		}

		opts := protojson.MarshalOptions{
			UseProtoNames:   true,
			EmitUnpopulated: false,
		}

		jsonData, _ := opts.Marshal(response)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(jsonData)
	})
}
