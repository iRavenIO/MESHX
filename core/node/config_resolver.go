package node

import (
	"fmt"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"go.uber.org/zap"
)

// ConfigResolver applies precedence rules to determine effective configuration
// Precedence Order: Platform > AdminPolicy > ClientConfig
//
// Resolution Philosophy:
// 1. Platform capabilities define HARD limits (cannot be exceeded)
// 2. AdminPolicy provides signed constraints (operator guidance)
// 3. ClientConfig provides user preferences (can only restrict further)
//
// Users can make things more conservative, never less
type ConfigResolver struct {
	platform     Platform
	capabilities PlatformCapabilities
	logger       *zap.Logger
}

// NewConfigResolver creates a new configuration resolver
func NewConfigResolver(platform Platform, logger *zap.Logger) *ConfigResolver {
	return &ConfigResolver{
		platform:     platform,
		capabilities: GetPlatformCapabilities(platform),
		logger:       logger,
	}
}

// ResolveConfig applies precedence rules to determine effective configuration
// Returns ResolvedConfig that the node will use at runtime
//
// Parameters:
//   - adminPolicy: Optional admin-signed policy (can be nil)
//   - clientConfig: User preferences (should never be nil, use defaults if needed)
//
// Returns: ResolvedConfig with effective settings and debug information
func (cr *ConfigResolver) ResolveConfig(adminPolicy *controlplane.AdminPolicy, clientConfig *ClientConfig) (*ResolvedConfig, error) {
	if clientConfig == nil {
		clientConfig = NewDefaultClientConfig()
	}

	resolved := &ResolvedConfig{}

	// Step 1: Resolve role (Platform > Admin > User)
	role, reason := cr.resolveRole(adminPolicy, clientConfig)
	resolved.ActiveRole = role
	resolved.ReasonForRole = reason

	// Step 2: Resolve bandwidth limits (min of Platform, Admin, User)
	bw, cappedBy := cr.resolveBandwidth(adminPolicy, clientConfig)
	resolved.MaxBandwidthMbps = bw
	resolved.BandwidthCappedBy = cappedBy

	// Step 3: Resolve concurrency limits (min of Platform, Admin, User)
	flows, flowsCappedBy := cr.resolveFlows(adminPolicy, clientConfig)
	resolved.MaxConcurrentFlows = flows
	resolved.FlowsCappedBy = flowsCappedBy

	// Step 4: Resolve object size (platform-defined)
	resolved.MaxObjectSizeKB = cr.capabilities.MaxObjectSizeKB

	// Step 5: Resolve exit preferences (merge admin + user)
	resolved.PreferredExitRegions = cr.resolvePreferredRegions(adminPolicy, clientConfig)
	resolved.AvoidedExitRegions = cr.resolveAvoidedRegions(adminPolicy, clientConfig)
	resolved.AllowInternalExits = cr.resolveInternalExits(adminPolicy, clientConfig)

	// Step 6: Resolve behavioral settings
	resolved.AllowDTN = cr.resolveDTN(clientConfig)
	resolved.ConservativeMode = clientConfig.ConservativeMode
	resolved.AggressiveRampUp = clientConfig.AggressiveRampUp

	cr.logger.Info("Config resolved",
		zap.String("platform", cr.platform.String()),
		zap.String("role", string(resolved.ActiveRole)),
		zap.String("reason", resolved.ReasonForRole),
		zap.Int("bandwidth_mbps", resolved.MaxBandwidthMbps),
		zap.String("bw_capped_by", resolved.BandwidthCappedBy),
		zap.Int("max_flows", resolved.MaxConcurrentFlows))

	return resolved, nil
}

// resolveRole determines the effective role
// Precedence: Platform > AdminPolicy > UserConfig
func (cr *ConfigResolver) resolveRole(adminPolicy *controlplane.AdminPolicy, clientConfig *ClientConfig) (NodeRole, string) {
	// Start with platform default role
	role := cr.capabilities.DefaultRole

	// Check if user wants to enable relay/exit
	// (Only matters if platform allows it)
	if clientConfig.EnableRelay && cr.capabilities.SupportsRole(NodeRoleRelay) {
		// User wants relay, check if allowed
		if cr.capabilities.RequiresAdminForRelay {
			// Requires admin policy authorization
			if adminPolicy != nil && adminPolicy.IsActive() && adminPolicy.IsRoleAllowed("relay") {
				role = NodeRoleRelay
				return role, "user enabled relay with admin authorization"
			}
			return NodeRoleClient, "relay requires admin policy authorization"
		}
		// Platform allows relay without admin (rare)
		role = NodeRoleRelay
		return role, "user enabled relay (platform permits)"
	}

	if clientConfig.EnableExit && cr.capabilities.SupportsRole(NodeRoleExit) {
		// User wants exit, check if allowed
		if cr.capabilities.RequiresAdminForExit {
			// Requires admin policy authorization
			if adminPolicy != nil && adminPolicy.IsActive() && adminPolicy.IsRoleAllowed("exit") {
				role = NodeRoleExit
				return role, "user enabled exit with admin authorization"
			}
			return NodeRoleClient, "exit requires admin policy authorization"
		}
		// Platform allows exit without admin (rare)
		role = NodeRoleExit
		return role, "user enabled exit (platform permits)"
	}

	// Default: CLIENT role
	return NodeRoleClient, "default client role"
}

// resolveBandwidth determines effective bandwidth cap
// Returns minimum of: Platform cap, Admin cap, User preference
func (cr *ConfigResolver) resolveBandwidth(adminPolicy *controlplane.AdminPolicy, clientConfig *ClientConfig) (int, string) {
	// Start with platform hard cap
	platformCap := cr.capabilities.MaxBandwidthMbps
	if platformCap == 0 {
		platformCap = 1000000 // Effectively unlimited (1 Tbps)
	}

	minBW := platformCap
	cappedBy := "platform"

	// Apply admin policy cap (if present and active)
	if adminPolicy != nil && adminPolicy.IsActive() && adminPolicy.HasBandwidthLimit() {
		adminCap := *adminPolicy.MaxBandwidthMbps
		if adminCap < minBW {
			minBW = adminCap
			cappedBy = "admin"
		}
	}

	// Apply user preference cap (if present)
	if clientConfig.PreferredBandwidthMbps != nil {
		userCap := *clientConfig.PreferredBandwidthMbps
		if userCap < minBW {
			minBW = userCap
			cappedBy = "user"
		}
	}

	return minBW, cappedBy
}

// resolveFlows determines effective concurrency cap
// Returns minimum of: Platform cap, Admin cap, User preference
func (cr *ConfigResolver) resolveFlows(adminPolicy *controlplane.AdminPolicy, clientConfig *ClientConfig) (int, string) {
	// Start with platform hard cap
	platformCap := cr.capabilities.MaxConcurrentFlows

	minFlows := platformCap
	cappedBy := "platform"

	// Apply admin policy cap (if present and active)
	if adminPolicy != nil && adminPolicy.IsActive() && adminPolicy.HasFlowLimit() {
		adminCap := *adminPolicy.MaxConcurrentFlows
		if adminCap < minFlows {
			minFlows = adminCap
			cappedBy = "admin"
		}
	}

	// Apply user preference cap (if present)
	if clientConfig.PreferredMaxFlows != nil {
		userCap := *clientConfig.PreferredMaxFlows
		if userCap < minFlows {
			minFlows = userCap
			cappedBy = "user"
		}
	}

	return minFlows, cappedBy
}

// resolvePreferredRegions merges admin and user preferred exit regions
// Admin preferences have higher priority, user preferences are additive
func (cr *ConfigResolver) resolvePreferredRegions(adminPolicy *controlplane.AdminPolicy, clientConfig *ClientConfig) []string {
	regions := make(map[string]bool)

	// Add admin preferred regions (higher priority)
	if adminPolicy != nil && adminPolicy.IsActive() {
		for _, region := range adminPolicy.PreferredExitRegions {
			regions[region] = true
		}
	}

	// Add user preferred regions (if not conflicting)
	for _, region := range clientConfig.PreferredExitRegions {
		regions[region] = true
	}

	// Convert to slice
	result := make([]string, 0, len(regions))
	for region := range regions {
		result = append(result, region)
	}

	return result
}

// resolveAvoidedRegions merges admin and user avoided exit regions
// If either admin or user wants to avoid a region, it's avoided
func (cr *ConfigResolver) resolveAvoidedRegions(adminPolicy *controlplane.AdminPolicy, clientConfig *ClientConfig) []string {
	regions := make(map[string]bool)

	// Add admin avoided regions
	if adminPolicy != nil && adminPolicy.IsActive() {
		for _, region := range adminPolicy.AvoidExitRegions {
			regions[region] = true
		}
	}

	// Add user avoided regions
	for _, region := range clientConfig.AvoidedExitRegions {
		regions[region] = true
	}

	// Convert to slice
	result := make([]string, 0, len(regions))
	for region := range regions {
		result = append(result, region)
	}

	return result
}

// resolveInternalExits determines if internal exits are allowed
// Admin policy takes precedence, then user preference
// Default: false (do not use internal exits)
func (cr *ConfigResolver) resolveInternalExits(adminPolicy *controlplane.AdminPolicy, clientConfig *ClientConfig) bool {
	// If admin policy explicitly disallows, honor it
	if adminPolicy != nil && adminPolicy.IsActive() {
		return adminPolicy.AllowInternalExits
	}

	// Otherwise use user preference
	return clientConfig.AllowInternalExits
}

// resolveDTN determines if DTN is enabled
// Platform capability + user preference
func (cr *ConfigResolver) resolveDTN(clientConfig *ClientConfig) bool {
	// Platform must support DTN
	if !cr.capabilities.AllowDTN {
		return false
	}

	// User can disable DTN if they want
	return clientConfig.EnableDTN
}

// ValidateClientConfig checks if user config makes sense
// Returns error if user is trying to do something impossible
func (cr *ConfigResolver) ValidateClientConfig(clientConfig *ClientConfig) error {
	// Check if user is trying to enable roles not allowed by platform
	if clientConfig.EnableRelay && !cr.capabilities.SupportsRole(NodeRoleRelay) {
		return fmt.Errorf("platform %s does not support relay role", cr.platform.String())
	}

	if clientConfig.EnableExit && !cr.capabilities.SupportsRole(NodeRoleExit) {
		return fmt.Errorf("platform %s does not support exit role", cr.platform.String())
	}

	// Check if user bandwidth preference exceeds platform cap
	if clientConfig.PreferredBandwidthMbps != nil {
		platformCap := cr.capabilities.MaxBandwidthMbps
		if platformCap > 0 && *clientConfig.PreferredBandwidthMbps > platformCap {
			return fmt.Errorf("preferred bandwidth %d Mbps exceeds platform cap %d Mbps",
				*clientConfig.PreferredBandwidthMbps, platformCap)
		}
	}

	// Check if user flow preference exceeds platform cap
	if clientConfig.PreferredMaxFlows != nil {
		platformCap := cr.capabilities.MaxConcurrentFlows
		if *clientConfig.PreferredMaxFlows > platformCap {
			return fmt.Errorf("preferred flows %d exceeds platform cap %d",
				*clientConfig.PreferredMaxFlows, platformCap)
		}
	}

	return nil
}
