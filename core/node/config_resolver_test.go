package node

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// TestPlatformCapabilities_Mobile validates mobile platform hard limits
func TestPlatformCapabilities_Mobile(t *testing.T) {
	caps := GetPlatformCapabilities(PlatformMobile)

	// Mobile: CLIENT ONLY
	assert.Equal(t, []NodeRole{NodeRoleClient}, caps.AllowedRoles)
	assert.Equal(t, NodeRoleClient, caps.DefaultRole)

	// Relay and exit not allowed
	allowed, _ := caps.IsRoleAllowedByPlatform(NodeRoleRelay)
	assert.False(t, allowed, "Mobile cannot relay")

	allowed, _ = caps.IsRoleAllowedByPlatform(NodeRoleExit)
	assert.False(t, allowed, "Mobile cannot exit")

	// Client allowed
	allowed, _ = caps.IsRoleAllowedByPlatform(NodeRoleClient)
	assert.True(t, allowed, "Mobile can be client")

	// Conservative resource limits
	assert.Equal(t, 5, caps.MaxBandwidthMbps, "Mobile has low bandwidth cap")
	assert.Equal(t, 4, caps.MaxConcurrentFlows, "Mobile has low flow cap")
	assert.True(t, caps.AllowDTN, "Mobile needs DTN")
	assert.True(t, caps.OptimizeForBattery, "Mobile optimizes for battery")
}

// TestPlatformCapabilities_Desktop validates desktop platform capabilities
func TestPlatformCapabilities_Desktop(t *testing.T) {
	caps := GetPlatformCapabilities(PlatformDesktop)

	// Desktop: All roles allowed (but require admin for relay/exit)
	assert.Equal(t, []NodeRole{NodeRoleClient, NodeRoleRelay, NodeRoleExit}, caps.AllowedRoles)
	assert.Equal(t, NodeRoleClient, caps.DefaultRole)
	assert.True(t, caps.RequiresAdminForRelay)
	assert.True(t, caps.RequiresAdminForExit)

	// All roles within platform capability
	assert.True(t, caps.SupportsRole(NodeRoleClient))
	assert.True(t, caps.SupportsRole(NodeRoleRelay))
	assert.True(t, caps.SupportsRole(NodeRoleExit))

	// Moderate resource limits
	assert.Equal(t, 100, caps.MaxBandwidthMbps)
	assert.Equal(t, 50, caps.MaxConcurrentFlows)
	assert.False(t, caps.OptimizeForBattery, "Desktop doesn't optimize for battery")
}

// TestPlatformCapabilities_Server validates server platform capabilities
func TestPlatformCapabilities_Server(t *testing.T) {
	caps := GetPlatformCapabilities(PlatformServer)

	// Server: All roles, relay by default
	assert.Equal(t, []NodeRole{NodeRoleClient, NodeRoleRelay, NodeRoleExit}, caps.AllowedRoles)
	assert.Equal(t, NodeRoleRelay, caps.DefaultRole)

	// High resource limits
	assert.Equal(t, 0, caps.MaxBandwidthMbps, "Server has no bandwidth cap")
	assert.Equal(t, 10000, caps.MaxConcurrentFlows, "Server has high flow cap")
	assert.True(t, caps.OptimizeForThroughput, "Server optimizes for throughput")
	assert.False(t, caps.AllowDTN, "Server doesn't need DTN")
}

// TestConfigResolver_Mobile_CannotRelay validates mobile cannot become relay
func TestConfigResolver_Mobile_CannotRelay(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformMobile, logger)

	// User tries to enable relay
	clientConfig := NewDefaultClientConfig()
	clientConfig.EnableRelay = true

	// Admin policy allows relay
	adminPolicy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay"},
	}

	// Resolve config
	resolved, err := resolver.ResolveConfig(adminPolicy, clientConfig)
	require.NoError(t, err)

	// Should be CLIENT (platform override)
	assert.Equal(t, NodeRoleClient, resolved.ActiveRole)
	assert.Contains(t, resolved.ReasonForRole, "default", "Mobile forced to client")
}

// TestConfigResolver_Desktop_RelayRequiresAdmin validates desktop relay needs admin
func TestConfigResolver_Desktop_RelayRequiresAdmin(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformDesktop, logger)

	// User enables relay
	clientConfig := NewDefaultClientConfig()
	clientConfig.EnableRelay = true

	// Test 1: No admin policy - should fail
	resolved, err := resolver.ResolveConfig(nil, clientConfig)
	require.NoError(t, err)
	assert.Equal(t, NodeRoleClient, resolved.ActiveRole)
	assert.Contains(t, resolved.ReasonForRole, "requires admin")

	// Test 2: Admin policy allows relay - should succeed
	adminPolicy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay"},
	}

	resolved, err = resolver.ResolveConfig(adminPolicy, clientConfig)
	require.NoError(t, err)
	assert.Equal(t, NodeRoleRelay, resolved.ActiveRole)
	assert.Contains(t, resolved.ReasonForRole, "user enabled relay")
}

// TestConfigResolver_BandwidthPrecedence validates bandwidth resolution order
func TestConfigResolver_BandwidthPrecedence(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformDesktop, logger)

	// Desktop platform cap: 100 Mbps
	platformCap := 100

	// Test 1: No caps - should use platform cap
	clientConfig := NewDefaultClientConfig()
	resolved, err := resolver.ResolveConfig(nil, clientConfig)
	require.NoError(t, err)
	assert.Equal(t, platformCap, resolved.MaxBandwidthMbps)
	assert.Equal(t, "platform", resolved.BandwidthCappedBy)

	// Test 2: Admin cap (50) < Platform cap (100)
	adminCap := 50
	adminPolicy := &controlplane.AdminPolicy{
		Version:          1,
		IssuedAt:         time.Now().Add(-1 * time.Hour),
		ExpiresAt:        time.Now().Add(24 * time.Hour),
		MaxBandwidthMbps: &adminCap,
	}

	resolved, err = resolver.ResolveConfig(adminPolicy, clientConfig)
	require.NoError(t, err)
	assert.Equal(t, adminCap, resolved.MaxBandwidthMbps)
	assert.Equal(t, "admin", resolved.BandwidthCappedBy)

	// Test 3: User cap (20) < Admin cap (50) < Platform cap (100)
	userCap := 20
	clientConfig.PreferredBandwidthMbps = &userCap

	resolved, err = resolver.ResolveConfig(adminPolicy, clientConfig)
	require.NoError(t, err)
	assert.Equal(t, userCap, resolved.MaxBandwidthMbps)
	assert.Equal(t, "user", resolved.BandwidthCappedBy)

	// Test 4: User tries to exceed platform cap (should be capped by platform)
	userExcess := 150
	clientConfig.PreferredBandwidthMbps = &userExcess

	// Validation should catch this
	err = resolver.ValidateClientConfig(clientConfig)
	assert.Error(t, err, "User cannot exceed platform cap")
}

// TestConfigResolver_FlowsPrecedence validates flow limit resolution order
func TestConfigResolver_FlowsPrecedence(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformMobile, logger) // Mobile: 4 flows max

	platformCap := 4

	// Test 1: No caps - use platform
	clientConfig := NewDefaultClientConfig()
	resolved, err := resolver.ResolveConfig(nil, clientConfig)
	require.NoError(t, err)
	assert.Equal(t, platformCap, resolved.MaxConcurrentFlows)
	assert.Equal(t, "platform", resolved.FlowsCappedBy)

	// Test 2: User lowers to 2
	userCap := 2
	clientConfig.PreferredMaxFlows = &userCap

	resolved, err = resolver.ResolveConfig(nil, clientConfig)
	require.NoError(t, err)
	assert.Equal(t, userCap, resolved.MaxConcurrentFlows)
	assert.Equal(t, "user", resolved.FlowsCappedBy)
}

// TestConfigResolver_ExitPreferences validates exit preference merging
func TestConfigResolver_ExitPreferences(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformDesktop, logger)

	clientConfig := NewDefaultClientConfig()
	clientConfig.PreferredExitRegions = []string{"US", "CA"}
	clientConfig.AvoidedExitRegions = []string{"CN"}

	// Admin policy with different preferences
	adminPolicy := &controlplane.AdminPolicy{
		Version:              1,
		IssuedAt:             time.Now().Add(-1 * time.Hour),
		ExpiresAt:            time.Now().Add(24 * time.Hour),
		PreferredExitRegions: []string{"DE", "NL"},
		AvoidExitRegions:     []string{"RU"},
	}

	resolved, err := resolver.ResolveConfig(adminPolicy, clientConfig)
	require.NoError(t, err)

	// Preferred regions: merged (admin + user)
	assert.Contains(t, resolved.PreferredExitRegions, "DE")
	assert.Contains(t, resolved.PreferredExitRegions, "NL")
	assert.Contains(t, resolved.PreferredExitRegions, "US")
	assert.Contains(t, resolved.PreferredExitRegions, "CA")

	// Avoided regions: merged (admin + user)
	assert.Contains(t, resolved.AvoidedExitRegions, "RU")
	assert.Contains(t, resolved.AvoidedExitRegions, "CN")
}

// TestConfigResolver_InternalExitHandling validates internal exit resolution
func TestConfigResolver_InternalExitHandling(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformDesktop, logger)

	// Test 1: Admin disallows internal exits
	clientConfig := NewDefaultClientConfig()
	clientConfig.AllowInternalExits = true // User wants them

	adminPolicy := &controlplane.AdminPolicy{
		Version:            1,
		IssuedAt:           time.Now().Add(-1 * time.Hour),
		ExpiresAt:          time.Now().Add(24 * time.Hour),
		AllowInternalExits: false, // Admin says no
	}

	resolved, err := resolver.ResolveConfig(adminPolicy, clientConfig)
	require.NoError(t, err)
	assert.False(t, resolved.AllowInternalExits, "Admin policy overrides user")

	// Test 2: No admin policy, user preference used
	resolved, err = resolver.ResolveConfig(nil, clientConfig)
	require.NoError(t, err)
	assert.True(t, resolved.AllowInternalExits, "User preference used when no admin policy")
}

// TestConfigResolver_DTN validates DTN resolution
func TestConfigResolver_DTN(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Test 1: Mobile (allows DTN)
	resolverMobile := NewConfigResolver(PlatformMobile, logger)
	clientConfig := NewDefaultClientConfig()
	clientConfig.EnableDTN = true

	resolved, err := resolverMobile.ResolveConfig(nil, clientConfig)
	require.NoError(t, err)
	assert.True(t, resolved.AllowDTN, "Mobile allows DTN")

	// Test 2: Server (doesn't need DTN)
	resolverServer := NewConfigResolver(PlatformServer, logger)
	clientConfig.EnableDTN = true

	resolved, err = resolverServer.ResolveConfig(nil, clientConfig)
	require.NoError(t, err)
	assert.False(t, resolved.AllowDTN, "Server doesn't use DTN")
}

// TestConfigResolver_Validation validates client config validation
func TestConfigResolver_Validation(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformMobile, logger)

	// Test 1: Mobile tries to enable relay (invalid)
	clientConfig := NewDefaultClientConfig()
	clientConfig.EnableRelay = true

	err := resolver.ValidateClientConfig(clientConfig)
	assert.Error(t, err, "Mobile cannot enable relay")
	assert.Contains(t, err.Error(), "does not support relay")

	// Test 2: User exceeds platform bandwidth cap
	excessBW := 100 // Mobile cap is 5
	clientConfig.EnableRelay = false // Fix previous error
	clientConfig.PreferredBandwidthMbps = &excessBW

	err = resolver.ValidateClientConfig(clientConfig)
	assert.Error(t, err, "Cannot exceed platform bandwidth cap")
	assert.Contains(t, err.Error(), "exceeds platform cap")

	// Test 3: User exceeds platform flow cap
	excessFlows := 100 // Mobile cap is 4
	clientConfig.PreferredBandwidthMbps = nil // Fix previous error
	clientConfig.PreferredMaxFlows = &excessFlows

	err = resolver.ValidateClientConfig(clientConfig)
	assert.Error(t, err, "Cannot exceed platform flow cap")
	assert.Contains(t, err.Error(), "exceeds platform cap")

	// Test 4: Valid config
	validBW := 3
	validFlows := 2
	clientConfig.PreferredBandwidthMbps = &validBW
	clientConfig.PreferredMaxFlows = &validFlows

	err = resolver.ValidateClientConfig(clientConfig)
	assert.NoError(t, err, "Valid config should pass")
}

// TestConfigResolver_ServerDefaults validates server default behavior
func TestConfigResolver_ServerDefaults(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformServer, logger)

	clientConfig := NewDefaultClientConfig()

	// Admin policy allows relay
	adminPolicy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay", "exit"},
	}

	resolved, err := resolver.ResolveConfig(adminPolicy, clientConfig)
	require.NoError(t, err)

	// Server defaults to CLIENT (user hasn't opted into relay/exit)
	assert.Equal(t, NodeRoleClient, resolved.ActiveRole)

	// High resource limits
	assert.Greater(t, resolved.MaxBandwidthMbps, 100, "Server has high bandwidth")
	assert.Greater(t, resolved.MaxConcurrentFlows, 100, "Server has high flow cap")
}

// TestConfigResolver_ExpiredPolicy validates expired policy is ignored
func TestConfigResolver_ExpiredPolicy(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	resolver := NewConfigResolver(PlatformDesktop, logger)

	clientConfig := NewDefaultClientConfig()
	clientConfig.EnableRelay = true

	// Expired admin policy
	expiredPolicy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-2 * time.Hour),
		ExpiresAt:    time.Now().Add(-1 * time.Hour), // Expired
		AllowedRoles: []string{"client", "relay"},
	}

	resolved, err := resolver.ResolveConfig(expiredPolicy, clientConfig)
	require.NoError(t, err)

	// Should default to CLIENT (expired policy ignored)
	assert.Equal(t, NodeRoleClient, resolved.ActiveRole)
	assert.Contains(t, resolved.ReasonForRole, "requires admin", "Expired policy not applied")
}

// TestConfigResolver_DefaultClientConfig validates default config behavior
func TestConfigResolver_DefaultClientConfig(t *testing.T) {
	defaults := NewDefaultClientConfig()

	// Roles: disabled by default
	assert.False(t, defaults.EnableRelay)
	assert.False(t, defaults.EnableExit)

	// No bandwidth/flow preferences
	assert.Nil(t, defaults.PreferredBandwidthMbps)
	assert.Nil(t, defaults.PreferredMaxFlows)

	// No exit preferences
	assert.Empty(t, defaults.PreferredExitRegions)
	assert.Empty(t, defaults.AvoidedExitRegions)
	assert.False(t, defaults.AllowInternalExits)

	// Conservative behavior
	assert.True(t, defaults.ConservativeMode)
	assert.False(t, defaults.AggressiveRampUp)

	// DTN enabled
	assert.True(t, defaults.EnableDTN)
}
