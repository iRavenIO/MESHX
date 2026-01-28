package mobile

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/iRavenIO/MESHX/client/installer"
)

func makeBundle(nodeID, role string) []byte {
	data, _ := json.Marshal(map[string]string{
		"node_id":  nodeID,
		"role":     role,
		"platform": "android",
	})
	return data
}

// --- platform tests ---

func TestOnboardMobileClient_RejectsDesktop(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformLinux,
		EnrollmentData: makeBundle("node-001", "client"),
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("desktop platform should be rejected")
	}
	if result.State != StateFailed {
		t.Errorf("expected FAILED, got %s", result.State)
	}
}

func TestOnboardMobileClient_AcceptsAndroid(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-001", "client"),
		SecureEnclave:  enclave,
	})

	if !result.Success {
		t.Fatalf("Android should be accepted: %s", result.Error)
	}
}

func TestOnboardMobileClient_AcceptsIOS(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformIOS,
		EnrollmentData: makeBundle("node-002", "client"),
		SecureEnclave:  enclave,
	})

	if !result.Success {
		t.Fatalf("iOS should be accepted: %s", result.Error)
	}
}

// --- role enforcement tests ---

func TestOnboardMobileClient_RejectsRelayRole(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-003", "relay"),
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("relay role on mobile should be rejected")
	}
	if result.State != StateFailed {
		t.Errorf("expected FAILED, got %s", result.State)
	}
}

func TestOnboardMobileClient_RejectsExitRole(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-004", "exit"),
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("exit role on mobile should be rejected")
	}
}

func TestOnboardMobileClient_RejectsObserverRole(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformIOS,
		EnrollmentData: makeBundle("node-005", "observer"),
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("observer role on mobile should be rejected")
	}
}

func TestOnboardMobileClient_AcceptsExplicitClientRole(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-006", "client"),
		SecureEnclave:  enclave,
	})

	if !result.Success {
		t.Fatalf("explicit client role should be accepted: %s", result.Error)
	}
	if result.Role != "client" {
		t.Errorf("role should be client, got %s", result.Role)
	}
}

func TestOnboardMobileClient_AcceptsEmptyRole(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	// Empty role defaults to client on mobile.
	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-007", ""),
		SecureEnclave:  enclave,
	})

	if !result.Success {
		t.Fatalf("empty role should default to client on mobile: %s", result.Error)
	}
	if result.Role != "client" {
		t.Errorf("role should default to client, got %s", result.Role)
	}
}

// --- bundle validation tests ---

func TestOnboardMobileClient_EmptyBundle(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: nil,
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("empty enrollment bundle should be rejected")
	}
}

func TestOnboardMobileClient_InvalidJSON(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: []byte("not valid json"),
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("invalid JSON should be rejected")
	}
}

func TestOnboardMobileClient_MissingNodeID(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	bundle, _ := json.Marshal(map[string]string{"role": "client"})

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: bundle,
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("missing node_id should be rejected")
	}
}

// --- secure enclave tests ---

func TestOnboardMobileClient_NoEnclaveProvider(t *testing.T) {
	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-008", "client"),
		SecureEnclave:  nil,
	})

	if result.Success {
		t.Error("nil enclave provider should be rejected")
	}
}

func TestOnboardMobileClient_EnclaveStoreError(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()
	enclave.StoreError = fmt.Errorf("enclave write failed")

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-009", "client"),
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("enclave store error should fail onboarding")
	}
}

func TestOnboardMobileClient_EnclaveCheckError(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()
	enclave.CheckError = fmt.Errorf("enclave check failed")

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-010", "client"),
		SecureEnclave:  enclave,
	})

	if result.Success {
		t.Error("enclave check error should fail onboarding")
	}
}

func TestOnboardMobileClient_ReOnboarding(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()
	enclave.Keys["node-011"] = []byte("existing-key") // Simulate existing key.

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-011", "client"),
		SecureEnclave:  enclave,
	})

	if !result.Success {
		t.Fatalf("re-onboarding with existing key should succeed: %s", result.Error)
	}
}

// --- state and audit trail tests ---

func TestOnboardMobileClient_StateIsPending(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-012", "client"),
		SecureEnclave:  enclave,
	})

	if result.State != StatePending {
		t.Errorf("successful onboarding should be PENDING (not activated), got %s", result.State)
	}
}

func TestOnboardMobileClient_AuditTrailPopulated(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("node-013", "client"),
		SecureEnclave:  enclave,
	})

	if len(result.AuditTrail) < 4 {
		t.Errorf("audit trail should have at least 4 events, got %d", len(result.AuditTrail))
	}
	// All events should be successful on happy path.
	for _, event := range result.AuditTrail {
		if !event.Success {
			t.Errorf("audit event %s should be successful on happy path", event.Step)
		}
	}
}

func TestOnboardMobileClient_AuditTrailOnFailure(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformLinux, // Wrong platform.
		EnrollmentData: makeBundle("node-014", "client"),
		SecureEnclave:  enclave,
	})

	if len(result.AuditTrail) == 0 {
		t.Error("audit trail should be populated even on failure")
	}
	if result.AuditTrail[0].Step != "PLATFORM_CHECK" {
		t.Errorf("first step should be PLATFORM_CHECK, got %s", result.AuditTrail[0].Step)
	}
}

func TestOnboardMobileClient_NodeIDRecorded(t *testing.T) {
	enclave := NewStubSecureEnclaveProvider()

	result := OnboardMobileClient(&MobileOnboardingConfig{
		Platform:       installer.PlatformAndroid,
		EnrollmentData: makeBundle("unique-node-id-42", "client"),
		SecureEnclave:  enclave,
	})

	if result.NodeID != "unique-node-id-42" {
		t.Errorf("node ID should be recorded, got %q", result.NodeID)
	}
}
