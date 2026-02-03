package cert

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
)

// MembershipCertificate represents a client's authorization certificate.
// This mirrors the Phase 8 certificate structure (READ-ONLY access).
type MembershipCertificate struct {
	NodeID     string
	PublicKey  ed25519.PublicKey
	Role       string    // "client", "relay", "exit"
	Platform   string    // "linux", "darwin", "windows", etc.
	NotBefore  time.Time
	NotAfter   time.Time
	AdminSig   []byte
}

// CertificateStatus represents the validation state of a certificate.
type CertificateStatus int

const (
	CertValid CertificateStatus = iota
	CertExpired
	CertNotYetValid
	CertExpiringSoon // Within 7 days of expiry
	CertInvalidRole
	CertInvalidPlatform
)

// Errors
var (
	ErrInvalidPEM         = errors.New("invalid PEM encoding")
	ErrCertificateExpired = errors.New("certificate expired")
	ErrCertificateNotYetValid = errors.New("certificate not yet valid")
	ErrInvalidRole        = errors.New("invalid certificate role")
	ErrInvalidPlatform    = errors.New("invalid certificate platform")
	ErrInvalidSignature   = errors.New("invalid admin signature on certificate")
)

// ParseCertificate parses a PEM-encoded MembershipCertificate.
// Returns error if PEM is malformed or certificate structure is invalid.
func ParseCertificate(pemData string) (*MembershipCertificate, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, ErrInvalidPEM
	}

	// For now, assume certificate is a standard x509 certificate
	// (Phase 8 uses Ed25519 certificates, which can be encoded as x509)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse certificate: %w", err)
	}

	// Extract Ed25519 public key
	pubKey, ok := cert.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("certificate does not contain Ed25519 public key")
	}

	// Extract custom fields from certificate extensions
	// (Phase 8 stores role, platform, nodeID in extensions)
	role, platform, nodeID, err := extractCertificateExtensions(cert)
	if err != nil {
		return nil, fmt.Errorf("failed to extract certificate extensions: %w", err)
	}

	return &MembershipCertificate{
		NodeID:    nodeID,
		PublicKey: pubKey,
		Role:      role,
		Platform:  platform,
		NotBefore: cert.NotBefore,
		NotAfter:  cert.NotAfter,
		AdminSig:  cert.Signature,
	}, nil
}

// ValidateCertificate performs comprehensive validation of a certificate.
// Checks: expiry, role, platform, and signature.
// Supports both Ed25519 and ECDSA-P256 signatures via the algorithm-aware AdminPublicKey.
func ValidateCertificate(
	cert *MembershipCertificate,
	expectedRole string,
	expectedPlatform string,
	adminPublicKey *core.AdminPublicKey,
) error {
	now := time.Now()

	// Check expiry
	if now.After(cert.NotAfter) {
		return ErrCertificateExpired
	}
	if now.Before(cert.NotBefore) {
		return ErrCertificateNotYetValid
	}

	// Check role
	if cert.Role != expectedRole {
		return fmt.Errorf("%w: got %s, expected %s", ErrInvalidRole, cert.Role, expectedRole)
	}

	// Check platform
	if cert.Platform != expectedPlatform {
		return fmt.Errorf("%w: got %s, expected %s", ErrInvalidPlatform, cert.Platform, expectedPlatform)
	}

	// Verify admin signature
	if err := verifyCertificateSignature(cert, adminPublicKey); err != nil {
		return err
	}

	return nil
}

// CheckCertificateStatus returns the current status of a certificate.
// Does NOT check signature (use ValidateCertificate for full validation).
func CheckCertificateStatus(cert *MembershipCertificate) CertificateStatus {
	now := time.Now()

	// Check expiry
	if now.After(cert.NotAfter) {
		return CertExpired
	}

	// Check not-yet-valid
	if now.Before(cert.NotBefore) {
		return CertNotYetValid
	}

	// Check expiring soon (within 7 days)
	expiryThreshold := now.Add(7 * 24 * time.Hour)
	if cert.NotAfter.Before(expiryThreshold) {
		return CertExpiringSoon
	}

	return CertValid
}

// TimeUntilExpiry returns the duration until certificate expiry.
// Negative duration means certificate is already expired.
func TimeUntilExpiry(cert *MembershipCertificate) time.Duration {
	return time.Until(cert.NotAfter)
}

// ShouldWarnExpiry returns true if the client should warn about impending expiry.
// Warning threshold: 7 days before expiry.
func ShouldWarnExpiry(cert *MembershipCertificate) bool {
	return CheckCertificateStatus(cert) == CertExpiringSoon
}

// verifyCertificateSignature verifies the admin signature on a certificate.
// Signature covers: nodeID, publicKey, role, platform, notBefore, notAfter.
// Supports both Ed25519 and ECDSA-P256 signatures via the algorithm-aware AdminPublicKey.
func verifyCertificateSignature(cert *MembershipCertificate, adminPublicKey *core.AdminPublicKey) error {
	if adminPublicKey == nil {
		return fmt.Errorf("admin public key is nil")
	}

	// Canonical message for signature (matches Phase 8 signing)
	message := fmt.Sprintf(
		"cert|%s|%s|%s|%s|%d|%d",
		cert.NodeID,
		cert.PublicKey,
		cert.Role,
		cert.Platform,
		cert.NotBefore.Unix(),
		cert.NotAfter.Unix(),
	)

	// Verify signature using algorithm-aware method (supports Ed25519 and ECDSA-P256)
	if !adminPublicKey.Verify([]byte(message), cert.AdminSig) {
		return ErrInvalidSignature
	}

	return nil
}

// extractCertificateExtensions extracts custom fields from x509 certificate extensions.
// Phase 8 stores: role, platform, nodeID in custom extensions.
func extractCertificateExtensions(cert *x509.Certificate) (role, platform, nodeID string, err error) {
	// Custom OIDs used by Phase 8 (example OIDs, adjust to match Phase 8 implementation)
	const (
		oidRole     = "1.3.6.1.4.1.99999.1" // Role OID
		oidPlatform = "1.3.6.1.4.1.99999.2" // Platform OID
		oidNodeID   = "1.3.6.1.4.1.99999.3" // NodeID OID
	)

	for _, ext := range cert.Extensions {
		switch ext.Id.String() {
		case oidRole:
			role = string(ext.Value)
		case oidPlatform:
			platform = string(ext.Value)
		case oidNodeID:
			nodeID = string(ext.Value)
		}
	}

	// Validate required fields
	if role == "" {
		return "", "", "", fmt.Errorf("missing role extension in certificate")
	}
	if platform == "" {
		return "", "", "", fmt.Errorf("missing platform extension in certificate")
	}
	if nodeID == "" {
		return "", "", "", fmt.Errorf("missing nodeID extension in certificate")
	}

	return role, platform, nodeID, nil
}
