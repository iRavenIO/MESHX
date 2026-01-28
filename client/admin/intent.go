package admin

import (
	"errors"
	"fmt"
	"time"
)

// AcknowledgmentPhrase is the exact text the operator must provide for revocation.
// Prevents accidental revocations — operator must type this string exactly.
const AcknowledgmentPhrase = "I acknowledge this revocation"

// Validation errors for intent fields.
var (
	ErrMissingNodeID         = errors.New("node ID is required")
	ErrMissingRole           = errors.New("role is required")
	ErrInvalidIntentRole     = errors.New("invalid role (must be client, relay, or exit)")
	ErrMissingPlatform       = errors.New("platform is required")
	ErrMissingExpiry         = errors.New("expiry date is required")
	ErrExpiryInPast          = errors.New("expiry date is in the past")
	ErrMissingRationale      = errors.New("rationale is required")
	ErrMissingOperator       = errors.New("operator name is required")
	ErrMissingFingerprint    = errors.New("certificate fingerprint is required")
	ErrInvalidFingerprint    = errors.New("certificate fingerprint must be exactly 16 hex characters")
	ErrMissingAcknowledgment = errors.New("acknowledgment phrase must match exactly")
	ErrMissingProfileID      = errors.New("profile ID is required")
	ErrMissingProfileData    = errors.New("profile data is required")
)

// ActionIntent is the interface all admin action intents implement.
// Intents are the ENTRY POINT for every controlled action.
// They are validated BEFORE any confirmation or signing occurs.
type ActionIntent interface {
	ActionType() string // CERT_ISSUANCE | CERT_REVOCATION | PROFILE_SIGNING
	Validate() error    // Returns nil if all fields are valid
	Summary() string    // Human-readable description for confirmation display
	Operator() string   // Identity of the requesting operator
}

// CertIssuanceIntent represents a manual certificate issuance request.
// ALL fields are required — partial intents are rejected at validation.
// Output is a downloadable enrollment bundle ONLY — NOT automatically deployed.
type CertIssuanceIntent struct {
	NodeID      string    `json:"node_id"`
	Role        string    `json:"role"`
	Platform    string    `json:"platform"`
	ExpiresAt   time.Time `json:"expires_at"`
	Rationale   string    `json:"rationale"`
	OperatorID  string    `json:"operator"`
	RequestedAt time.Time `json:"requested_at"`
}

func (i *CertIssuanceIntent) ActionType() string { return "CERT_ISSUANCE" }
func (i *CertIssuanceIntent) Operator() string   { return i.OperatorID }

func (i *CertIssuanceIntent) Validate() error {
	if i.NodeID == "" {
		return ErrMissingNodeID
	}
	if i.Role == "" {
		return ErrMissingRole
	}
	if !isValidRole(i.Role) {
		return fmt.Errorf("%w: got %q", ErrInvalidIntentRole, i.Role)
	}
	if i.Platform == "" {
		return ErrMissingPlatform
	}
	if i.ExpiresAt.IsZero() {
		return ErrMissingExpiry
	}
	if time.Now().After(i.ExpiresAt) {
		return ErrExpiryInPast
	}
	if i.Rationale == "" {
		return ErrMissingRationale
	}
	if i.OperatorID == "" {
		return ErrMissingOperator
	}
	return nil
}

func (i *CertIssuanceIntent) Summary() string {
	return fmt.Sprintf("Issue certificate: node=%s role=%s platform=%s expires=%s operator=%s",
		i.NodeID, i.Role, i.Platform, i.ExpiresAt.Format("2006-01-02"), i.OperatorID)
}

// CertRevocationIntent represents a manual certificate revocation request.
// Requires explicit acknowledgment phrase — prevents accidents.
// No mass revocation: exactly one certificate fingerprint per intent.
type CertRevocationIntent struct {
	CertFingerprint string    `json:"cert_fingerprint"`
	Rationale       string    `json:"rationale"`
	OperatorID      string    `json:"operator"`
	Acknowledgment  string    `json:"acknowledgment"`
	RequestedAt     time.Time `json:"requested_at"`
}

func (i *CertRevocationIntent) ActionType() string { return "CERT_REVOCATION" }
func (i *CertRevocationIntent) Operator() string   { return i.OperatorID }

func (i *CertRevocationIntent) Validate() error {
	if i.CertFingerprint == "" {
		return ErrMissingFingerprint
	}
	if len(i.CertFingerprint) != 16 {
		return fmt.Errorf("%w: got %d characters", ErrInvalidFingerprint, len(i.CertFingerprint))
	}
	if i.Rationale == "" {
		return ErrMissingRationale
	}
	if i.OperatorID == "" {
		return ErrMissingOperator
	}
	if i.Acknowledgment != AcknowledgmentPhrase {
		return ErrMissingAcknowledgment
	}
	return nil
}

func (i *CertRevocationIntent) Summary() string {
	return fmt.Sprintf("Revoke certificate: fingerprint=%s operator=%s reason=%s",
		i.CertFingerprint, i.OperatorID, i.Rationale)
}

// ProfileSigningIntent represents a profile package generation request.
// Generates a signed, exportable profile package.
// No live deployment — operator must manually distribute the signed package.
type ProfileSigningIntent struct {
	ProfileID   string    `json:"profile_id"`
	ProfileJSON []byte    `json:"profile_data"`
	OperatorID  string    `json:"operator"`
	Rationale   string    `json:"rationale"`
	RequestedAt time.Time `json:"requested_at"`
}

func (i *ProfileSigningIntent) ActionType() string { return "PROFILE_SIGNING" }
func (i *ProfileSigningIntent) Operator() string   { return i.OperatorID }

func (i *ProfileSigningIntent) Validate() error {
	if i.ProfileID == "" {
		return ErrMissingProfileID
	}
	if len(i.ProfileJSON) == 0 {
		return ErrMissingProfileData
	}
	if i.OperatorID == "" {
		return ErrMissingOperator
	}
	if i.Rationale == "" {
		return ErrMissingRationale
	}
	return nil
}

func (i *ProfileSigningIntent) Summary() string {
	return fmt.Sprintf("Sign profile: id=%s operator=%s", i.ProfileID, i.OperatorID)
}

// isValidRole checks if a role string is one of the allowed values.
func isValidRole(role string) bool {
	switch role {
	case "client", "relay", "exit":
		return true
	default:
		return false
	}
}
