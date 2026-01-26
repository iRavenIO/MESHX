package observability

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

var (
	ErrInvalidSignature = errors.New("observability: invalid signature")
	ErrReportTooLarge   = errors.New("observability: report exceeds max nodes")
	ErrWindowTooLarge   = errors.New("observability: window exceeds max duration")
)

// ReportGeneratorConfig configures report generation
type ReportGeneratorConfig struct {
	MaxNodesPerReport uint32        // Max 5000
	MaxWindowDuration time.Duration // Max 15 minutes
}

// DefaultReportGeneratorConfig returns default config
func DefaultReportGeneratorConfig() ReportGeneratorConfig {
	return ReportGeneratorConfig{
		MaxNodesPerReport: 5000,
		MaxWindowDuration: 15 * time.Minute,
	}
}

// ReportGenerator generates signed presence reports from PresenceStore
type ReportGenerator struct {
	exitID     [32]byte // Exit's NodeID
	privateKey ed25519.PrivateKey
	cfg        ReportGeneratorConfig
}

// NewReportGenerator creates a new report generator
func NewReportGenerator(exitID [32]byte, privateKey ed25519.PrivateKey, cfg ReportGeneratorConfig) *ReportGenerator {
	return &ReportGenerator{
		exitID:     exitID,
		privateKey: privateKey,
		cfg:        cfg,
	}
}

// GenerateReport creates a signed presence report from the store
func (rg *ReportGenerator) GenerateReport(store *PresenceStore) (*proto.PresenceReport, error) {
	// Get snapshot from store
	entries := store.GetSnapshot()

	// Enforce size limit
	if len(entries) > int(rg.cfg.MaxNodesPerReport) {
		return nil, fmt.Errorf("%w: %d nodes > %d max", ErrReportTooLarge, len(entries), rg.cfg.MaxNodesPerReport)
	}

	// Get window bounds
	windowStart, windowEnd := store.GetWindowBounds()

	// Validate window duration
	windowDuration := windowEnd.Sub(windowStart)
	if windowDuration > rg.cfg.MaxWindowDuration {
		return nil, fmt.Errorf("%w: %v > %v", ErrWindowTooLarge, windowDuration, rg.cfg.MaxWindowDuration)
	}

	// Generate unique report ID
	reportID := make([]byte, 16)
	if _, err := rand.Read(reportID); err != nil {
		return nil, fmt.Errorf("failed to generate report ID: %w", err)
	}

	// Convert entries to protobuf format
	protoNodes := make([]*proto.PresenceNode, len(entries))
	for i, entry := range entries {
		protoNodes[i] = &proto.PresenceNode{
			NodeId:        entry.NodeID[:],
			Role:          convertRoleToProto(entry.Role),
			FirstSeen:     entry.FirstSeen.Unix(),
			LastSeen:      entry.LastSeen.Unix(),
			RegionOrAsn:   entry.RegionOrASN,
			SrttMsBucket:  entry.SRTTMsBucket,
			LossBucket:    convertLossBucketToProto(entry.LossBucket),
		}
	}

	// Create report (without signature)
	report := &proto.PresenceReport{
		ProtoVersion:  0x0003,
		ExitId:        rg.exitID[:],
		ReportId:      reportID,
		WindowStart:   windowStart.Unix(),
		WindowEnd:     windowEnd.Unix(),
		GeneratedAt:   time.Now().Unix(),
		Nodes:         protoNodes,
		ExitSignature: nil, // Will be set after signing
	}

	// Sign the report
	signature, err := rg.signReport(report)
	if err != nil {
		return nil, fmt.Errorf("failed to sign report: %w", err)
	}

	report.ExitSignature = signature

	return report, nil
}

// VerifyReport verifies the signature of a presence report
func VerifyReport(report *proto.PresenceReport, exitPublicKey ed25519.PublicKey) error {
	if len(report.ExitSignature) != ed25519.SignatureSize {
		return fmt.Errorf("%w: invalid signature length %d", ErrInvalidSignature, len(report.ExitSignature))
	}

	// Compute canonical hash (without signature)
	reportCopy := *report
	reportCopy.ExitSignature = nil

	canonical, err := canonicalizeReport(&reportCopy)
	if err != nil {
		return fmt.Errorf("failed to canonicalize report: %w", err)
	}

	hash := sha256.Sum256(canonical)

	// Verify signature
	if !ed25519.Verify(exitPublicKey, hash[:], report.ExitSignature) {
		return ErrInvalidSignature
	}

	return nil
}

// signReport signs a report and returns the signature
func (rg *ReportGenerator) signReport(report *proto.PresenceReport) ([]byte, error) {
	// Canonicalize report (without signature)
	canonical, err := canonicalizeReport(report)
	if err != nil {
		return nil, err
	}

	// Hash canonical bytes
	hash := sha256.Sum256(canonical)

	// Sign hash
	signature := ed25519.Sign(rg.privateKey, hash[:])

	return signature, nil
}

// canonicalizeReport creates a canonical byte representation for signing
// Uses deterministic JSON serialization (sorted keys)
func canonicalizeReport(report *proto.PresenceReport) ([]byte, error) {
	// Use protojson for canonical serialization
	opts := protojson.MarshalOptions{
		UseProtoNames:   true,
		EmitUnpopulated: false,
		Indent:          "", // No indentation for canonical form
	}

	canonical, err := opts.Marshal(report)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal report: %w", err)
	}

	return canonical, nil
}

// convertRoleToProto converts internal NodeRole to protobuf NodeRole
func convertRoleToProto(role NodeRole) proto.NodeRole {
	switch role {
	case RoleClient:
		return proto.NodeRole_NODE_ROLE_CLIENT
	case RoleRelay:
		return proto.NodeRole_NODE_ROLE_RELAY
	case RoleExit:
		return proto.NodeRole_NODE_ROLE_EXIT
	default:
		return proto.NodeRole_NODE_ROLE_UNSPECIFIED
	}
}

// convertLossBucketToProto converts internal loss bucket to protobuf LossBucket
func convertLossBucketToProto(bucket uint8) proto.LossBucket {
	switch bucket {
	case 1:
		return proto.LossBucket_LOSS_BUCKET_0_1
	case 2:
		return proto.LossBucket_LOSS_BUCKET_1_5
	case 3:
		return proto.LossBucket_LOSS_BUCKET_GT_5
	default:
		return proto.LossBucket_LOSS_BUCKET_UNKNOWN
	}
}
