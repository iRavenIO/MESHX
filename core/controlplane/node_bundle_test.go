package controlplane

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// wrapAdminKeyBundle wraps an Ed25519 public key for testing
func wrapAdminKeyBundle(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	if err != nil {
		t.Fatalf("failed to wrap admin key: %v", err)
	}
	return key
}

func TestNodeBundle_EncryptDecrypt(t *testing.T) {
	// Generate keys
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)

	// Create membership certificate
	now := time.Now()
	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub,
		[]string{"client"},
		"mobile",
		now,
		now.Add(90*24*time.Hour),
	)
	SignCertificate(cert, adminPriv)

	// Create bootstrap config
	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{"seed1.example.com:9000", "seed2.example.com:9000"},
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	// Create payload
	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv,
		NodePublicKey:  nodePub,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	// Create bundle
	bundle := NewNodeBundle("node-test-001", "mobile", nodePriv, nodePub, cert, bootstrap)

	// Encrypt bundle
	passphrase := "test-passphrase-12345"
	if err := bundle.Encrypt(payload, passphrase); err != nil {
		t.Fatalf("failed to encrypt bundle: %v", err)
	}

	// Verify encrypted
	if len(bundle.EncryptedPayload) == 0 {
		t.Error("encrypted payload should not be empty")
	}
	if len(bundle.Salt) != 32 {
		t.Errorf("salt should be 32 bytes, got: %d", len(bundle.Salt))
	}
	if len(bundle.Nonce) == 0 {
		t.Error("nonce should not be empty")
	}

	// Decrypt bundle
	decrypted, err := bundle.Decrypt(passphrase)
	if err != nil {
		t.Fatalf("failed to decrypt bundle: %v", err)
	}

	// Verify decrypted payload matches original
	if !decrypted.NodePrivateKey.Equal(payload.NodePrivateKey) {
		t.Error("decrypted private key does not match original")
	}
	if !decrypted.NodePublicKey.Equal(payload.NodePublicKey) {
		t.Error("decrypted public key does not match original")
	}
	if decrypted.MembershipCert.NodeID != payload.MembershipCert.NodeID {
		t.Error("decrypted certificate node ID does not match original")
	}
	if len(decrypted.Bootstrap.SeedNodes) != len(payload.Bootstrap.SeedNodes) {
		t.Error("decrypted bootstrap seed nodes do not match original")
	}
}

func TestNodeBundle_WrongPassphrase(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)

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

	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{"seed1.example.com:9000"},
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv,
		NodePublicKey:  nodePub,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	bundle := NewNodeBundle("node-test-001", "mobile", nodePriv, nodePub, cert, bootstrap)

	// Encrypt with one passphrase
	correctPassphrase := "correct-passphrase-12345"
	bundle.Encrypt(payload, correctPassphrase)

	// Try to decrypt with wrong passphrase
	wrongPassphrase := "wrong-passphrase-99999"
	_, err := bundle.Decrypt(wrongPassphrase)

	// Should fail
	if err == nil {
		t.Error("decryption with wrong passphrase should fail")
	}
}

func TestNodeBundle_ShortPassphrase(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)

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

	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{"seed1.example.com:9000"},
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv,
		NodePublicKey:  nodePub,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	bundle := NewNodeBundle("node-test-001", "mobile", nodePriv, nodePub, cert, bootstrap)

	// Try to encrypt with short passphrase (< 12 chars)
	shortPassphrase := "short"
	err := bundle.Encrypt(payload, shortPassphrase)

	// Should fail
	if err == nil {
		t.Error("encryption with short passphrase should fail")
	}
}

func TestNodeBundle_TamperDetection(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)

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

	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{"seed1.example.com:9000"},
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv,
		NodePublicKey:  nodePub,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	bundle := NewNodeBundle("node-test-001", "mobile", nodePriv, nodePub, cert, bootstrap)

	passphrase := "test-passphrase-12345"
	bundle.Encrypt(payload, passphrase)

	// Tamper with encrypted payload (flip a bit)
	if len(bundle.EncryptedPayload) > 10 {
		bundle.EncryptedPayload[10] ^= 0x01
	}

	// Decryption should fail (authentication tag verification)
	_, err := bundle.Decrypt(passphrase)
	if err == nil {
		t.Error("decryption should fail after tampering (AEAD should detect)")
	}
}

func TestNodeBundlePayload_Validate(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)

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

	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{"seed1.example.com:9000"},
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv,
		NodePublicKey:  nodePub,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	// Should validate
	if err := payload.Validate(wrapAdminKeyBundle(t, adminPub), now); err != nil {
		t.Errorf("valid payload should pass validation: %v", err)
	}
}

func TestNodeBundlePayload_PublicKeyMismatch(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub1, nodePriv1, _ := ed25519.GenerateKey(nil)
	nodePub2, _, _ := ed25519.GenerateKey(nil) // Different key

	now := time.Now()
	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub1,
		[]string{"client"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)
	SignCertificate(cert, adminPriv)

	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{"seed1.example.com:9000"},
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	// Payload has nodePriv1/nodePub1, but certificate has nodePub2
	cert.NodePublicKey = nodePub2 // Mismatch!

	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv1,
		NodePublicKey:  nodePub1,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	// Should fail validation due to public key mismatch
	if err := payload.Validate(wrapAdminKeyBundle(t, adminPub), now); err == nil {
		t.Error("validation should fail when certificate pubkey does not match bundle pubkey")
	}
}

func TestNodeBundlePayload_PrivatePublicKeyMismatch(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub1, nodePriv1, _ := ed25519.GenerateKey(nil)
	nodePub2, _, _ := ed25519.GenerateKey(nil) // Different key

	now := time.Now()
	cert := NewMembershipCertificate(
		"node-test-001",
		nodePub1,
		[]string{"client"},
		"mobile",
		now,
		now.Add(24*time.Hour),
	)
	SignCertificate(cert, adminPriv)

	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{"seed1.example.com:9000"},
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	// Payload has nodePriv1 but nodePub2 (mismatch!)
	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv1,
		NodePublicKey:  nodePub2,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	// Should fail validation due to private/public key mismatch
	if err := payload.Validate(wrapAdminKeyBundle(t, adminPub), now); err == nil {
		t.Error("validation should fail when private key does not match public key")
	}
}

func TestNodeBundlePayload_NoSeedNodes(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)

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

	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{}, // Empty seed nodes!
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv,
		NodePublicKey:  nodePub,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	// Should fail validation due to no seed nodes
	if err := payload.Validate(wrapAdminKeyBundle(t, adminPub), now); err == nil {
		t.Error("validation should fail when bootstrap has no seed nodes")
	}
}

func TestNodeBundle_DeterministicEncryption(t *testing.T) {
	// Test that encryption with same salt/nonce produces same ciphertext
	// (for debugging/testing purposes, not security requirement)

	adminPub, adminPriv, _ := ed25519.GenerateKey(nil)
	nodePub, nodePriv, _ := ed25519.GenerateKey(nil)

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

	bootstrap := NetworkBootstrap{
		SeedNodes:       []string{"seed1.example.com:9000"},
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPub,
	}

	payload := &NodeBundlePayload{
		NodePrivateKey: nodePriv,
		NodePublicKey:  nodePub,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	bundle1 := NewNodeBundle("node-test-001", "mobile", nodePriv, nodePub, cert, bootstrap)
	bundle2 := NewNodeBundle("node-test-001", "mobile", nodePriv, nodePub, cert, bootstrap)

	passphrase := "test-passphrase-12345"

	// Encrypt both
	bundle1.Encrypt(payload, passphrase)
	bundle2.Encrypt(payload, passphrase)

	// Ciphertexts should be DIFFERENT (random salt and nonce)
	// This verifies proper randomness in encryption
	saltMatch := true
	if len(bundle1.Salt) == len(bundle2.Salt) {
		for i := 0; i < len(bundle1.Salt); i++ {
			if bundle1.Salt[i] != bundle2.Salt[i] {
				saltMatch = false
				break
			}
		}
	}

	if saltMatch {
		t.Error("salts should be different for separate encryptions (should use random salt)")
	}

	// But both should decrypt to the same payload
	decrypted1, _ := bundle1.Decrypt(passphrase)
	decrypted2, _ := bundle2.Decrypt(passphrase)

	if !decrypted1.NodePrivateKey.Equal(decrypted2.NodePrivateKey) {
		t.Error("decrypted private keys should match")
	}
}

func TestNodeBundle_EmptyBundleDecrypt(t *testing.T) {
	bundle := &NodeBundle{
		NodeID:   "node-test-001",
		Platform: "mobile",
		// No encrypted payload
	}

	passphrase := "test-passphrase-12345"
	_, err := bundle.Decrypt(passphrase)

	// Should fail (no encrypted payload)
	if err == nil {
		t.Error("decryption should fail for empty bundle")
	}
}
