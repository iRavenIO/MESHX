package common

import (
	"time"
)

// NodeRole defines the role of a node in the network
type NodeRole string

const (
	RoleClient NodeRole = "client"
	RoleRelay  NodeRole = "relay"
	RoleExit   NodeRole = "exit"
)

// Config holds the configuration for a MESHX node
type Config struct {
	// Node identity
	IdentityKeyPath string   `mapstructure:"identity_key_path"`
	NodeRole        NodeRole `mapstructure:"node_role"`

	// Network settings
	ListenAddr string   `mapstructure:"listen_addr"`
	PublicAddr string   `mapstructure:"public_addr"`
	BootstrapSeeds []string `mapstructure:"bootstrap_seeds"`

	// Gossip settings
	GossipFanout      int           `mapstructure:"gossip_fanout"`
	GossipInterval    time.Duration `mapstructure:"gossip_interval"`
	P0BurstDuration   time.Duration `mapstructure:"p0_burst_duration"`
	AntiEntropyInterval time.Duration `mapstructure:"anti_entropy_interval"`

	// Membership settings
	TargetDegree      int           `mapstructure:"target_degree"`
	MaxDegree         int           `mapstructure:"max_degree"`
	PingInterval      time.Duration `mapstructure:"ping_interval"`
	PingTimeout       time.Duration `mapstructure:"ping_timeout"`
	SuspicionTimeout  time.Duration `mapstructure:"suspicion_timeout"`

	// Control plane settings
	AdminPublicKey    string        `mapstructure:"admin_public_key"`
	UpdatesDir        string        `mapstructure:"updates_dir"`
	FreshnessTTL      time.Duration `mapstructure:"freshness_ttl"`
	StalenessTTL      time.Duration `mapstructure:"staleness_ttl"`
	RetentionWindow   uint64        `mapstructure:"retention_window"`

	// Data plane settings
	MaxFlows          int           `mapstructure:"max_flows"`
	ChunkSize         int           `mapstructure:"chunk_size"`
	DefaultTTL        uint8         `mapstructure:"default_ttl"`
	RecvWindowChunks  int           `mapstructure:"recv_window_chunks"`

	// Multipath settings
	PathDiscoveryDepth   int           `mapstructure:"path_discovery_depth"`
	PathDiscoveryFanout  int           `mapstructure:"path_discovery_fanout"`
	PathCacheSize        int           `mapstructure:"path_cache_size"`
	PathProbeInterval    time.Duration `mapstructure:"path_probe_interval"`

	// Metrics
	MetricsAddr       string `mapstructure:"metrics_addr"`
	MetricsEnabled    bool   `mapstructure:"metrics_enabled"`

	// Logging
	LogLevel          string `mapstructure:"log_level"`
	LogFormat         string `mapstructure:"log_format"`
}

// DefaultConfig returns a configuration with sensible defaults
func DefaultConfig() *Config {
	return &Config{
		IdentityKeyPath: "identity.key",
		NodeRole:        RoleRelay,
		ListenAddr:      "0.0.0.0:9000",
		PublicAddr:      "",
		BootstrapSeeds:  []string{},

		GossipFanout:      5,
		GossipInterval:    1 * time.Second,
		P0BurstDuration:   30 * time.Second,
		AntiEntropyInterval: 30 * time.Second,

		TargetDegree:     8,
		MaxDegree:        16,
		PingInterval:     5 * time.Second,
		PingTimeout:      2 * time.Second,
		SuspicionTimeout: 10 * time.Second,

		AdminPublicKey:  "",
		UpdatesDir:      "updates",
		FreshnessTTL:    24 * time.Hour,
		StalenessTTL:    72 * time.Hour,
		RetentionWindow: 10000,

		MaxFlows:         1000,
		ChunkSize:        1280,
		DefaultTTL:       64,
		RecvWindowChunks: 256,

		PathDiscoveryDepth:  4,
		PathDiscoveryFanout: 8,
		PathCacheSize:       100,
		PathProbeInterval:   60 * time.Second,

		MetricsAddr:    ":9090",
		MetricsEnabled: true,

		LogLevel:  "info",
		LogFormat: "json",
	}
}
