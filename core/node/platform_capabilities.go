package node

import (
	"fmt"
)

// PlatformCapabilities defines hard limits and allowed behaviors per platform
// These are non-overridable constraints enforced at the platform level
//
// Design Philosophy:
// - Mobile devices: CLIENT ONLY (security + battery + background constraints)
// - Desktop devices: CLIENT default, optional RELAY/EXIT with admin policy
// - Server devices: RELAY/EXIT default, optimized for throughput
type PlatformCapabilities struct {
	// Role restrictions
	AllowedRoles     []NodeRole // Roles this platform can assume
	DefaultRole      NodeRole   // Default role on startup
	RequiresAdminForRelay bool  // Relay role requires admin policy
	RequiresAdminForExit  bool  // Exit role requires admin policy

	// Resource limits (hard caps, cannot be exceeded)
	MaxBandwidthMbps   int  // Maximum bandwidth in Mbps (0 = unlimited)
	MaxConcurrentFlows int  // Maximum concurrent flows
	MaxObjectSizeKB    int  // Maximum object size for chunking
	AllowDTN           bool // Allow DTN store-and-forward

	// Performance profile
	OptimizeForBattery     bool // Prioritize battery over performance
	OptimizeForThroughput  bool // Prioritize throughput over everything
	AllowBackgroundSync    bool // Allow background network activity
}

// GetPlatformCapabilities returns hard capabilities for a platform
// These define what the platform CAN do, not what it WILL do by default
func GetPlatformCapabilities(platform Platform) PlatformCapabilities {
	switch platform {
	case PlatformMobile:
		return getMobileCapabilities()
	case PlatformDesktop:
		return getDesktopCapabilities()
	case PlatformServer:
		return getServerCapabilities()
	default:
		// Unknown platform: ultra-conservative (CLIENT only, minimal resources)
		return PlatformCapabilities{
			AllowedRoles:           []NodeRole{NodeRoleClient},
			DefaultRole:            NodeRoleClient,
			RequiresAdminForRelay:  true,
			RequiresAdminForExit:   true,
			MaxBandwidthMbps:       10,
			MaxConcurrentFlows:     8,
			MaxObjectSizeKB:        128,
			AllowDTN:               true,
			OptimizeForBattery:     true,
			OptimizeForThroughput:  false,
			AllowBackgroundSync:    false,
		}
	}
}

// getMobileCapabilities returns capabilities for mobile platforms (Android, iOS)
//
// Security Rationale:
// - Mobile devices have unpredictable network conditions (WiFi/cellular switching)
// - Battery constraints make relay/exit unsustainable
// - Background restrictions prevent reliable forwarding
// - User mobility creates unstable connectivity
// - HARD RULE: Mobile devices CANNOT be relay or exit nodes under any circumstances
func getMobileCapabilities() PlatformCapabilities {
	return PlatformCapabilities{
		// CLIENT ONLY - Hard enforced, no exceptions
		AllowedRoles:           []NodeRole{NodeRoleClient},
		DefaultRole:            NodeRoleClient,
		RequiresAdminForRelay:  true, // Doesn't matter, relay not in AllowedRoles
		RequiresAdminForExit:   true, // Doesn't matter, exit not in AllowedRoles

		// Conservative resource limits
		MaxBandwidthMbps:       5,   // Low bandwidth cap (cellular data considerations)
		MaxConcurrentFlows:     4,   // Minimal concurrency (battery)
		MaxObjectSizeKB:        64,  // Small objects (cellular latency)
		AllowDTN:               true, // DTN essential for mobile (spotty connectivity)

		// Battery-first optimization
		OptimizeForBattery:     true,  // Prioritize battery life
		OptimizeForThroughput:  false, // Throughput secondary to battery
		AllowBackgroundSync:    true,  // Background DTN sync when possible
	}
}

// getDesktopCapabilities returns capabilities for desktop platforms (Windows, macOS, Linux)
//
// Design Rationale:
// - Desktop devices have stable power and network
// - Users can explicitly opt into relay/exit roles
// - Admin policy required to prevent accidental exposure
// - Default: CLIENT only (safe, low risk)
// - Optional: RELAY/EXIT with admin authorization + user opt-in
func getDesktopCapabilities() PlatformCapabilities {
	return PlatformCapabilities{
		// All roles allowed, but relay/exit require admin policy
		AllowedRoles:           []NodeRole{NodeRoleClient, NodeRoleRelay, NodeRoleExit},
		DefaultRole:            NodeRoleClient, // Safe default
		RequiresAdminForRelay:  true,           // Admin must explicitly allow relay
		RequiresAdminForExit:   true,           // Admin must explicitly allow exit

		// Moderate resource limits (can be raised by admin policy)
		MaxBandwidthMbps:       100, // Default cap (can be raised by admin)
		MaxConcurrentFlows:     50,  // Reasonable concurrency
		MaxObjectSizeKB:        1024, // 1 MB objects (high-speed mode)
		AllowDTN:               true, // DTN available for robustness

		// Balanced optimization
		OptimizeForBattery:     false, // Plugged in, battery not a concern
		OptimizeForThroughput:  false, // Balanced (not saturating like server)
		AllowBackgroundSync:    true,  // Can run in background
	}
}

// getServerCapabilities returns capabilities for server platforms (VPS, dedicated)
//
// Design Rationale:
// - Servers exist to forward traffic (relay/exit is their primary purpose)
// - Stable power, network, and location
// - High throughput optimization (no battery concerns)
// - AdminPolicy controls everything (no user preferences)
func getServerCapabilities() PlatformCapabilities {
	return PlatformCapabilities{
		// All roles allowed, relay/exit are the primary purpose
		AllowedRoles:           []NodeRole{NodeRoleClient, NodeRoleRelay, NodeRoleExit},
		DefaultRole:            NodeRoleRelay, // Servers exist to relay by default
		RequiresAdminForRelay:  true,          // Admin policy controls server behavior
		RequiresAdminForExit:   true,          // Admin policy controls server behavior

		// High resource limits (optimized for throughput)
		MaxBandwidthMbps:       0,     // Unlimited (no hard cap, rate-limited by hardware)
		MaxConcurrentFlows:     10000, // High concurrency
		MaxObjectSizeKB:        2048,  // 2 MB objects (maximum performance)
		AllowDTN:               false, // Servers don't need DTN (always connected)

		// Throughput-first optimization
		OptimizeForBattery:     false, // Plugged in, no battery
		OptimizeForThroughput:  true,  // Maximize throughput
		AllowBackgroundSync:    true,  // Always running (no background concept)
	}
}

// IsRoleAllowedByPlatform checks if a role is within platform hard limits
// This is the first check in the resolution chain (Platform > Admin > User)
func (pc *PlatformCapabilities) IsRoleAllowedByPlatform(role NodeRole) (bool, string) {
	for _, allowedRole := range pc.AllowedRoles {
		if allowedRole == role {
			return true, ""
		}
	}
	return false, fmt.Sprintf("role %s not allowed by platform capabilities", role)
}

// GetMaxBandwidth returns the hard bandwidth cap for this platform
// AdminPolicy and UserConfig cannot exceed this value
func (pc *PlatformCapabilities) GetMaxBandwidth() int {
	return pc.MaxBandwidthMbps
}

// GetMaxFlows returns the hard concurrency cap for this platform
func (pc *PlatformCapabilities) GetMaxFlows() int {
	return pc.MaxConcurrentFlows
}

// SupportsRole returns true if the platform can theoretically support this role
// (Doesn't check admin policy or user settings, just platform capability)
func (pc *PlatformCapabilities) SupportsRole(role NodeRole) bool {
	allowed, _ := pc.IsRoleAllowedByPlatform(role)
	return allowed
}

// String returns a human-readable summary of platform capabilities
func (pc *PlatformCapabilities) String() string {
	return fmt.Sprintf("PlatformCaps{roles=%v, default=%s, maxBW=%dMbps, maxFlows=%d, DTN=%v}",
		pc.AllowedRoles, pc.DefaultRole, pc.MaxBandwidthMbps, pc.MaxConcurrentFlows, pc.AllowDTN)
}
