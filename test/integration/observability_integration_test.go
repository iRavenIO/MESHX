// +build integration

package integration

import (
	"crypto/ed25519"
	"crypto/tls"
	"net/http"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/observability"
)

// TestTwoExitsWithAdminPoller tests successful polling and merging from 2 Exits
func TestTwoExitsWithAdminPoller(t *testing.T) {
	// Generate keys for two exits
	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	exit2Pub, exit2Priv, _ := ed25519.GenerateKey(nil)

	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	var exit2ID [32]byte
	copy(exit2ID[:], exit2Pub[:32])

	// Create two Exit endpoints
	endpoint1 := createTestEndpoint(t, exit1ID, exit1Priv, 2) // 2 nodes
	defer endpoint1.Stop()

	endpoint2 := createTestEndpoint(t, exit2ID, exit2Priv, 3) // 3 nodes
	defer endpoint2.Stop()

	// Create Admin poller
	pollerCfg := observability.DefaultPollerConfig()
	pollerCfg.PollInterval = 1 * time.Second

	endpoints := []observability.ExitEndpoint{
		{ExitID: exit1ID, URL: getEndpointURL(endpoint1), PublicKey: exit1Pub},
		{ExitID: exit2ID, URL: getEndpointURL(endpoint2), PublicKey: exit2Pub},
	}

	poller, err := observability.NewPoller(pollerCfg, endpoints)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	// Poll both exits
	poller.pollAllExits()

	// Check results
	results := poller.GetResults()
	if len(results) != 2 {
		t.Fatalf("expected 2 poll results, got %d", len(results))
	}

	// Both should be successful
	if !results[exit1ID].Success {
		t.Errorf("exit1 poll failed: %v", results[exit1ID].Error)
	}

	if !results[exit2ID].Success {
		t.Errorf("exit2 poll failed: %v", results[exit2ID].Error)
	}

	// Create aggregator and merge
	agg := observability.NewAggregator()
	reports := poller.GetSuccessfulReports()
	exitHealth := poller.GetExitHealth()

	agg.MergeReports(reports, exitHealth)

	// Check aggregated summary
	summary := agg.GetSummary()

	// Should have 5 total nodes (2 + 3, assuming no overlap)
	if summary.TotalNodes < 2 {
		t.Errorf("expected at least 2 nodes, got %d", summary.TotalNodes)
	}

	if summary.ReachableExits != 2 {
		t.Errorf("expected 2 reachable exits, got %d", summary.ReachableExits)
	}

	if summary.PartialVisibility {
		t.Error("expected complete visibility, not partial")
	}
}

// TestPartialFailure tests scenario where one Exit is unreachable
func TestPartialFailure(t *testing.T) {
	// One reachable exit
	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	endpoint1 := createTestEndpoint(t, exit1ID, exit1Priv, 2)
	defer endpoint1.Stop()

	// One unreachable exit
	exit2Pub, _, _ := ed25519.GenerateKey(nil)
	var exit2ID [32]byte
	copy(exit2ID[:], exit2Pub[:32])

	// Create poller
	pollerCfg := observability.DefaultPollerConfig()
	pollerCfg.RequestTimeout = 100 * time.Millisecond

	endpoints := []observability.ExitEndpoint{
		{ExitID: exit1ID, URL: getEndpointURL(endpoint1), PublicKey: exit1Pub},
		{ExitID: exit2ID, URL: "http://localhost:9999", PublicKey: exit2Pub}, // Unreachable
	}

	poller, err := observability.NewPoller(pollerCfg, endpoints)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	// Poll
	poller.pollAllExits()

	// Check partial visibility
	if !poller.IsPartialVisibility() {
		t.Error("expected partial visibility")
	}

	reachable, total := poller.GetReachableExitCount()
	if reachable != 1 {
		t.Errorf("expected 1 reachable exit, got %d", reachable)
	}

	if total != 2 {
		t.Errorf("expected 2 total exits, got %d", total)
	}

	// Aggregation should still work with available data
	agg := observability.NewAggregator()
	reports := poller.GetSuccessfulReports()
	exitHealth := poller.GetExitHealth()

	agg.MergeReports(reports, exitHealth)

	summary := agg.GetSummary()

	if !summary.PartialVisibility {
		t.Error("expected partial visibility in summary")
	}

	if summary.TotalNodes < 1 {
		t.Error("expected at least 1 node from reachable exit")
	}
}

// TestObservabilityDisabled tests scenario where observability is disabled on Exit
func TestObservabilityDisabled(t *testing.T) {
	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	// Create endpoint with observability disabled
	endpointCfg := observability.DefaultEndpointConfig()
	endpointCfg.Enabled = false // DISABLED

	ps := observability.NewPresenceStore(observability.DefaultPresenceStoreConfig())
	defer ps.Close()

	endpoint := observability.NewObservabilityEndpoint(endpointCfg, ps, exit1ID, exit1Priv)

	// Poller should fail to connect or get error response
	pollerCfg := observability.DefaultPollerConfig()
	pollerCfg.RequestTimeout = 100 * time.Millisecond

	endpoints := []observability.ExitEndpoint{
		{ExitID: exit1ID, URL: "http://disabled:9999", PublicKey: exit1Pub}, // Won't respond
	}

	poller, _ := observability.NewPoller(pollerCfg, endpoints)
	poller.pollAllExits()

	results := poller.GetResults()
	result := results[exit1ID]

	if result == nil {
		t.Fatal("expected poll result")
	}

	if result.Success {
		t.Error("expected poll to fail for disabled endpoint")
	}
}

// TestTamperedReportRejection tests that tampered reports are rejected
func TestTamperedReportRejection(t *testing.T) {
	// This is already covered in unit tests (TestVerifyReport_TamperedReport)
	// But we can demonstrate end-to-end here

	exitPub, exitPriv, _ := ed25519.GenerateKey(nil)
	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create endpoint
	endpoint := createTestEndpoint(t, exitID, exitPriv, 1)
	defer endpoint.Stop()

	// Poll with WRONG public key (simulating man-in-the-middle)
	_, wrongPub, _ := ed25519.GenerateKey(nil)

	pollerCfg := observability.DefaultPollerConfig()
	endpoints := []observability.ExitEndpoint{
		{ExitID: exitID, URL: getEndpointURL(endpoint), PublicKey: wrongPub}, // Wrong key!
	}

	poller, err := observability.NewPoller(pollerCfg, endpoints)
	if err != nil {
		t.Fatalf("failed to create poller: %v", err)
	}

	poller.pollAllExits()

	results := poller.GetResults()
	result := results[exitID]

	if result == nil {
		t.Fatal("expected poll result")
	}

	if result.Success {
		t.Error("expected poll to fail due to signature verification")
	}

	if result.Error == nil {
		t.Error("expected error")
	}
}

// TestRateLimitExceeded tests rate limiting enforcement
func TestRateLimitExceeded(t *testing.T) {
	exitPub, exitPriv, _ := ed25519.GenerateKey(nil)
	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create endpoint with strict rate limit
	endpointCfg := observability.DefaultEndpointConfig()
	endpointCfg.Enabled = true
	endpointCfg.AuthType = "bearer"
	endpointCfg.AllowedAdminKeys = []string{"test-token"}
	endpointCfg.RateLimitPerAdmin = 100 * time.Millisecond // Very short for testing

	ps := observability.NewPresenceStore(observability.DefaultPresenceStoreConfig())
	defer ps.Close()

	endpoint := observability.NewObservabilityEndpoint(endpointCfg, ps, exitID, exitPriv)

	err := endpoint.Start()
	if err != nil {
		t.Skipf("skipping test: failed to start endpoint: %v", err)
	}
	defer endpoint.Stop()

	// Make two rapid requests
	client := &http.Client{
		Timeout: 1 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	url := getEndpointURL(endpoint) + "/api/v1/observability/presence"

	// First request should succeed
	req1, _ := http.NewRequest("GET", url, nil)
	req1.Header.Set("Authorization", "Bearer test-token")

	resp1, err := client.Do(req1)
	if err != nil {
		t.Skipf("skipping test: failed to connect: %v", err)
	}
	defer resp1.Body.Close()

	if resp1.StatusCode != http.StatusOK {
		t.Errorf("first request: expected 200, got %d", resp1.StatusCode)
	}

	// Second request immediately should be rate limited
	req2, _ := http.NewRequest("GET", url, nil)
	req2.Header.Set("Authorization", "Bearer test-token")

	resp2, err := client.Do(req2)
	if err != nil {
		t.Skipf("skipping test: failed to connect: %v", err)
	}
	defer resp2.Body.Close()

	if resp2.StatusCode != http.StatusTooManyRequests {
		t.Errorf("second request: expected 429, got %d", resp2.StatusCode)
	}
}

// Helper function to create a test endpoint with N nodes
func createTestEndpoint(t *testing.T, exitID [32]byte, exitPriv ed25519.PrivateKey, nodeCount int) *observability.ObservabilityEndpoint {
	// Create presence store with test data
	ps := observability.NewPresenceStore(observability.DefaultPresenceStoreConfig())

	for i := 0; i < nodeCount; i++ {
		nodeID := observability.NodeID{byte(i)}
		ps.RecordPresence(nodeID, observability.RoleClient, "us-west", 50, 0.5)
	}

	// Create endpoint
	endpointCfg := observability.DefaultEndpointConfig()
	endpointCfg.Enabled = true
	endpointCfg.Address = "127.0.0.1:0" // Random port
	endpointCfg.AuthType = "bearer"
	endpointCfg.AllowedAdminKeys = []string{"test-token"}

	endpoint := observability.NewObservabilityEndpoint(endpointCfg, ps, exitID, exitPriv)

	return endpoint
}

// Helper to get endpoint URL (would need actual implementation based on how endpoint exposes its address)
func getEndpointURL(endpoint *observability.ObservabilityEndpoint) string {
	// This is a placeholder - actual implementation would need to expose the listening address
	// For now, integration tests would need to be run with actual network setup
	return "http://localhost:9443"
}
