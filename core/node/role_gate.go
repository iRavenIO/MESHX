package node

import (
	"fmt"
	"sync"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"go.uber.org/zap"
)

// Note: NodeRole is defined in node.go as:
// type NodeRole string
// const (
//     NodeNodeRoleClient = "client"
//     NodeNodeRoleRelay  = "relay"
//     NodeNodeRoleExit   = "exit"
// )

// UserSettings represents local user configuration
type UserSettings struct {
	EnableRelay bool
	EnableExit  bool
}

// RoleGate enforces role restrictions based on platform, admin policy, and user settings
type RoleGate struct {
	mu sync.RWMutex

	platform     Platform
	adminPolicy  *controlplane.AdminPolicy // Optional, signed by operator
	userSettings *UserSettings             // Local user preferences

	logger *zap.Logger
}

// NewRoleGate creates a new role gate
func NewRoleGate(platform Platform, logger *zap.Logger) *RoleGate {
	return &RoleGate{
		platform: platform,
		userSettings: &UserSettings{
			EnableRelay: false,
			EnableExit:  false,
		},
		logger: logger,
	}
}

// SetAdminPolicy updates the admin policy (must be verified externally)
func (rg *RoleGate) SetAdminPolicy(policy *controlplane.AdminPolicy) {
	rg.mu.Lock()
	defer rg.mu.Unlock()
	rg.adminPolicy = policy

	rg.logger.Info("Admin policy updated",
		zap.Int("allowed_roles", len(policy.AllowedRoles)),
		zap.Bool("active", policy.IsActive()))
}

// SetUserSettings updates user preferences
func (rg *RoleGate) SetUserSettings(settings *UserSettings) {
	rg.mu.Lock()
	defer rg.mu.Unlock()
	rg.userSettings = settings

	rg.logger.Info("User settings updated",
		zap.Bool("relay_enabled", settings.EnableRelay),
		zap.Bool("exit_enabled", settings.EnableExit))
}

// IsRoleAllowed checks if a role is permitted
// Returns (allowed, reason)
// Precedence: Platform limits > Admin policy > User settings
func (rg *RoleGate) IsRoleAllowed(role NodeRole) (bool, string) {
	rg.mu.RLock()
	defer rg.mu.RUnlock()

	// Step 1: Platform hard limits (highest precedence)
	platformAllowed, reason := rg.isPlatformAllowed(role)
	if !platformAllowed {
		return false, reason
	}

	// Step 2: Admin policy (if present)
	if rg.adminPolicy != nil {
		adminAllowed, reason := rg.isAdminAllowed(role)
		if !adminAllowed {
			return false, reason
		}
	}

	// Step 3: User settings (lowest precedence, can only restrict)
	userAllowed, reason := rg.isUserAllowed(role)
	if !userAllowed {
		return false, reason
	}

	return true, "role allowed"
}

// isPlatformAllowed checks platform-level hard limits
func (rg *RoleGate) isPlatformAllowed(role NodeRole) (bool, string) {
	switch rg.platform {
	case PlatformMobile:
		// Mobile: CLIENT ONLY (hard enforced, cannot be overridden)
		if role != NodeRoleClient {
			return false, fmt.Sprintf("mobile devices cannot act as %s (security + battery constraints)", role)
		}
		return true, ""

	case PlatformDesktop:
		// Desktop: All roles potentially allowed (subject to admin policy + user opt-in)
		return true, ""

	case PlatformServer:
		// Server: All roles allowed (subject to admin policy)
		return true, ""

	default:
		// Unknown platform: CLIENT only (safe default)
		if role != NodeRoleClient {
			return false, fmt.Sprintf("unknown platform cannot act as %s (safe default)", role)
		}
		return true, ""
	}
}

// isAdminAllowed checks admin policy restrictions
func (rg *RoleGate) isAdminAllowed(role NodeRole) (bool, string) {
	if rg.adminPolicy == nil {
		// No policy = no restrictions from admin
		return true, ""
	}

	// Convert NodeRole to string for AdminPolicy
	// Use AdminPolicy's IsRoleAllowed method (fail-open if no restrictions)
	if !rg.adminPolicy.IsRoleAllowed(string(role)) {
		return false, fmt.Sprintf("role %s not permitted by admin policy", role)
	}

	return true, ""
}

// isUserAllowed checks user settings
func (rg *RoleGate) isUserAllowed(role NodeRole) (bool, string) {
	if rg.userSettings == nil {
		// No user settings = CLIENT only (safe default)
		if role != NodeRoleClient {
			return false, fmt.Sprintf("role %s not enabled in user settings", role)
		}
		return true, ""
	}

	switch role {
	case NodeRoleClient:
		// Client role always allowed at user level
		return true, ""

	case NodeRoleRelay:
		if !rg.userSettings.EnableRelay {
			return false, "relay role not enabled by user"
		}
		return true, ""

	case NodeRoleExit:
		if !rg.userSettings.EnableExit {
			return false, "exit role not enabled by user"
		}
		return true, ""

	default:
		return false, "unknown role"
	}
}

// GetAllowedRoles returns all currently allowed roles
func (rg *RoleGate) GetAllowedRoles() []NodeRole {
	rg.mu.RLock()
	defer rg.mu.RUnlock()

	allowed := []NodeRole{}
	for _, role := range []NodeRole{NodeRoleClient, NodeRoleRelay, NodeRoleExit} {
		if ok, _ := rg.IsRoleAllowed(role); ok {
			allowed = append(allowed, role)
		}
	}
	return allowed
}

// GetPlatform returns the current platform
func (rg *RoleGate) GetPlatform() Platform {
	rg.mu.RLock()
	defer rg.mu.RUnlock()
	return rg.platform
}

// CanBecomeRelay checks if node can act as relay
func (rg *RoleGate) CanBecomeRelay() bool {
	allowed, _ := rg.IsRoleAllowed(NodeRoleRelay)
	return allowed
}

// CanBecomeExit checks if node can act as exit
func (rg *RoleGate) CanBecomeExit() bool {
	allowed, _ := rg.IsRoleAllowed(NodeRoleExit)
	return allowed
}

// MustBeClientOnly returns true if node can ONLY be client (mobile)
func (rg *RoleGate) MustBeClientOnly() bool {
	rg.mu.RLock()
	defer rg.mu.RUnlock()
	return rg.platform.IsMobile()
}
