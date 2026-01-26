package observability

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

func TestAggregator_MergeReports_SingleReport(t *testing.T) {
	agg := NewAggregator()

	// Create test report
	report := createTestReport(t, 2)

	// Create exit health
	var exitID [32]byte
	copy(exitID[:], report.ExitId)

	exitHealth := map[[32]byte]ExitHealthStatus{
		exitID: {
			ExitID:       exitID,
			LastPollTime: time.Now(),
			Success:      true,
			NodesSeen:    2,
		},
	}

	// Merge single report
	agg.MergeReports([]*proto.PresenceReport{report}, exitHealth)

	// Check summary
	summary := agg.GetSummary()

	if summary.TotalNodes != 2 {
		t.Errorf("expected 2 total nodes, got %d", summary.TotalNodes)
	}

	if summary.ActiveClients != 1 {
		t.Errorf("expected 1 client, got %d", summary.ActiveClients)
	}

	if summary.ActiveRelays != 1 {
		t.Errorf("expected 1 relay, got %d", summary.ActiveRelays)
	}

	if summary.ReachableExits != 1 {
		t.Errorf("expected 1 reachable exit, got %d", summary.ReachableExits)
	}
}

func TestAggregator_MergeReports_Deduplication(t *testing.T) {
	agg := NewAggregator()

	// Create two reports with overlapping nodes
	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	exit2Pub, exit2Priv, _ := ed25519.GenerateKey(nil)

	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	var exit2ID [32]byte
	copy(exit2ID[:], exit2Pub[:32])

	// Both reports contain the same node
	sharedNodeID := NodeID{0x01}

	report1 := createTestReportWithNodes(t, exit1ID, exit1Priv, []NodeID{sharedNodeID})
	report2 := createTestReportWithNodes(t, exit2ID, exit2Priv, []NodeID{sharedNodeID})

	exitHealth := map[[32]byte]ExitHealthStatus{
		exit1ID: {ExitID: exit1ID, Success: true, NodesSeen: 1},
		exit2ID: {ExitID: exit2ID, Success: true, NodesSeen: 1},
	}

	// Merge both reports
	agg.MergeReports([]*proto.PresenceReport{report1, report2}, exitHealth)

	// Should have only 1 unique node
	summary := agg.GetSummary()
	if summary.TotalNodes != 1 {
		t.Errorf("expected 1 unique node after deduplication, got %d", summary.TotalNodes)
	}

	// Check merged node
	nodes := agg.GetNodes()
	if len(nodes) != 1 {
		t.Fatalf("expected 1 merged node, got %d", len(nodes))
	}

	node := nodes[0]
	if len(node.SeenByExits) != 2 {
		t.Errorf("expected node seen by 2 exits, got %d", len(node.SeenByExits))
	}
}

func TestAggregator_MergeReports_FirstSeenLastSeen(t *testing.T) {
	agg := NewAggregator()

	exit1Pub, exit1Priv, _ := ed25519.GenerateKey(nil)
	exit2Pub, exit2Priv, _ := ed25519.GenerateKey(nil)

	var exit1ID [32]byte
	copy(exit1ID[:], exit1Pub[:32])

	var exit2ID [32]byte
	copy(exit2ID[:], exit2Pub[:32])

	sharedNodeID := NodeID{0x01}

	// Report 1: FirstSeen = 100, LastSeen = 200
	ps1 := NewPresenceStore(DefaultPresenceStoreConfig())
	ps1.RecordPresence(sharedNodeID, RoleClient, "us-west", 50, 0.5)

	gen1 := NewReportGenerator(exit1ID, exit1Priv, DefaultReportGeneratorConfig())
	report1, _ := gen1.GenerateReport(ps1)
	ps1.Close()

	// Manually adjust timestamps for test
	report1.Nodes[0].FirstSeen = 100
	report1.Nodes[0].LastSeen = 200

	// Wait a bit
	time.Sleep(10 * time.Millisecond)

	// Report 2: FirstSeen = 150, LastSeen = 250
	ps2 := NewPresenceStore(DefaultPresenceStoreConfig())
	ps2.RecordPresence(sharedNodeID, RoleClient, "us-west", 50, 0.5)

	gen2 := NewReportGenerator(exit2ID, exit2Priv, DefaultReportGeneratorConfig())
	report2, _ := gen2.GenerateReport(ps2)
	ps2.Close()

	// Manually adjust timestamps
	report2.Nodes[0].FirstSeen = 150
	report2.Nodes[0].LastSeen = 250

	exitHealth := map[[32]byte]ExitHealthStatus{
		exit1ID: {ExitID: exit1ID, Success: true, NodesSeen: 1},
		exit2ID: {ExitID: exit2ID, Success: true, NodesSeen: 1},
	}

	agg.MergeReports([]*proto.PresenceReport{report1, report2}, exitHealth)

	nodes := agg.GetNodes()
	if len(nodes) != 1 {
		t.Fatalf("expected 1 merged node, got %d", len(nodes))
	}

	node := nodes[0]

	// FirstSeen should be min (100)
	if node.FirstSeen.Unix() != 100 {
		t.Errorf("expected FirstSeen = 100, got %d", node.FirstSeen.Unix())
	}

	// LastSeen should be max (250)
	if node.LastSeen.Unix() != 250 {
		t.Errorf("expected LastSeen = 250, got %d", node.LastSeen.Unix())
	}
}

func TestAggregator_GetTopRegions(t *testing.T) {
	agg := NewAggregator()

	// Create report with nodes in different regions
	exitPub, exitPriv, _ := ed25519.GenerateKey(nil)
	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	// 5 nodes in us-west, 3 in eu-central, 2 in ap-east
	for i := 0; i < 5; i++ {
		ps.RecordPresence(NodeID{byte(i)}, RoleClient, "us-west", 50, 0.5)
	}
	for i := 5; i < 8; i++ {
		ps.RecordPresence(NodeID{byte(i)}, RoleClient, "eu-central", 50, 0.5)
	}
	for i := 8; i < 10; i++ {
		ps.RecordPresence(NodeID{byte(i)}, RoleClient, "ap-east", 50, 0.5)
	}

	gen := NewReportGenerator(exitID, exitPriv, DefaultReportGeneratorConfig())
	report, _ := gen.GenerateReport(ps)

	exitHealth := map[[32]byte]ExitHealthStatus{
		exitID: {ExitID: exitID, Success: true, NodesSeen: 10},
	}

	agg.MergeReports([]*proto.PresenceReport{report}, exitHealth)

	// Get top 2 regions
	topRegions := agg.GetTopRegions(2)

	if len(topRegions) != 2 {
		t.Fatalf("expected 2 regions, got %d", len(topRegions))
	}

	// Should be sorted by count descending
	if topRegions[0].Region != "us-west" || topRegions[0].Count != 5 {
		t.Errorf("expected us-west with 5, got %s with %d", topRegions[0].Region, topRegions[0].Count)
	}

	if topRegions[1].Region != "eu-central" || topRegions[1].Count != 3 {
		t.Errorf("expected eu-central with 3, got %s with %d", topRegions[1].Region, topRegions[1].Count)
	}
}

func TestAggregator_GetTopASNs(t *testing.T) {
	agg := NewAggregator()

	exitPub, exitPriv, _ := ed25519.GenerateKey(nil)
	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	// 4 nodes in AS1234, 2 in AS5678
	for i := 0; i < 4; i++ {
		ps.RecordPresence(NodeID{byte(i)}, RoleClient, "AS1234", 50, 0.5)
	}
	for i := 4; i < 6; i++ {
		ps.RecordPresence(NodeID{byte(i)}, RoleClient, "AS5678", 50, 0.5)
	}

	gen := NewReportGenerator(exitID, exitPriv, DefaultReportGeneratorConfig())
	report, _ := gen.GenerateReport(ps)

	exitHealth := map[[32]byte]ExitHealthStatus{
		exitID: {ExitID: exitID, Success: true, NodesSeen: 6},
	}

	agg.MergeReports([]*proto.PresenceReport{report}, exitHealth)

	// Get top ASNs
	topASNs := agg.GetTopASNs(10)

	if len(topASNs) != 2 {
		t.Fatalf("expected 2 ASNs, got %d", len(topASNs))
	}

	// Should be sorted by count descending
	if topASNs[0].ASN != "AS1234" || topASNs[0].Count != 4 {
		t.Errorf("expected AS1234 with 4, got %s with %d", topASNs[0].ASN, topASNs[0].Count)
	}

	if topASNs[1].ASN != "AS5678" || topASNs[1].Count != 2 {
		t.Errorf("expected AS5678 with 2, got %s with %d", topASNs[1].ASN, topASNs[1].Count)
	}
}

func TestAggregator_PartialVisibility(t *testing.T) {
	agg := NewAggregator()

	exitPub, _, _ := ed25519.GenerateKey(nil)
	var exit1ID [32]byte
	copy(exit1ID[:], exitPub[:32])

	var exit2ID [32]byte
	exit2ID[0] = 0xFF // Different exit

	report := createTestReport(t, 1)

	// One exit reachable, one unreachable
	exitHealth := map[[32]byte]ExitHealthStatus{
		exit1ID: {ExitID: exit1ID, Success: true, NodesSeen: 1},
		exit2ID: {ExitID: exit2ID, Success: false, Error: "unreachable"},
	}

	agg.MergeReports([]*proto.PresenceReport{report}, exitHealth)

	summary := agg.GetSummary()

	if summary.TotalExits != 2 {
		t.Errorf("expected 2 total exits, got %d", summary.TotalExits)
	}

	if summary.ReachableExits != 1 {
		t.Errorf("expected 1 reachable exit, got %d", summary.ReachableExits)
	}

	if !summary.PartialVisibility {
		t.Error("expected partial visibility flag to be true")
	}
}

func TestAggregator_FreshMerge(t *testing.T) {
	agg := NewAggregator()

	// First merge
	report1 := createTestReport(t, 2)
	var exitID [32]byte
	copy(exitID[:], report1.ExitId)

	exitHealth1 := map[[32]byte]ExitHealthStatus{
		exitID: {ExitID: exitID, Success: true, NodesSeen: 2},
	}

	agg.MergeReports([]*proto.PresenceReport{report1}, exitHealth1)

	summary1 := agg.GetSummary()
	if summary1.TotalNodes != 2 {
		t.Errorf("first merge: expected 2 nodes, got %d", summary1.TotalNodes)
	}

	// Second merge with different report (fresh merge, not cumulative)
	report2 := createTestReport(t, 1)
	agg.MergeReports([]*proto.PresenceReport{report2}, exitHealth1)

	summary2 := agg.GetSummary()
	if summary2.TotalNodes != 1 {
		t.Errorf("second merge: expected 1 node (fresh), got %d", summary2.TotalNodes)
	}
}

func TestAggregator_EmptyReports(t *testing.T) {
	agg := NewAggregator()

	// Merge empty reports
	agg.MergeReports([]*proto.PresenceReport{}, map[[32]byte]ExitHealthStatus{})

	summary := agg.GetSummary()

	if summary.TotalNodes != 0 {
		t.Errorf("expected 0 nodes, got %d", summary.TotalNodes)
	}

	if summary.ActiveClients != 0 {
		t.Errorf("expected 0 clients, got %d", summary.ActiveClients)
	}
}

// Helper function to create a test report with N nodes
func createTestReport(t *testing.T, nodeCount int) *proto.PresenceReport {
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	for i := 0; i < nodeCount; i++ {
		nodeID := NodeID{byte(i)}
		role := RoleClient
		if i%2 == 1 {
			role = RoleRelay
		}
		ps.RecordPresence(nodeID, role, "us-west", 50, 0.5)
	}

	gen := NewReportGenerator(exitID, exitPriv, DefaultReportGeneratorConfig())
	report, err := gen.GenerateReport(ps)
	if err != nil {
		t.Fatalf("failed to generate report: %v", err)
	}

	return report
}

// Helper function to create a test report with specific nodes
func createTestReportWithNodes(t *testing.T, exitID [32]byte, exitPriv ed25519.PrivateKey, nodes []NodeID) *proto.PresenceReport {
	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	for _, nodeID := range nodes {
		ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)
	}

	gen := NewReportGenerator(exitID, exitPriv, DefaultReportGeneratorConfig())
	report, err := gen.GenerateReport(ps)
	if err != nil {
		t.Fatalf("failed to generate report: %v", err)
	}

	return report
}
