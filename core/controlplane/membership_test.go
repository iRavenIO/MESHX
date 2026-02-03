package controlplane

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// wrapAdminKeyMembership wraps an Ed25519 public key for testing
func wrapAdminKeyMembership(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	if err != nil {
		t.Fatalf("failed to wrap admin key: %v", err)
	}
	return key
}

func TestMembershipCertificate_SignAndVerify(t *testing.T) {
	// Generate admin keypair
	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate admin key: %v", err)
	}

	// Generate node keypair
	nodePub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate node key: %v", err)
	}

	// Create certificate
	now := time.Now()
	expires := now.Add(90 * 24 * time.Hour) // 90 days
	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client", "relay"},
		"desktop",
		now,
		expires,
	)
	cert.Region = "US"

	// Sign certificate
	if err := SignCertificate(cert, adminPriv); err != nil {
		t.Fatalf("failed to sign certificate: %v", err)
	}

	// Verify signature
	if err := cert.VerifySignature(wrapAdminKeyMembership(t, adminPub)); err != nil {
		t.Errorf("signature verification failed: %v", err)
	}

	// Check validity
	if err := cert.IsValid(now); err != nil {
		t.Errorf("certificate should be valid: %v", err)
	}

	// Full validation
	if err := cert.Validate(wrapAdminKeyMembership(t, adminPub), now); err != nil {
		t.Errorf("full validation failed: %v", err)
	}
}

func TestMembershipCertificate_WrongSignature(t *testing.T) {
	// Generate two admin keypairs
	adminPub1, adminPriv1, _ := ed25519.GenerateKey(nil)
	adminPub2, _, _ := ed25519.GenerateKey(nil)

	nodePub, _, _ := ed25519.GenerateKey(nil)

	now := time.Now()
	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)

	// Sign with admin1
	SignCertificate(cert, adminPriv1)

	// Verify with admin1 (should succeed)
	if err := cert.VerifySignature(wrapAdminKeyMembership(t, adminPub1)); err != nil {
		t.Errorf("signature verification with correct key should succeed: %v", err)
	}

	// Verify with admin2 (should fail)
	if err := cert.VerifySignature(wrapAdminKeyMembership(t, adminPub2)); err == nil {
		t.Error("signature verification with wrong key should fail")
	}
}

func TestMembershipCertificate_Tamper(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, _, _ := ed25519.GenerateKey(nil)

	now := time.Now()
	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)

	SignCertificate(cert, adminPriv)

	// Tamper with node ID after signing
	cert.NodeID = "node-tampered-999"

	// Verification should fail
	if err := cert.VerifySignature(wrapAdminKeyMembership(t, adminPub)); err == nil {
		t.Error("signature verification should fail after tampering")
	}
}

func TestMembershipCertificate_Expiry(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, _, _ := ed25519.GenerateKey(nil)

	now := time.Now()
	issued := now.Add(-2 * time.Hour)
	expires := now.Add(-1 * time.Hour) // Expired 1 hour ago

	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		issued,
		expires,
	)

	SignCertificate(cert, adminPriv)

	// Signature should verify
	if err := cert.VerifySignature(wrapAdminKeyMembership(t, adminPub)); err != nil {
		t.Errorf("signature should verify: %v", err)
	}

	// But validity check should fail due to expiry
	if err := cert.IsValid(now); err == nil {
		t.Error("certificate should be expired")
	}

	// Time until expiry should be 0
	if ttl := cert.TimeUntilExpiry(now); ttl != 0 {
		t.Errorf("time until expiry should be 0, got: %v", ttl)
	}
}

func TestMembershipCertificate_NotYetValid(t *testing.T) {
	nodePub, _, _ := ed25519.GenerateKey(nil)

	now := time.Now()
	issued := now.Add(2 * time.Hour)  // Issued 2 hours in future
	expires := now.Add(3 * time.Hour) // Expires 3 hours in future

	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		issued,
		expires,
	)

	// Should fail: issued in future (beyond clock skew tolerance)
	if err := cert.IsValid(now); err == nil {
		t.Error("certificate issued in future should be invalid")
	}
}

func TestMembershipCertificate_AllowsRole(t *testing.T) {
	nodePub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client", "relay"},
		"desktop",
		now,
		now.Add(24*time.Hour),
	)

	// Should allow client and relay
	if !cert.AllowsRole("client") {
		t.Error("should allow client role")
	}
	if !cert.AllowsRole("relay") {
		t.Error("should allow relay role")
	}

	// Should NOT allow exit
	if cert.AllowsRole("exit") {
		t.Error("should not allow exit role")
	}
}

func TestMembershipCertificate_MatchesPublicKey(t *testing.T) {
	nodePub1, _, _ := ed25519.GenerateKey(nil)
	nodePub2, _, _ := ed25519.GenerateKey(nil)

	now := time.Now()
	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub1,
		[]string{"client"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)

	// Should match nodePub1
	if !cert.MatchesPublicKey(nodePub1) {
		t.Error("should match nodePub1")
	}

	// Should NOT match nodePub2
	if cert.MatchesPublicKey(nodePub2) {
		t.Error("should not match nodePub2")
	}
}

func TestMembershipCertificate_InvalidRole(t *testing.T) {
	nodePub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"invalid-role"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)

	// Should fail validation due to invalid role
	if err := cert.IsValid(now); err == nil {
		t.Error("certificate with invalid role should fail validation")
	}
}

func TestMembershipCertificate_InvalidPlatform(t *testing.T) {
	nodePub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"invalid-platform",
		now,
		now.Add(24*time.Hour),
	)

	// Should fail validation due to invalid platform
	if err := cert.IsValid(now); err == nil {
		t.Error("certificate with invalid platform should fail validation")
	}
}

func TestMembershipCertificate_EmptyAllowedRoles(t *testing.T) {
	nodePub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{}, // Empty allowed roles
		"mobile",
		now,
		now.Add(24*time.Hour),
	)

	// Should fail validation due to empty allowed roles
	if err := cert.IsValid(now); err == nil {
		t.Error("certificate with empty allowed_roles should fail validation")
	}
}

func TestMembershipCertificate_ExpiresBeforeIssued(t *testing.T) {
	nodePub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		now,
		now.Add(-1*time.Hour), // Expires before issued!
	)

	// Should fail validation
	if err := cert.IsValid(now); err == nil {
		t.Error("certificate with expires_at before issued_at should fail validation")
	}
}

func TestMembershipCertificate_CanonicalHashDeterministic(t *testing.T) {
	nodePub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	cert1 := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)
	cert1.Region = "US"

	cert2 := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)
	cert2.Region = "US"

	// Compute hashes
	hash1, err1 := cert1.canonicalHash()
	hash2, err2 := cert2.canonicalHash()

	if err1 != nil || err2 != nil {
		t.Fatalf("failed to compute hashes: %v, %v", err1, err2)
	}

	// Hashes should be identical (deterministic)
	if len(hash1) != len(hash2) {
		t.Error("hash lengths differ")
	}

	for i := 0; i < len(hash1); i++ {
		if hash1[i] != hash2[i] {
			t.Error("canonical hashes should be identical for identical certificates")
			break
		}
	}
}

func TestMembershipCertificate_UnsignedVerifyFails(t *testing.T) {
	adminPub, _, _ := ed25519.GenerateKey(nil)
	nodePub, _, _ := ed25519.GenerateKey(nil)
	now := time.Now()

	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)

	// Do NOT sign certificate

	// Verification should fail (no signature)
	if err := cert.VerifySignature(wrapAdminKeyMembership(t, adminPub)); err == nil {
		t.Error("verification should fail for unsigned certificate")
	}
}
