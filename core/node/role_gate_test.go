package node

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

// TestRoleGate_Mobile_ClientOnly validates mobile devices can ONLY be clients
func TestRoleGate_Mobile_ClientOnly(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	rg := NewRoleGate(PlatformMobile, logger)

	// Client role allowed
	allowed, _ := rg.IsRoleAllowed(NodeRoleClient)
	assert.True(t, allowed, "Mobile should allow CLIENT role")

	// Relay role forbidden (hard limit)
	allowed, reason := rg.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "Mobile should NOT allow RELAY role")
	assert.Contains(t, reason, "mobile devices cannot act as relay")

	// Exit role forbidden (hard limit)
	allowed, reason = rg.IsRoleAllowed(NodeRoleExit)
	assert.False(t, allowed, "Mobile should NOT allow EXIT role")
	assert.Contains(t, reason, "mobile devices cannot act as exit")
}

// TestRoleGate_Mobile_CannotOverride validates admin policy cannot override mobile limits
func TestRoleGate_Mobile_CannotOverride(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	rg := NewRoleGate(PlatformMobile, logger)

	// Try to allow relay via admin policy
	policy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay", "exit"},
	}
	rg.SetAdminPolicy(policy)

	// Still forbidden (platform limit overrides policy)
	allowed, reason := rg.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "Mobile should NOT allow RELAY even with admin policy")
	assert.Contains(t, reason, "mobile devices cannot act as relay")

	// Try to enable via user settings
	settings := &UserSettings{
		EnableRelay: true,
		EnableExit:  true,
	}
	rg.SetUserSettings(settings)

	// Still forbidden (platform limit overrides everything)
	allowed, _ = rg.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "Mobile should NOT allow RELAY even with user opt-in")
}

// TestRoleGate_Desktop_DefaultClientOnly validates desktop default is CLIENT only
func TestRoleGate_Desktop_DefaultClientOnly(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	rg := NewRoleGate(PlatformDesktop, logger)

	// Client allowed
	allowed, _ := rg.IsRoleAllowed(NodeRoleClient)
	assert.True(t, allowed, "Desktop should allow CLIENT by default")

	// Relay NOT allowed (no user opt-in)
	allowed, reason := rg.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "Desktop should NOT allow RELAY without user opt-in")
	assert.Contains(t, reason, "not enabled by user")

	// Exit NOT allowed (no user opt-in)
	allowed, reason = rg.IsRoleAllowed(NodeRoleExit)
	assert.False(t, allowed, "Desktop should NOT allow EXIT without user opt-in")
	assert.Contains(t, reason, "not enabled by user")
}

// TestRoleGate_Desktop_RelayWithPolicy validates desktop can become relay with policy + opt-in
func TestRoleGate_Desktop_RelayWithPolicy(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	rg := NewRoleGate(PlatformDesktop, logger)

	// Step 1: Add admin policy allowing relay
	policy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay"},
	}
	rg.SetAdminPolicy(policy)

	// Still not allowed (user must opt-in)
	allowed, _ := rg.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "Desktop should NOT allow RELAY without user opt-in")

	// Step 2: User opts in
	settings := &UserSettings{
		EnableRelay: true,
		EnableExit:  false,
	}
	rg.SetUserSettings(settings)

	// Now allowed
	allowed, _ = rg.IsRoleAllowed(NodeRoleRelay)
	assert.True(t, allowed, "Desktop should allow RELAY with policy + opt-in")

	// But exit still not allowed (not in policy)
	allowed, _ = rg.IsRoleAllowed(NodeRoleExit)
	assert.False(t, allowed, "Desktop should NOT allow EXIT (not in policy)")
}

// TestRoleGate_Desktop_ExitWithPolicyAndOptIn validates desktop can become exit
func TestRoleGate_Desktop_ExitWithPolicyAndOptIn(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	rg := NewRoleGate(PlatformDesktop, logger)

	// Add admin policy allowing exit
	policy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay", "exit"},
	}
	rg.SetAdminPolicy(policy)

	// User opts in
	settings := &UserSettings{
		EnableRelay: true,
		EnableExit:  true,
	}
	rg.SetUserSettings(settings)

	// All roles allowed
	allowed, _ := rg.IsRoleAllowed(NodeRoleClient)
	assert.True(t, allowed, "Client should be allowed")

	allowed, _ = rg.IsRoleAllowed(NodeRoleRelay)
	assert.True(t, allowed, "Relay should be allowed")

	allowed, _ = rg.IsRoleAllowed(NodeRoleExit)
	assert.True(t, allowed, "Exit should be allowed")
}

// TestRoleGate_PrecedenceRules validates precedence: Platform > Admin > User
func TestRoleGate_PrecedenceRules(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Case 1: Platform limit overrides admin policy (mobile)
	rgMobile := NewRoleGate(PlatformMobile, logger)
	policy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay"}, // Admin allows relay
	}
	rgMobile.SetAdminPolicy(policy)
	settings := &UserSettings{EnableRelay: true}
	rgMobile.SetUserSettings(settings)

	allowed, _ := rgMobile.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "Platform limit overrides admin policy")

	// Case 2: Admin policy restricts user settings (desktop)
	rgDesktop := NewRoleGate(PlatformDesktop, logger)
	policyRestrictive := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client"}, // Admin allows CLIENT only
	}
	rgDesktop.SetAdminPolicy(policyRestrictive)
	settingsPermissive := &UserSettings{EnableRelay: true, EnableExit: true}
	rgDesktop.SetUserSettings(settingsPermissive)

	allowed, reason := rgDesktop.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "Admin policy overrides user settings")
	assert.Contains(t, reason, "not permitted by admin policy")

	// Case 3: User settings can further restrict (even if admin allows)
	rgDesktop2 := NewRoleGate(PlatformDesktop, logger)
	policyPermissive := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay", "exit"},
	}
	rgDesktop2.SetAdminPolicy(policyPermissive)
	settingsRestrictive := &UserSettings{EnableRelay: false, EnableExit: false}
	rgDesktop2.SetUserSettings(settingsRestrictive)

	allowed, reason = rgDesktop2.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "User can restrict even if admin allows")
	assert.Contains(t, reason, "not enabled by user")
}

// TestRoleGate_Server_AllRolesAllowedWithPolicy validates server nodes
func TestRoleGate_Server_AllRolesAllowedWithPolicy(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	rg := NewRoleGate(PlatformServer, logger)

	// Without policy: CLIENT only (safe default)
	allowed, _ := rg.IsRoleAllowed(NodeRoleClient)
	assert.True(t, allowed)

	allowed, _ = rg.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed)

	// With admin policy: All roles allowed
	policy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay", "exit"},
	}
	rg.SetAdminPolicy(policy)

	// User settings not required for server (policy is sufficient)
	// But we still need to set them to enable roles
	settings := &UserSettings{EnableRelay: true, EnableExit: true}
	rg.SetUserSettings(settings)

	allowed, _ = rg.IsRoleAllowed(NodeRoleClient)
	assert.True(t, allowed)

	allowed, _ = rg.IsRoleAllowed(NodeRoleRelay)
	assert.True(t, allowed)

	allowed, _ = rg.IsRoleAllowed(NodeRoleExit)
	assert.True(t, allowed)
}

// TestRoleGate_GetAllowedRoles validates GetAllowedRoles returns correct list
func TestRoleGate_GetAllowedRoles(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Mobile: CLIENT only
	rgMobile := NewRoleGate(PlatformMobile, logger)
	roles := rgMobile.GetAllowedRoles()
	assert.Len(t, roles, 1)
	assert.Equal(t, NodeRoleClient, roles[0])

	// Desktop with all roles enabled
	rgDesktop := NewRoleGate(PlatformDesktop, logger)
	policy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay", "exit"},
	}
	rgDesktop.SetAdminPolicy(policy)
	settings := &UserSettings{EnableRelay: true, EnableExit: true}
	rgDesktop.SetUserSettings(settings)

	roles = rgDesktop.GetAllowedRoles()
	assert.Len(t, roles, 3)
	assert.Contains(t, roles, NodeRoleClient)
	assert.Contains(t, roles, NodeRoleRelay)
	assert.Contains(t, roles, NodeRoleExit)
}

// TestRoleGate_HelperMethods validates convenience methods
func TestRoleGate_HelperMethods(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Mobile
	rgMobile := NewRoleGate(PlatformMobile, logger)
	assert.True(t, rgMobile.MustBeClientOnly())
	assert.False(t, rgMobile.CanBecomeRelay())
	assert.False(t, rgMobile.CanBecomeExit())

	// Desktop with relay enabled
	rgDesktop := NewRoleGate(PlatformDesktop, logger)
	policy := &controlplane.AdminPolicy{
		Version:      1,
		IssuedAt:     time.Now().Add(-1 * time.Hour),
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		AllowedRoles: []string{"client", "relay"},
	}
	rgDesktop.SetAdminPolicy(policy)
	settings := &UserSettings{EnableRelay: true}
	rgDesktop.SetUserSettings(settings)

	assert.False(t, rgDesktop.MustBeClientOnly())
	assert.True(t, rgDesktop.CanBecomeRelay())
	assert.False(t, rgDesktop.CanBecomeExit())
}

// TestRoleGate_NoAdminPolicy validates behavior without admin policy
func TestRoleGate_NoAdminPolicy(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Desktop without admin policy
	rgDesktop := NewRoleGate(PlatformDesktop, logger)

	// No policy = no restrictions from admin level
	// But user settings still apply (default = disabled)
	allowed, _ := rgDesktop.IsRoleAllowed(NodeRoleClient)
	assert.True(t, allowed, "Client always allowed")

	allowed, reason := rgDesktop.IsRoleAllowed(NodeRoleRelay)
	assert.False(t, allowed, "Relay not allowed without user opt-in")
	assert.Contains(t, reason, "not enabled by user")

	// Enable relay in user settings (no admin policy required for desktop)
	settings := &UserSettings{EnableRelay: true}
	rgDesktop.SetUserSettings(settings)

	// Now relay allowed (no admin policy, but user enabled)
	allowed, _ = rgDesktop.IsRoleAllowed(NodeRoleRelay)
	assert.True(t, allowed, "Relay allowed with user opt-in (no admin policy required)")
}

// TestRoleGate_ThreadSafety validates concurrent access
func TestRoleGate_ThreadSafety(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	rg := NewRoleGate(PlatformDesktop, logger)

	done := make(chan bool, 3)

	// Concurrent policy updates
	go func() {
		for i := 0; i < 100; i++ {
			policy := &controlplane.AdminPolicy{
				Version:      1,
				IssuedAt:     time.Now().Add(-1 * time.Hour),
				ExpiresAt:    time.Now().Add(24 * time.Hour),
				AllowedRoles: []string{"client", "relay"},
			}
			rg.SetAdminPolicy(policy)
		}
		done <- true
	}()

	// Concurrent settings updates
	go func() {
		for i := 0; i < 100; i++ {
			settings := &UserSettings{EnableRelay: i%2 == 0}
			rg.SetUserSettings(settings)
		}
		done <- true
	}()

	// Concurrent reads
	go func() {
		for i := 0; i < 100; i++ {
			_, _ = rg.IsRoleAllowed(NodeRoleRelay)
			_ = rg.GetAllowedRoles()
		}
		done <- true
	}()

	// Wait for all goroutines
	for i := 0; i < 3; i++ {
		<-done
	}

	// Should not panic and return valid state
	allowed, _ := rg.IsRoleAllowed(NodeRoleClient)
	assert.True(t, allowed)
}
