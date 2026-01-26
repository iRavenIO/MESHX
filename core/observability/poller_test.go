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

func TestPoller_PollExit_Success(t *testing.T) {
	// Generate test keys
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create mock Exit server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Create test report
		ps := NewPresenceStore(DefaultPresenceStoreConfig())
		defer ps.Close()

		nodeID := NodeID{0x01}
		ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

		gen := NewReportGenerator(exitID, exitPriv, DefaultReportGeneratorConfig())
		report, err := gen.GenerateReport(ps)
		if err != nil {
			t.Fatalf("failed to generate report: %v", err)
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
	}))
	defer server.Close()

	// Create poller
	cfg := DefaultPollerConfig()
	cfg.RequestTimeout = 5 * time.Second

	exits := []ExitEndpoint{
		{
			ExitID:    exitID,
			URL:       server.URL,
			PublicKey: exitPub,
		},
	}

	poller, err := NewPoller(cfg, exits)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	// Poll the exit
	poller.pollAllExits()

	// Check results
	results := poller.GetResults()
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}

	result := results[exitID]
	if result == nil {
		t.Fatal("expected result for exit")
	}

	if !result.Success {
		t.Errorf("expected successful poll, got error: %v", result.Error)
	}

	if result.Report == nil {
		t.Error("expected report")
	}

	if len(result.Report.Nodes) != 1 {
		t.Errorf("expected 1 node, got %d", len(result.Report.Nodes))
	}
}

func TestPoller_PollExit_SignatureVerificationFailure(t *testing.T) {
	// Generate two key pairs (report signed with wrong key)
	exitPub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	_, wrongPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate wrong key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create mock Exit server that signs with wrong key
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ps := NewPresenceStore(DefaultPresenceStoreConfig())
		defer ps.Close()

		nodeID := NodeID{0x01}
		ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

		// Sign with wrong private key
		gen := NewReportGenerator(exitID, wrongPriv, DefaultReportGeneratorConfig())
		report, err := gen.GenerateReport(ps)
		if err != nil {
			t.Fatalf("failed to generate report: %v", err)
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
	}))
	defer server.Close()

	// Create poller with correct public key
	cfg := DefaultPollerConfig()
	exits := []ExitEndpoint{
		{
			ExitID:    exitID,
			URL:       server.URL,
			PublicKey: exitPub, // Correct public key
		},
	}

	poller, err := NewPoller(cfg, exits)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	// Poll should fail signature verification
	poller.pollAllExits()

	results := poller.GetResults()
	result := results[exitID]

	if result == nil {
		t.Fatal("expected result")
	}

	if result.Success {
		t.Error("expected poll to fail signature verification")
	}

	if result.Error == nil {
		t.Error("expected error")
	}
}

func TestPoller_PollExit_ExitIDMismatch(t *testing.T) {
	// Generate keys for two different exits
	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	exit2Pub, _, _ := ed25519.GenerateKey(nil)

	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	var exit2ID [32]byte
	copy(exit2ID[:], exit2Pub[:32])

	// Server claims to be exit1 but reports exit2's ID
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ps := NewPresenceStore(DefaultPresenceStoreConfig())
		defer ps.Close()

		nodeID := NodeID{0x01}
		ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

		// Report with wrong exit ID
		gen := NewReportGenerator(exit2ID, exit1Priv, DefaultReportGeneratorConfig())
		report, err := gen.GenerateReport(ps)
		if err != nil {
			t.Fatalf("failed to generate report: %v", err)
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
	}))
	defer server.Close()

	cfg := DefaultPollerConfig()
	exits := []ExitEndpoint{
		{
			ExitID:    exit1ID, // Expect exit1
			URL:       server.URL,
			PublicKey: exit1Pub,
		},
	}

	poller, err := NewPoller(cfg, exits)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	poller.pollAllExits()

	results := poller.GetResults()
	result := results[exit1ID]

	if result == nil {
		t.Fatal("expected result")
	}

	if result.Success {
		t.Error("expected poll to fail due to exit_id mismatch")
	}

	if result.Error == nil {
		t.Error("expected error")
	}
}

func TestPoller_GetSuccessfulReports(t *testing.T) {
	// Generate test keys
	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	exit2Pub, exit2Priv, _ := ed25519.GenerateKey(nil)

	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	var exit2ID [32]byte
	copy(exit2ID[:], exit2Pub[:32])

	// Create two mock servers
	server1 := createTestExitServer(t, exit1ID, exit1Priv)
	defer server1.Close()

	server2 := createTestExitServer(t, exit2ID, exit2Priv)
	defer server2.Close()

	cfg := DefaultPollerConfig()
	exits := []ExitEndpoint{
		{ExitID: exit1ID, URL: server1.URL, PublicKey: exit1Pub},
		{ExitID: exit2ID, URL: server2.URL, PublicKey: exit2Pub},
	}

	poller, err := NewPoller(cfg, exits)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	poller.pollAllExits()

	// Get successful reports
	reports := poller.GetSuccessfulReports()

	if len(reports) != 2 {
		t.Errorf("expected 2 successful reports, got %d", len(reports))
	}
}

func TestPoller_GetExitHealth(t *testing.T) {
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

	poller.pollAllExits()

	// Get exit health
	health := poller.GetExitHealth()

	if len(health) != 1 {
		t.Fatalf("expected 1 health entry, got %d", len(health))
	}

	exitHealth := health[exitID]
	if !exitHealth.Success {
		t.Errorf("expected success, got error: %v", exitHealth.Error)
	}

	if exitHealth.NodesSeen != 1 {
		t.Errorf("expected 1 node seen, got %d", exitHealth.NodesSeen)
	}
}

func TestPoller_IsPartialVisibility(t *testing.T) {
	// One good exit, one unreachable
	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	exit2Pub, _, _ := ed25519.GenerateKey(nil)

	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	var exit2ID [32]byte
	copy(exit2ID[:], exit2Pub[:32])

	server1 := createTestExitServer(t, exit1ID, exit1Priv)
	defer server1.Close()

	cfg := DefaultPollerConfig()
	cfg.RequestTimeout = 100 * time.Millisecond // Short timeout

	exits := []ExitEndpoint{
		{ExitID: exit1ID, URL: server1.URL, PublicKey: exit1Pub},
		{ExitID: exit2ID, URL: "http://unreachable:9999", PublicKey: exit2Pub},
	}

	poller, err := NewPoller(cfg, exits)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	poller.pollAllExits()

	// Should have partial visibility
	if !poller.IsPartialVisibility() {
		t.Error("expected partial visibility")
	}

	reachable, total := poller.GetReachableExitCount()
	if reachable != 1 {
		t.Errorf("expected 1 reachable, got %d", reachable)
	}
	if total != 2 {
		t.Errorf("expected 2 total, got %d", total)
	}
}

func TestPoller_ErrorResponse(t *testing.T) {
	exitPub, _, _ := ed25519.GenerateKey(nil)

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Server returns error response
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := &proto.PresenceReportResponse{
			Result: &proto.PresenceReportResponse_Error{
				Error: &proto.ErrorResponse{
					ErrorCode: "TEST_ERROR",
					Message:   "test error message",
				},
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
	}))
	defer server.Close()

	cfg := DefaultPollerConfig()
	exits := []ExitEndpoint{
		{ExitID: exitID, URL: server.URL, PublicKey: exitPub},
	}

	poller, err := NewPoller(cfg, exits)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	poller.pollAllExits()

	results := poller.GetResults()
	result := results[exitID]

	if result.Success {
		t.Error("expected failure for error response")
	}

	if result.Error == nil {
		t.Error("expected error")
	}
}

// Helper function to create a test Exit server
func createTestExitServer(t *testing.T, exitID [32]byte, exitPriv ed25519.PrivateKey) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ps := NewPresenceStore(DefaultPresenceStoreConfig())
		defer ps.Close()

		nodeID := NodeID{0x01}
		ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

		gen := NewReportGenerator(exitID, exitPriv, DefaultReportGeneratorConfig())
		report, err := gen.GenerateReport(ps)
		if err != nil {
			t.Fatalf("failed to generate report: %v", err)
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
	}))
}
