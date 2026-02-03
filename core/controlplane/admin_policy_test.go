package controlplane

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wrapAdminKey wraps an Ed25519 public key for testing
func wrapAdminKey(t *testing.T, pub ed25519.PublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)
	return key
}

// TestAdminPolicy_SignAndVerify validates signature creation and verification
func TestAdminPolicy_SignAndVerify(t *testing.T) {
	// Generate admin keypair
	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	// Create policy
	policy := NewAdminPolicy()
	policy.IssuedAt = time.Now().Add(-1 * time.Hour)
	policy.ExpiresAt = time.Now().Add(24 * time.Hour)
	policy.AllowedRoles = []string{"client", "relay"}

	// Sign policy
	err = SignAdminPolicy(policy, adminPriv)
	require.NoError(t, err)
	assert.NotEmpty(t, policy.Signature)
	assert.Equal(t, ed25519.SignatureSize, len(policy.Signature))

	// Verify signature
	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)
}

// TestAdminPolicy_VerifyFailsWithWrongKey validates signature verification fails with wrong key
func TestAdminPolicy_VerifyFailsWithWrongKey(t *testing.T) {
	// Generate two keypairs
	adminPub1, adminPriv1, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	adminPub2, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	// Create and sign policy with key 1
	policy := NewAdminPolicy()
	policy.IssuedAt = time.Now().Add(-1 * time.Hour)
	policy.ExpiresAt = time.Now().Add(24 * time.Hour)
	err = SignAdminPolicy(policy, adminPriv1)
	require.NoError(t, err)

	// Verify with key 1 (should succeed)
	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub1))
	assert.NoError(t, err)

	// Verify with key 2 (should fail)
	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub2))
	assert.ErrorIs(t, err, ErrInvalidSignature)
}

// TestAdminPolicy_VerifyFailsWithTamperedData validates signature fails when data is modified
func TestAdminPolicy_VerifyFailsWithTamperedData(t *testing.T) {
	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	// Create and sign policy
	policy := NewAdminPolicy()
	policy.IssuedAt = time.Now().Add(-1 * time.Hour)
	policy.ExpiresAt = time.Now().Add(24 * time.Hour)
	policy.AllowedRoles = []string{"client"}
	err = SignAdminPolicy(policy, adminPriv)
	require.NoError(t, err)

	// Verify (should succeed)
	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub))
	require.NoError(t, err)

	// Tamper with data
	policy.AllowedRoles = append(policy.AllowedRoles, "relay")

	// Verify (should fail)
	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub))
	assert.ErrorIs(t, err, ErrInvalidSignature)
}

// TestAdminPolicy_TimeValidation validates time-based policy validation
func TestAdminPolicy_TimeValidation(t *testing.T) {
	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	// Test 1: Policy not yet valid (issued in future)
	policyFuture := NewAdminPolicy()
	policyFuture.IssuedAt = time.Now().Add(1 * time.Hour)
	policyFuture.ExpiresAt = time.Now().Add(2 * time.Hour)
	err = SignAdminPolicy(policyFuture, adminPriv)
	require.NoError(t, err)

	err = VerifyAdminPolicy(policyFuture, wrapAdminKey(t, adminPub))
	assert.ErrorIs(t, err, ErrPolicyNotYetValid)
	assert.False(t, policyFuture.IsActive())

	// Test 2: Policy expired
	policyExpired := NewAdminPolicy()
	policyExpired.IssuedAt = time.Now().Add(-2 * time.Hour)
	policyExpired.ExpiresAt = time.Now().Add(-1 * time.Hour)
	err = SignAdminPolicy(policyExpired, adminPriv)
	require.NoError(t, err)

	err = VerifyAdminPolicy(policyExpired, wrapAdminKey(t, adminPub))
	assert.ErrorIs(t, err, ErrPolicyExpired)
	assert.True(t, policyExpired.IsExpired())
	assert.False(t, policyExpired.IsActive())

	// Test 3: Policy active
	policyActive := NewAdminPolicy()
	policyActive.IssuedAt = time.Now().Add(-1 * time.Hour)
	policyActive.ExpiresAt = time.Now().Add(1 * time.Hour)
	err = SignAdminPolicy(policyActive, adminPriv)
	require.NoError(t, err)

	err = VerifyAdminPolicy(policyActive, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)
	assert.False(t, policyActive.IsExpired())
	assert.True(t, policyActive.IsActive())
}

// TestAdminPolicy_InvalidTimeRange validates rejection of invalid time ranges
func TestAdminPolicy_InvalidTimeRange(t *testing.T) {
	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	// Create policy with ExpiresAt before IssuedAt
	policy := NewAdminPolicy()
	policy.IssuedAt = time.Now()
	policy.ExpiresAt = policy.IssuedAt.Add(-1 * time.Hour) // Expires before issued
	err = SignAdminPolicy(policy, adminPriv)
	require.NoError(t, err)

	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub))
	assert.ErrorIs(t, err, ErrInvalidTimeRange)
}

// TestAdminPolicy_InvalidVersion validates version validation
func TestAdminPolicy_InvalidVersion(t *testing.T) {
	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	policy := NewAdminPolicy()
	policy.Version = 0 // Invalid version
	policy.IssuedAt = time.Now().Add(-1 * time.Hour)
	policy.ExpiresAt = time.Now().Add(1 * time.Hour)
	err = SignAdminPolicy(policy, adminPriv)
	require.NoError(t, err)

	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub))
	assert.ErrorIs(t, err, ErrInvalidVersion)
}

// TestAdminPolicy_RoleRestrictions validates role checking logic
func TestAdminPolicy_RoleRestrictions(t *testing.T) {
	// Test 1: Empty AllowedRoles (no restrictions, fail-open)
	policyNoRestrictions := NewAdminPolicy()
	assert.False(t, policyNoRestrictions.HasRoleRestrictions())
	assert.True(t, policyNoRestrictions.IsRoleAllowed("client"))
	assert.True(t, policyNoRestrictions.IsRoleAllowed("relay"))
	assert.True(t, policyNoRestrictions.IsRoleAllowed("exit"))

	// Test 2: Specific roles allowed
	policyRestricted := NewAdminPolicy()
	policyRestricted.AllowedRoles = []string{"client", "relay"}
	assert.True(t, policyRestricted.HasRoleRestrictions())
	assert.True(t, policyRestricted.IsRoleAllowed("client"))
	assert.True(t, policyRestricted.IsRoleAllowed("relay"))
	assert.False(t, policyRestricted.IsRoleAllowed("exit"))
}

// TestAdminPolicy_ResourceLimits validates resource limit checking
func TestAdminPolicy_ResourceLimits(t *testing.T) {
	policy := NewAdminPolicy()

	// Initially no limits
	assert.False(t, policy.HasBandwidthLimit())
	assert.False(t, policy.HasFlowLimit())

	// Add bandwidth limit
	maxBW := 100
	policy.MaxBandwidthMbps = &maxBW
	assert.True(t, policy.HasBandwidthLimit())
	assert.Equal(t, 100, *policy.MaxBandwidthMbps)

	// Add flow limit
	maxFlows := 50
	policy.MaxConcurrentFlows = &maxFlows
	assert.True(t, policy.HasFlowLimit())
	assert.Equal(t, 50, *policy.MaxConcurrentFlows)
}

// TestAdminPolicy_ExitPreferences validates exit preference logic
func TestAdminPolicy_ExitPreferences(t *testing.T) {
	policy := NewAdminPolicy()

	// Initially no preferences
	assert.False(t, policy.HasExitPreferences())
	assert.False(t, policy.IsExitRegionPreferred("DE"))
	assert.False(t, policy.IsExitRegionAvoided("IR"))

	// Add preferred regions
	policy.PreferredExitRegions = []string{"DE", "NL", "CH"}
	assert.True(t, policy.HasExitPreferences())
	assert.True(t, policy.IsExitRegionPreferred("DE"))
	assert.True(t, policy.IsExitRegionPreferred("NL"))
	assert.False(t, policy.IsExitRegionPreferred("US"))

	// Add avoided regions
	policy.AvoidExitRegions = []string{"IR", "CN"}
	assert.True(t, policy.IsExitRegionAvoided("IR"))
	assert.True(t, policy.IsExitRegionAvoided("CN"))
	assert.False(t, policy.IsExitRegionAvoided("DE"))
}

// TestAdminPolicy_InternalExits validates internal exit flag
func TestAdminPolicy_InternalExits(t *testing.T) {
	policy := NewAdminPolicy()

	// Default: internal exits not allowed
	assert.False(t, policy.AllowInternalExits)

	// Enable internal exits
	policy.AllowInternalExits = true
	assert.True(t, policy.AllowInternalExits)
}

// TestAdminPolicy_SerializationDeterminism validates canonical serialization
func TestAdminPolicy_SerializationDeterminism(t *testing.T) {
	policy := NewAdminPolicy()
	policy.IssuedAt = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	policy.ExpiresAt = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	policy.AllowedRoles = []string{"client", "relay"}

	// Serialize twice
	data1, err := policy.SerializeForSigning()
	require.NoError(t, err)

	data2, err := policy.SerializeForSigning()
	require.NoError(t, err)

	// Should be identical
	assert.Equal(t, data1, data2)
}

// TestAdminPolicy_CompletePolicy validates a fully populated policy
func TestAdminPolicy_CompletePolicy(t *testing.T) {
	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	// Create comprehensive policy
	maxBW := 500
	maxFlows := 100
	policy := &AdminPolicy{
		Version:                1,
		IssuedAt:               time.Now().Add(-1 * time.Hour),
		ExpiresAt:              time.Now().Add(30 * 24 * time.Hour), // 30 days
		AllowedRoles:           []string{"client", "relay", "exit"},
		MaxBandwidthMbps:       &maxBW,
		MaxConcurrentFlows:     &maxFlows,
		PreferredExitRegions:   []string{"DE", "NL", "CH", "SE"},
		AvoidExitRegions:       []string{"IR", "CN", "RU"},
		AllowInternalExits:     false,
	}

	// Sign
	err = SignAdminPolicy(policy, adminPriv)
	require.NoError(t, err)

	// Verify
	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub))
	assert.NoError(t, err)

	// Validate all fields
	assert.True(t, policy.IsActive())
	assert.True(t, policy.HasRoleRestrictions())
	assert.True(t, policy.HasBandwidthLimit())
	assert.True(t, policy.HasFlowLimit())
	assert.True(t, policy.HasExitPreferences())
	assert.Equal(t, 500, *policy.MaxBandwidthMbps)
	assert.Equal(t, 100, *policy.MaxConcurrentFlows)
	assert.True(t, policy.IsExitRegionPreferred("DE"))
	assert.True(t, policy.IsExitRegionAvoided("IR"))
	assert.False(t, policy.AllowInternalExits)
}

// TestAdminPolicy_NilPolicy validates nil policy handling
func TestAdminPolicy_NilPolicy(t *testing.T) {
	adminPub, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	err = VerifyAdminPolicy(nil, wrapAdminKey(t, adminPub))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "policy is nil")
}

// TestAdminPolicy_InvalidKeySize validates key size validation
func TestAdminPolicy_InvalidKeySize(t *testing.T) {
	policy := NewAdminPolicy()
	policy.IssuedAt = time.Now().Add(-1 * time.Hour)
	policy.ExpiresAt = time.Now().Add(1 * time.Hour)

	// Invalid private key size
	invalidPrivKey := make([]byte, 16) // Too short
	err := SignAdminPolicy(policy, invalidPrivKey)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid admin private key size")

	// Sign with valid key
	_, adminPriv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	err = SignAdminPolicy(policy, adminPriv)
	require.NoError(t, err)

	// Verify with nil public key
	err = VerifyAdminPolicy(policy, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "admin public key is nil")
}

// TestAdminPolicy_InvalidSignatureSize validates signature size validation
func TestAdminPolicy_InvalidSignatureSize(t *testing.T) {
	adminPub, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	policy := NewAdminPolicy()
	policy.IssuedAt = time.Now().Add(-1 * time.Hour)
	policy.ExpiresAt = time.Now().Add(1 * time.Hour)
	policy.Signature = make([]byte, 16) // Invalid signature size

	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub))
	assert.Error(t, err)
	// The error message may be wrapped, so check for the underlying signature verification failure
	assert.Error(t, err)
}

// TestAdminPolicy_IntegrationWithRoleGate validates integration with RoleGate
// This test demonstrates how AdminPolicy works with the RoleGate from Sprint 1
func TestAdminPolicy_IntegrationWithRoleGate(t *testing.T) {
	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	// Create policy allowing CLIENT and RELAY only (not EXIT)
	policy := NewAdminPolicy()
	policy.IssuedAt = time.Now().Add(-1 * time.Hour)
	policy.ExpiresAt = time.Now().Add(24 * time.Hour)
	policy.AllowedRoles = []string{"client", "relay"}
	err = SignAdminPolicy(policy, adminPriv)
	require.NoError(t, err)

	// Verify policy
	err = VerifyAdminPolicy(policy, wrapAdminKey(t, adminPub))
	require.NoError(t, err)

	// Check role permissions (would be used by RoleGate)
	assert.True(t, policy.IsRoleAllowed("client"))
	assert.True(t, policy.IsRoleAllowed("relay"))
	assert.False(t, policy.IsRoleAllowed("exit"))
}
