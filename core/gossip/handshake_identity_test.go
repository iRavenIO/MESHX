package gossip

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Test helpers

func generateTestKeypair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return pub, priv
}

func wrapAdminKey(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	adminKey, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)
	return adminKey
}

func generateTestCertificate(t *testing.T, adminPrivKey ed25519.PrivateKey, nodePubKey ed25519.PublicKey) *controlplane.MembershipCertificate {
	now := time.Now()
	cert := controlplane.NewMembershipCertificate(
		"test-node-001",
		nodePubKey,
		[]string{"client"},
		"desktop",
		now,
		now.Add(90*24*time.Hour), // 90 days
	)

	err := controlplane.SignCertificate(cert, adminPrivKey)
	require.NoError(t, err)

	return cert
}

func TestNewHandshakeIdentity(t *testing.T) {
	// Generate admin keypair
	adminPub, adminPriv := generateTestKeypair(t)

	// Generate node keypair
	nodePub, nodePriv := generateTestKeypair(t)

	// Create certificate
	cert := generateTestCertificate(t, adminPriv, nodePub)

	// Derive NodeID (in real code, would use crypto.DeriveNodeID)
	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	// Create handshake
	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)
	require.NotNil(t, handshake)

	// Verify fields
	assert.Equal(t, HelloMagic, handshake.Magic)
	assert.Equal(t, HelloVersion, handshake.Version)
	assert.Equal(t, nodeID, handshake.NodeID)
	assert.Equal(t, nodePub, handshake.NodePublicKey)
	assert.NotNil(t, handshake.MembershipCert)
	assert.NotZero(t, handshake.Nonce)
	assert.NotZero(t, handshake.NonceTimestamp)
	assert.Len(t, handshake.SignatureOverNonce, ed25519.SignatureSize)
	assert.Equal(t, "client", handshake.Role)

	// Verify handshake (full verification)
	err = VerifyPeerIdentity(handshake, wrapAdminKey(t, adminPub), time.Now(), 300)
	assert.NoError(t, err)
}

func TestNewHandshakeIdentity_NilCertificate(t *testing.T) {
	nodePub, nodePriv := generateTestKeypair(t)
	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, nil)
	assert.Error(t, err)
	assert.Nil(t, handshake)
	assert.Contains(t, err.Error(), "certificate required")
}

func TestNewHandshakeIdentity_CertPubKeyMismatch(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)
	wrongPub, _ := generateTestKeypair(t)

	// Create certificate for wrong public key
	cert := generateTestCertificate(t, adminPriv, wrongPub)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	assert.Error(t, err)
	assert.Nil(t, handshake)
	assert.Contains(t, err.Error(), "does not match")

	_ = adminPub // Avoid unused variable
}

func TestVerifyPeerIdentity_ValidHandshake(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)
	cert := generateTestCertificate(t, adminPriv, nodePub)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	// Verify should succeed
	err = VerifyPeerIdentity(handshake, wrapAdminKey(t, adminPub), time.Now(), 300)
	assert.NoError(t, err)
}

func TestVerifyPeerIdentity_WrongAdminKey(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	wrongAdminPub, _ := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)
	cert := generateTestCertificate(t, adminPriv, nodePub)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	// Verify should fail with wrong admin key
	err = VerifyPeerIdentity(handshake, wrapAdminKey(t, wrongAdminPub), time.Now(), 300)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid admin signature")

	_ = adminPub // Avoid unused variable
}

func TestVerifyPeerIdentity_ExpiredCertificate(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)

	// Create expired certificate
	past := time.Now().Add(-100 * 24 * time.Hour) // 100 days ago
	cert := controlplane.NewMembershipCertificate(
		"test-node-001",
		nodePub,
		[]string{"client"},
		"desktop",
		past.Add(-1*time.Hour),
		past, // Already expired
	)
	err := controlplane.SignCertificate(cert, adminPriv)
	require.NoError(t, err)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	// Verify should fail (expired)
	err = VerifyPeerIdentity(handshake, wrapAdminKey(t, adminPub), time.Now(), 300)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "certificate not valid")
}

func TestVerifyPeerIdentity_NotYetValid(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)

	// Create certificate valid in future
	future := time.Now().Add(24 * time.Hour)
	cert := controlplane.NewMembershipCertificate(
		"test-node-001",
		nodePub,
		[]string{"client"},
		"desktop",
		future,                        // Starts tomorrow
		future.Add(90*24*time.Hour), // Expires in 90 days
	)
	err := controlplane.SignCertificate(cert, adminPriv)
	require.NoError(t, err)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	// Verify should fail (not yet valid)
	err = VerifyPeerIdentity(handshake, wrapAdminKey(t, adminPub), time.Now(), 300)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "certificate not valid")
}

func TestVerifyPeerIdentity_InvalidProofOfPossession(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)
	cert := generateTestCertificate(t, adminPriv, nodePub)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	// Tamper with nonce signature
	handshake.SignatureOverNonce[0] ^= 0xFF

	// Verify should fail (invalid signature)
	err = VerifyPeerIdentity(handshake, wrapAdminKey(t, adminPub), time.Now(), 300)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid proof-of-possession")
}

func TestVerifyPeerIdentity_StaleNonce(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)
	cert := generateTestCertificate(t, adminPriv, nodePub)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	// Make nonce timestamp old (10 minutes ago)
	handshake.NonceTimestamp = time.Now().Unix() - 600

	// Verify should fail with maxNonceAge=300s (5 minutes)
	err = VerifyPeerIdentity(handshake, wrapAdminKey(t, adminPub), time.Now(), 300)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "nonce too old")
}

func TestVerifyPeerIdentity_FutureNonce(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)
	cert := generateTestCertificate(t, adminPriv, nodePub)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	// Make nonce timestamp in future
	handshake.NonceTimestamp = time.Now().Unix() + 3600 // 1 hour ahead

	// Verify should fail (clock skew)
	err = VerifyPeerIdentity(handshake, wrapAdminKey(t, adminPub), time.Now(), 300)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "future")
}

func TestSerializeDeserializeHandshakeIdentity(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)
	cert := generateTestCertificate(t, adminPriv, nodePub)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	// Create handshake
	original, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	// Serialize
	data, err := SerializeHandshakeIdentity(original)
	require.NoError(t, err)
	assert.NotEmpty(t, data)

	// Deserialize
	deserialized, err := DeserializeHandshakeIdentity(data)
	require.NoError(t, err)
	require.NotNil(t, deserialized)

	// Verify fields match
	assert.Equal(t, original.Magic, deserialized.Magic)
	assert.Equal(t, original.Version, deserialized.Version)
	assert.Equal(t, original.NodeID, deserialized.NodeID)
	assert.Equal(t, original.NodePublicKey, deserialized.NodePublicKey)
	assert.Equal(t, original.Nonce, deserialized.Nonce)
	assert.Equal(t, original.NonceTimestamp, deserialized.NonceTimestamp)
	assert.Equal(t, original.SignatureOverNonce, deserialized.SignatureOverNonce)
	assert.Equal(t, original.Role, deserialized.Role)
	assert.Equal(t, original.Timestamp, deserialized.Timestamp)

	// Verify certificate fields
	assert.Equal(t, original.MembershipCert.NodeID, deserialized.MembershipCert.NodeID)
	assert.Equal(t, original.MembershipCert.Platform, deserialized.MembershipCert.Platform)

	// Verify deserialized handshake (full verification)
	err = VerifyPeerIdentity(deserialized, wrapAdminKey(t, adminPub), time.Now(), 300)
	assert.NoError(t, err)
}

func TestDeserializeHandshakeIdentity_TooShort(t *testing.T) {
	data := make([]byte, 100) // Too short
	handshake, err := DeserializeHandshakeIdentity(data)
	assert.Error(t, err)
	assert.Nil(t, handshake)
	assert.Contains(t, err.Error(), "too short")
}

func TestDeserializeHandshakeIdentity_InvalidMagic(t *testing.T) {
	data := make([]byte, 200)
	// Set invalid magic
	data[0] = 0xAA
	data[1] = 0xBB
	data[2] = 0xCC
	data[3] = 0xDD

	handshake, err := DeserializeHandshakeIdentity(data)
	assert.Error(t, err)
	assert.Nil(t, handshake)
	assert.Contains(t, err.Error(), "invalid magic")
}

func TestHandshakeIdentity_GetAllowedRoles(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)

	// Create cert with multiple roles
	now := time.Now()
	cert := controlplane.NewMembershipCertificate(
		"test-node-001",
		nodePub,
		[]string{"client", "relay"},
		"desktop",
		now,
		now.Add(90*24*time.Hour),
	)
	err := controlplane.SignCertificate(cert, adminPriv)
	require.NoError(t, err)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	roles := handshake.GetAllowedRoles()
	assert.Equal(t, []string{"client", "relay"}, roles)

	_ = adminPub // Avoid unused variable
}

func TestHandshakeIdentity_GetPlatform(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)
	cert := generateTestCertificate(t, adminPriv, nodePub)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	platform := handshake.GetPlatform()
	assert.Equal(t, "desktop", platform)

	_ = adminPub // Avoid unused variable
}

func TestHandshakeIdentity_GetRegion(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)

	now := time.Now()
	cert := controlplane.NewMembershipCertificate(
		"test-node-001",
		nodePub,
		[]string{"client"},
		"mobile",
		now,
		now.Add(90*24*time.Hour),
	)
	cert.Region = "IR"
	err := controlplane.SignCertificate(cert, adminPriv)
	require.NoError(t, err)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	region := handshake.GetRegion()
	assert.Equal(t, "IR", region)

	_ = adminPub // Avoid unused variable
}

func TestHandshakeIdentity_GetCertificateExpiry(t *testing.T) {
	adminPub, adminPriv := generateTestKeypair(t)
	nodePub, nodePriv := generateTestKeypair(t)

	now := time.Now()
	expiresAt := now.Add(90 * 24 * time.Hour)
	cert := controlplane.NewMembershipCertificate(
		"test-node-001",
		nodePub,
		[]string{"client"},
		"desktop",
		now,
		expiresAt,
	)
	err := controlplane.SignCertificate(cert, adminPriv)
	require.NoError(t, err)

	var nodeID [32]byte
	copy(nodeID[:], nodePub[:])

	handshake, err := NewHandshakeIdentity(nodeID, nodePriv, nodePub, cert)
	require.NoError(t, err)

	expiry := handshake.GetCertificateExpiry()
	assert.WithinDuration(t, expiresAt, expiry, 1*time.Second)

	_ = adminPub // Avoid unused variable
}
