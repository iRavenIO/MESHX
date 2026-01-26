package observability

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

func TestGenerateReport_Success(t *testing.T) {
	// Generate test key pair
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create store with test data
	cfg := DefaultPresenceStoreConfig()
	cfg.WindowDuration = 5 * time.Minute
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	// Add some test nodes
	nodeID1 := NodeID{0x01}
	nodeID2 := NodeID{0x02}
	ps.RecordPresence(nodeID1, RoleClient, "us-west", 50, 0.5)
	ps.RecordPresence(nodeID2, RoleRelay, "eu-central", 100, 1.5)

	// Create report generator
	genCfg := DefaultReportGeneratorConfig()
	gen := NewReportGenerator(exitID, exitPriv, genCfg)

	// Generate report
	report, err := gen.GenerateReport(ps)
	if err != nil {
		t.Fatalf("failed to generate report: %v", err)
	}

	// Validate report fields
	if report.ProtoVersion != 0x0003 {
		t.Errorf("wrong proto version: %d", report.ProtoVersion)
	}

	if len(report.ExitId) != 32 {
		t.Errorf("wrong exit_id length: %d", len(report.ExitId))
	}

	var reportExitID [32]byte
	copy(reportExitID[:], report.ExitId)
	if reportExitID != exitID {
		t.Errorf("exit_id mismatch")
	}

	if len(report.ReportId) != 16 {
		t.Errorf("wrong report_id length: %d", len(report.ReportId))
	}

	if len(report.Nodes) != 2 {
		t.Errorf("expected 2 nodes, got %d", len(report.Nodes))
	}

	if len(report.ExitSignature) != ed25519.SignatureSize {
		t.Errorf("wrong signature length: %d", len(report.ExitSignature))
	}

	// Verify signature
	if err := VerifyReport(report, exitPub); err != nil {
		t.Errorf("signature verification failed: %v", err)
	}
}

func TestGenerateReport_SizeLimit(t *testing.T) {
	// Generate test key pair
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create store with many nodes
	cfg := DefaultPresenceStoreConfig()
	cfg.MaxNodes = 6000 // More than max report size
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	// Add 5001 nodes (exceeds max 5000)
	for i := 0; i < 5001; i++ {
		nodeID := NodeID{byte(i >> 8), byte(i & 0xff)}
		ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)
	}

	// Create report generator with default max (5000)
	genCfg := DefaultReportGeneratorConfig()
	gen := NewReportGenerator(exitID, exitPriv, genCfg)

	// Generate report should fail
	_, err = gen.GenerateReport(ps)
	if err == nil {
		t.Fatal("expected error for too many nodes")
	}

	if err != ErrReportTooLarge && err.Error() != "observability: report exceeds max nodes: 5001 nodes > 5000 max" {
		t.Errorf("expected ErrReportTooLarge, got: %v", err)
	}
}

func TestGenerateReport_WindowLimit(t *testing.T) {
	// Generate test key pair
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create store with large window
	cfg := DefaultPresenceStoreConfig()
	cfg.WindowDuration = 20 * time.Minute // Exceeds max 15 minutes
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x01}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	// Create report generator with default max window (15 min)
	genCfg := DefaultReportGeneratorConfig()
	gen := NewReportGenerator(exitID, exitPriv, genCfg)

	// Generate report should fail
	_, err = gen.GenerateReport(ps)
	if err == nil {
		t.Fatal("expected error for window too large")
	}

	if err != ErrWindowTooLarge && err.Error() != "observability: window exceeds max duration: 20m0s > 15m0s" {
		t.Errorf("expected ErrWindowTooLarge, got: %v", err)
	}
}

func TestVerifyReport_Success(t *testing.T) {
	// Generate test key pair
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create store and report
	cfg := DefaultPresenceStoreConfig()
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x01}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	genCfg := DefaultReportGeneratorConfig()
	gen := NewReportGenerator(exitID, exitPriv, genCfg)

	report, err := gen.GenerateReport(ps)
	if err != nil {
		t.Fatalf("failed to generate report: %v", err)
	}

	// Verify with correct public key
	if err := VerifyReport(report, exitPub); err != nil {
		t.Errorf("verification failed: %v", err)
	}
}

func TestVerifyReport_TamperedReport(t *testing.T) {
	// Generate test key pair
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create store and report
	cfg := DefaultPresenceStoreConfig()
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x01}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	genCfg := DefaultReportGeneratorConfig()
	gen := NewReportGenerator(exitID, exitPriv, genCfg)

	report, err := gen.GenerateReport(ps)
	if err != nil {
		t.Fatalf("failed to generate report: %v", err)
	}

	// Tamper with report (change node count by modifying a node)
	if len(report.Nodes) > 0 {
		report.Nodes[0].RegionOrAsn = "TAMPERED"
	}

	// Verification should fail
	err = VerifyReport(report, exitPub)
	if err == nil {
		t.Fatal("expected verification to fail for tampered report")
	}

	if err != ErrInvalidSignature {
		t.Errorf("expected ErrInvalidSignature, got: %v", err)
	}
}

func TestVerifyReport_WrongPublicKey(t *testing.T) {
	// Generate two key pairs
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	wrongPub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate wrong key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create store and report
	cfg := DefaultPresenceStoreConfig()
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x01}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	genCfg := DefaultReportGeneratorConfig()
	gen := NewReportGenerator(exitID, exitPriv, genCfg)

	report, err := gen.GenerateReport(ps)
	if err != nil {
		t.Fatalf("failed to generate report: %v", err)
	}

	// Verify with wrong public key
	err = VerifyReport(report, wrongPub)
	if err == nil {
		t.Fatal("expected verification to fail with wrong public key")
	}

	if err != ErrInvalidSignature {
		t.Errorf("expected ErrInvalidSignature, got: %v", err)
	}
}

func TestVerifyReport_InvalidSignatureLength(t *testing.T) {
	// Generate test key pair
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create store and report
	cfg := DefaultPresenceStoreConfig()
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x01}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	genCfg := DefaultReportGeneratorConfig()
	gen := NewReportGenerator(exitID, exitPriv, genCfg)

	report, err := gen.GenerateReport(ps)
	if err != nil {
		t.Fatalf("failed to generate report: %v", err)
	}

	// Truncate signature
	report.ExitSignature = report.ExitSignature[:32]

	// Verification should fail
	err = VerifyReport(report, exitPub)
	if err == nil {
		t.Fatal("expected verification to fail for invalid signature length")
	}

	// Should be invalid signature error with length check
	if err.Error() != "observability: invalid signature: invalid signature length 32" {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCanonicalizeReport_Deterministic(t *testing.T) {
	// Create two identical reports
	report1 := &proto.PresenceReport{
		ProtoVersion: 0x0003,
		ExitId:       []byte{0x01, 0x02, 0x03},
		ReportId:     []byte{0x04, 0x05, 0x06},
		WindowStart:  1234567890,
		WindowEnd:    1234567900,
		GeneratedAt:  1234567895,
		Nodes: []*proto.PresenceNode{
			{
				NodeId:       []byte{0x01},
				Role:         proto.NodeRole_NODE_ROLE_CLIENT,
				FirstSeen:    1234567890,
				LastSeen:     1234567895,
				RegionOrAsn:  "us-west",
				SrttMsBucket: 50,
				LossBucket:   proto.LossBucket_LOSS_BUCKET_0_1,
			},
		},
	}

	report2 := &proto.PresenceReport{
		ProtoVersion: 0x0003,
		ExitId:       []byte{0x01, 0x02, 0x03},
		ReportId:     []byte{0x04, 0x05, 0x06},
		WindowStart:  1234567890,
		WindowEnd:    1234567900,
		GeneratedAt:  1234567895,
		Nodes: []*proto.PresenceNode{
			{
				NodeId:       []byte{0x01},
				Role:         proto.NodeRole_NODE_ROLE_CLIENT,
				FirstSeen:    1234567890,
				LastSeen:     1234567895,
				RegionOrAsn:  "us-west",
				SrttMsBucket: 50,
				LossBucket:   proto.LossBucket_LOSS_BUCKET_0_1,
			},
		},
	}

	// Canonicalize both
	canonical1, err := canonicalizeReport(report1)
	if err != nil {
		t.Fatalf("failed to canonicalize report1: %v", err)
	}

	canonical2, err := canonicalizeReport(report2)
	if err != nil {
		t.Fatalf("failed to canonicalize report2: %v", err)
	}

	// Should be identical
	if len(canonical1) != len(canonical2) {
		t.Errorf("canonical lengths differ: %d vs %d", len(canonical1), len(canonical2))
	}

	for i := range canonical1 {
		if canonical1[i] != canonical2[i] {
			t.Errorf("canonical bytes differ at index %d", i)
			break
		}
	}
}

func TestConvertRoleToProto(t *testing.T) {
	tests := []struct {
		role     NodeRole
		expected proto.NodeRole
	}{
		{RoleClient, proto.NodeRole_NODE_ROLE_CLIENT},
		{RoleRelay, proto.NodeRole_NODE_ROLE_RELAY},
		{RoleExit, proto.NodeRole_NODE_ROLE_EXIT},
		{NodeRole(99), proto.NodeRole_NODE_ROLE_UNSPECIFIED},
	}

	for _, tt := range tests {
		result := convertRoleToProto(tt.role)
		if result != tt.expected {
			t.Errorf("convertRoleToProto(%v) = %v, want %v", tt.role, result, tt.expected)
		}
	}
}

func TestConvertLossBucketToProto(t *testing.T) {
	tests := []struct {
		bucket   uint8
		expected proto.LossBucket
	}{
		{0, proto.LossBucket_LOSS_BUCKET_UNKNOWN},
		{1, proto.LossBucket_LOSS_BUCKET_0_1},
		{2, proto.LossBucket_LOSS_BUCKET_1_5},
		{3, proto.LossBucket_LOSS_BUCKET_GT_5},
		{99, proto.LossBucket_LOSS_BUCKET_UNKNOWN},
	}

	for _, tt := range tests {
		result := convertLossBucketToProto(tt.bucket)
		if result != tt.expected {
			t.Errorf("convertLossBucketToProto(%d) = %v, want %v", tt.bucket, result, tt.expected)
		}
	}
}

func TestGenerateReport_EmptyStore(t *testing.T) {
	// Generate test key pair
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create empty store
	cfg := DefaultPresenceStoreConfig()
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	// Create report generator
	genCfg := DefaultReportGeneratorConfig()
	gen := NewReportGenerator(exitID, exitPriv, genCfg)

	// Generate report from empty store
	report, err := gen.GenerateReport(ps)
	if err != nil {
		t.Fatalf("failed to generate empty report: %v", err)
	}

	// Should have 0 nodes
	if len(report.Nodes) != 0 {
		t.Errorf("expected 0 nodes, got %d", len(report.Nodes))
	}

	// Signature should still be valid
	if err := VerifyReport(report, exitPub); err != nil {
		t.Errorf("empty report verification failed: %v", err)
	}
}
