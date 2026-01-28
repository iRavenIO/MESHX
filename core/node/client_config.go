package node

// ClientConfig represents user-level preferences and settings
// These are soft preferences that guide behavior but cannot override:
// 1. Platform capabilities (hard limits)
// 2. AdminPolicy (operator-signed constraints)
//
// Philosophy: "User intent is a preference, not a command"
//
// User settings can:
// - Reduce bandwidth below caps
// - Disable roles they don't want
// - Express exit region preferences
// - Set conservative limits
//
// User settings CANNOT:
// - Enable roles not allowed by platform
// - Exceed bandwidth caps
// - Override admin policy
// - Break survivability
type ClientConfig struct {
	// Role preferences (user can disable, not enable beyond platform/admin)
	EnableRelay bool // User wants to act as relay (subject to platform + admin)
	EnableExit  bool // User wants to act as exit (subject to platform + admin)

	// Resource preferences (user can lower, not raise above platform/admin caps)
	PreferredBandwidthMbps   *int // User's preferred bandwidth cap (nil = use default)
	PreferredMaxFlows        *int // User's preferred concurrency cap (nil = use default)

	// Exit selection preferences (soft hints, fail-open if unsatisfiable)
	PreferredExitRegions []string // ISO country codes (e.g., "DE", "NL")
	AvoidedExitRegions   []string // ISO country codes to avoid if possible
	AllowInternalExits   bool     // Allow exits inside censored region (e.g., IR)

	// Behavioral preferences
	AggressiveRampUp bool // Ramp up throughput faster (more fingerprintable)
	ConservativeMode bool // Prioritize stealth over performance

	// DTN preferences
	EnableDTN           bool // Use DTN store-and-forward
	MaxDTNQueueSizeMB   int  // Max DTN queue size
}

// NewDefaultClientConfig returns default client configuration
// Conservative defaults: CLIENT only, moderate performance, stealth-first
func NewDefaultClientConfig() *ClientConfig {
	return &ClientConfig{
		// Roles: disabled by default (user must explicitly opt in)
		EnableRelay: false,
		EnableExit:  false,

		// Resources: nil = use defaults from platform/admin
		PreferredBandwidthMbps: nil,
		PreferredMaxFlows:      nil,

		// Exit preferences: empty = no preference
		PreferredExitRegions: []string{},
		AvoidedExitRegions:   []string{},
		AllowInternalExits:   false, // Default: avoid internal exits

		// Behavior: conservative by default
		AggressiveRampUp: false,
		ConservativeMode: true, // Stealth over speed

		// DTN: enabled by default (survivability)
		EnableDTN:         true,
		MaxDTNQueueSizeMB: 10, // 10 MB default queue
	}
}

// ResolvedConfig represents the final configuration after applying precedence rules
// This is what the node actually uses at runtime
//
// Resolution Order: Platform > AdminPolicy > ClientConfig
//
// Platform capabilities are hard limits (cannot be exceeded)
// AdminPolicy provides signed constraints and recommendations
// ClientConfig provides user preferences (can only restrict, not expand)
type ResolvedConfig struct {
	// Effective role (after applying all constraints)
	ActiveRole NodeRole

	// Effective resource limits
	MaxBandwidthMbps   int
	MaxConcurrentFlows int
	MaxObjectSizeKB    int

	// Exit selection preferences (merged from admin + user)
	PreferredExitRegions []string
	AvoidedExitRegions   []string
	AllowInternalExits   bool

	// Behavioral settings
	AllowDTN         bool
	ConservativeMode bool
	AggressiveRampUp bool

	// Debug information (why this config was chosen)
	ReasonForRole      string // Why this role was selected
	BandwidthCappedBy  string // What limited bandwidth ("platform", "admin", "user")
	FlowsCappedBy      string // What limited flows
}

// String returns human-readable config summary
func (rc *ResolvedConfig) String() string {
	return "ResolvedConfig{role=" + string(rc.ActiveRole) +
		", bw=" + string(rune(rc.MaxBandwidthMbps)) + "Mbps" +
		", flows=" + string(rune(rc.MaxConcurrentFlows)) +
		", dtn=" + string(rune(boolToInt(rc.AllowDTN))) + "}"
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
