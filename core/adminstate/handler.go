package adminstate

import (
	"fmt"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip"
)

// ArtifactHandler processes incoming admin artifact messages
// It is responsible for:
// - Decoding AdminArtifactMessage payloads
// - Verifying artifact signatures
// - Validating epoch monotonicity
// - Rejecting duplicates
// - Applying valid artifacts to AdminState
type ArtifactHandler struct {
	adminState *AdminState
}

// NewArtifactHandler creates a new artifact handler
func NewArtifactHandler(adminState *AdminState) *ArtifactHandler {
	return &ArtifactHandler{
		adminState: adminState,
	}
}

// ProcessArtifactMessage processes an AdminArtifactMessage and applies artifacts to state
// Returns a result summary with counts of applied/rejected artifacts
func (ah *ArtifactHandler) ProcessArtifactMessage(msg *gossip.AdminArtifactMessage) (*ProcessResult, error) {
	if msg == nil {
		return nil, fmt.Errorf("message cannot be nil")
	}

	result := &ProcessResult{
		Total:    len(msg.Artifacts),
		Applied:  0,
		Rejected: 0,
		Errors:   make(map[int]string),
	}

	// Process each artifact
	for i, artifactBytes := range msg.Artifacts {
		// Deserialize artifact
		artifact, err := core.DeserializeArtifact(artifactBytes)
		if err != nil {
			result.Rejected++
			result.Errors[i] = fmt.Sprintf("deserialize failed: %v", err)
			continue
		}

		// Apply to AdminState
		if err := ah.adminState.ApplyArtifact(artifact); err != nil {
			result.Rejected++
			result.Errors[i] = err.Error()
			continue
		}

		// Successfully applied
		result.Applied++
	}

	return result, nil
}

// ProcessResult contains the result of processing an AdminArtifactMessage
type ProcessResult struct {
	Total    int            // Total artifacts in message
	Applied  int            // Successfully applied
	Rejected int            // Rejected (invalid, duplicate, stale)
	Errors   map[int]string // Index → error message for rejected artifacts
}

// AllApplied returns true if all artifacts were successfully applied
func (pr *ProcessResult) AllApplied() bool {
	return pr.Applied == pr.Total && pr.Rejected == 0
}

// AnyApplied returns true if at least one artifact was applied
func (pr *ProcessResult) AnyApplied() bool {
	return pr.Applied > 0
}

// ClassifyErrors classifies rejected artifacts by error type
func (pr *ProcessResult) ClassifyErrors() ErrorClassification {
	classification := ErrorClassification{
		Invalid:   0,
		Duplicate: 0,
		Stale:     0,
		Other:     0,
	}

	for _, errMsg := range pr.Errors {
		switch {
		case contains(errMsg, "invalid signature"):
			classification.Invalid++
		case contains(errMsg, "epoch rollback"):
			classification.Stale++
		case contains(errMsg, "already applied"):
			classification.Duplicate++
		case contains(errMsg, "split-view"):
			classification.Invalid++
		default:
			classification.Other++
		}
	}

	return classification
}

// ErrorClassification categorizes rejection reasons
type ErrorClassification struct {
	Invalid   int // Invalid signature, format, etc.
	Duplicate int // Already applied (epoch seen)
	Stale     int // Epoch rollback
	Other     int // Unknown/other errors
}

// contains checks if s contains substr (case-sensitive)
func contains(s, substr string) bool {
	return len(s) >= len(substr) && indexString(s, substr) >= 0
}

// indexString finds the index of substr in s
func indexString(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}
