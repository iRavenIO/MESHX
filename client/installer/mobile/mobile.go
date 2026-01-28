// Package mobile implements the mobile client onboarding flow for MESHX.
//
// Mobile clients (Android, iOS) are ALWAYS client-role. This is enforced
// at certificate level — the installer reinforces this invariant.
//
// Mobile onboarding is simpler than desktop:
//   - No YubiKey (hardware keys not portable on mobile).
//   - Identity key stored in device secure enclave (iOS Keychain / Android StrongBox).
//   - No relay or exit capability.
//   - Explicit READY / FAILED states — no intermediate states.
//
// Security invariants:
//   - Mobile role is permanently client. Enforced structurally.
//   - Enrollment bundle must be provided by operator (no auto-discovery).
//   - Activation is explicit — no background or auto-activation.
//   - Identity key never leaves secure enclave.
package mobile

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/client/installer"
)

// MobileState represents the operational state of a mobile client.
type MobileState string

const (
	// StateReady — mobile client has an activated enrollment and can participate.
	StateReady MobileState = "READY"
	// StatePending — enrollment bundle imported but not yet activated.
	StatePending MobileState = "PENDING"
	// StateUnconfigured — no enrollment bundle imported.
	StateUnconfigured MobileState = "UNCONFIGURED"
	// StateFailed — onboarding failed.
	StateFailed MobileState = "FAILED"
)

// SecureEnclaveProvider abstracts platform-specific secure key storage.
// iOS uses Keychain; Android uses StrongBox.
type SecureEnclaveProvider interface {
	// StoreIdentityKey stores the identity key in the device secure enclave.
	// The key never leaves the enclave after storage.
	StoreIdentityKey(nodeID string, keyData []byte) error
	// HasIdentityKey checks whether an identity key exists for the given nodeID.
	HasIdentityKey(nodeID string) (bool, error)
	// DeleteIdentityKey removes the identity key (for factory reset scenarios).
	DeleteIdentityKey(nodeID string) error
}

// MobileOnboardingConfig holds parameters for mobile client onboarding.
type MobileOnboardingConfig struct {
	Platform       installer.Platform
	EnrollmentData []byte              // Raw enrollment bundle JSON (provided by operator).
	SecureEnclave  SecureEnclaveProvider // Platform-specific key storage.
}

// MobileOnboardingResult captures the outcome of mobile onboarding.
type MobileOnboardingResult struct {
	Success     bool
	State       MobileState
	NodeID      string
	Role        string
	Error       string
	AuditTrail  []MobileOnboardingEvent
}

// MobileOnboardingEvent captures a single step in the onboarding process.
type MobileOnboardingEvent struct {
	Step      string
	Timestamp time.Time
	Success   bool
	Detail    string
}

// MobileEnrollmentRecord is the on-device record of mobile onboarding.
type MobileEnrollmentRecord struct {
	Version     int         `json:"version"`
	State       MobileState `json:"state"`
	NodeID      string      `json:"node_id"`
	Role        string      `json:"role"`
	Platform    string      `json:"platform"`
	OnboardedAt time.Time   `json:"onboarded_at"`
	Note        string      `json:"note,omitempty"`
}

const mobileEnrollmentVersion = 1

// OnboardMobileClient runs the mobile client onboarding pipeline.
//
// Pipeline:
//
//	PLATFORM_CHECK → BUNDLE_PARSE → ROLE_ENFORCE → ENCLAVE_STORE → RECORD
//
// The mobile client enters PENDING state (bundle imported, not activated).
// Activation requires explicit operator action through meshx-activate.
func OnboardMobileClient(cfg *MobileOnboardingConfig) *MobileOnboardingResult {
	result := &MobileOnboardingResult{State: StateFailed}

	// Step 1: Platform validation — mobile only.
	result.AuditTrail = append(result.AuditTrail, MobileOnboardingEvent{
		Step: "PLATFORM_CHECK", Timestamp: time.Now(),
	})
	if !installer.IsMobilePlatform(cfg.Platform) {
		result.Error = fmt.Sprintf("mobile onboarding requires Android or iOS (got %s)", cfg.Platform)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = fmt.Sprintf("platform %s confirmed as mobile", cfg.Platform)

	// Step 2: Parse enrollment bundle.
	result.AuditTrail = append(result.AuditTrail, MobileOnboardingEvent{
		Step: "BUNDLE_PARSE", Timestamp: time.Now(),
	})
	if len(cfg.EnrollmentData) == 0 {
		result.Error = "enrollment bundle is empty — operator must provide enrollment data"
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}

	var bundle struct {
		NodeID   string `json:"node_id"`
		Role     string `json:"role"`
		Platform string `json:"platform"`
	}
	if err := json.Unmarshal(cfg.EnrollmentData, &bundle); err != nil {
		result.Error = fmt.Sprintf("cannot parse enrollment bundle: %v", err)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	if bundle.NodeID == "" {
		result.Error = "enrollment bundle missing node_id"
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = fmt.Sprintf("bundle parsed: node_id=%s", bundle.NodeID)
	result.NodeID = bundle.NodeID

	// Step 3: Role enforcement — mobile is ALWAYS client.
	result.AuditTrail = append(result.AuditTrail, MobileOnboardingEvent{
		Step: "ROLE_ENFORCE", Timestamp: time.Now(),
	})
	if bundle.Role != "" && bundle.Role != "client" {
		result.Error = fmt.Sprintf("mobile clients must have role 'client' (got %q) — role is certificate-enforced", bundle.Role)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.Role = "client"
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = "role enforced as client (mobile-only)"

	// Step 4: Store identity key in secure enclave.
	result.AuditTrail = append(result.AuditTrail, MobileOnboardingEvent{
		Step: "ENCLAVE_STORE", Timestamp: time.Now(),
	})
	if cfg.SecureEnclave == nil {
		result.Error = "secure enclave provider not configured — platform integration required"
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}

	// Check if identity key already exists (re-onboarding scenario).
	exists, err := cfg.SecureEnclave.HasIdentityKey(bundle.NodeID)
	if err != nil {
		result.Error = fmt.Sprintf("enclave check failed: %v", err)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	if exists {
		result.AuditTrail[len(result.AuditTrail)-1].Success = true
		result.AuditTrail[len(result.AuditTrail)-1].Detail = "identity key already in enclave (re-onboarding)"
	} else {
		// Store a placeholder — real key material comes from enrollment activation.
		// The actual Ed25519 key is generated and stored during activation.
		if err := cfg.SecureEnclave.StoreIdentityKey(bundle.NodeID, []byte("pending")); err != nil {
			result.Error = fmt.Sprintf("enclave store failed: %v", err)
			result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
			return result
		}
		result.AuditTrail[len(result.AuditTrail)-1].Success = true
		result.AuditTrail[len(result.AuditTrail)-1].Detail = "identity key placeholder stored in secure enclave"
	}

	// Step 5: Record — PENDING state (not activated).
	result.State = StatePending
	result.Success = true
	return result
}

// StubSecureEnclaveProvider is a test implementation of SecureEnclaveProvider.
type StubSecureEnclaveProvider struct {
	Keys        map[string][]byte // Stored keys (nodeID → keyData).
	StoreError  error             // If set, StoreIdentityKey returns this.
	CheckError  error             // If set, HasIdentityKey returns this.
	DeleteError error             // If set, DeleteIdentityKey returns this.
}

// NewStubSecureEnclaveProvider creates a test enclave provider.
func NewStubSecureEnclaveProvider() *StubSecureEnclaveProvider {
	return &StubSecureEnclaveProvider{Keys: make(map[string][]byte)}
}

func (s *StubSecureEnclaveProvider) StoreIdentityKey(nodeID string, keyData []byte) error {
	if s.StoreError != nil {
		return s.StoreError
	}
	s.Keys[nodeID] = keyData
	return nil
}

func (s *StubSecureEnclaveProvider) HasIdentityKey(nodeID string) (bool, error) {
	if s.CheckError != nil {
		return false, s.CheckError
	}
	_, exists := s.Keys[nodeID]
	return exists, nil
}

func (s *StubSecureEnclaveProvider) DeleteIdentityKey(nodeID string) error {
	if s.DeleteError != nil {
		return s.DeleteError
	}
	delete(s.Keys, nodeID)
	return nil
}
