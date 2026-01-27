package normalizer

import "time"

// Config holds traffic normalization configuration
type Config struct {
	// Packet sizing
	PacketSizeMode     SizingMode
	SmallPacketMean    int     // Mean size for small packets (200-600 range)
	SmallPacketStdDev  int     // Standard deviation
	MediumPacketMean   int     // Mean size for medium packets (800-1400 range)
	MediumPacketStdDev int     // Standard deviation
	SmallPacketRatio   float64 // Probability of small vs medium (0.0-1.0)

	// Burst control
	MaxBurstSize      int           // Maximum bytes per burst
	MinBurstInterval  time.Duration // Minimum time between bursts
	BurstSizeVariance float64       // Variance in burst size (0.0-1.0)

	// Timing
	MinInterPacketDelay time.Duration // Minimum delay between packets
	MaxInterPacketDelay time.Duration // Maximum delay between packets
	IdleInsertionRate   float64       // Probability of idle gap (0.0-1.0)
	IdleMinDuration     time.Duration // Minimum idle duration
	IdleMaxDuration     time.Duration // Maximum idle duration

	// Backoff & silence
	EnableSilence          bool
	InitialBackoff         time.Duration
	MaxBackoff             time.Duration
	BackoffMultiplier      float64
	SilenceAfterRST        time.Duration
	SilenceAfterHandshake  time.Duration
	SilenceAfterCurtain    time.Duration
	SilenceJitter          float64 // Add randomness to silence (0.0-1.0)

	// Rate limiting (safety)
	MaxThroughput int // bytes/sec, 0 = unlimited
}

// SizingMode determines packet size strategy
type SizingMode int

const (
	SizingModeHTTPS SizingMode = iota // Mimic HTTPS traffic
	SizingModeWebRTC                  // Mimic WebRTC traffic
	SizingModeVariable                // Highly variable
)

// DefaultConfig returns safe default configuration
func DefaultConfig() Config {
	return Config{
		// Packet sizing: HTTPS-like
		PacketSizeMode:     SizingModeHTTPS,
		SmallPacketMean:    400,
		SmallPacketStdDev:  150,
		MediumPacketMean:   1000,
		MediumPacketStdDev: 200,
		SmallPacketRatio:   0.65, // 65% small, 35% medium

		// Burst control: Conservative
		MaxBurstSize:      64000, // 64KB bursts
		MinBurstInterval:  100 * time.Millisecond,
		BurstSizeVariance: 0.3, // ±30% variance

		// Timing: Human-like
		MinInterPacketDelay: 5 * time.Millisecond,
		MaxInterPacketDelay: 50 * time.Millisecond,
		IdleInsertionRate:   0.15, // 15% chance of idle gap
		IdleMinDuration:     200 * time.Millisecond,
		IdleMaxDuration:     2 * time.Second,

		// Backoff: Cautious
		EnableSilence:         true,
		InitialBackoff:        2 * time.Second,
		MaxBackoff:            5 * time.Minute,
		BackoffMultiplier:     2.0,
		SilenceAfterRST:       30 * time.Second,
		SilenceAfterHandshake: 2 * time.Minute,
		SilenceAfterCurtain:   5 * time.Minute,
		SilenceJitter:         0.25, // ±25% randomness

		// Rate limiting: None by default
		MaxThroughput: 0,
	}
}

// AggressiveConfig returns configuration for better conditions
func AggressiveConfig() Config {
	cfg := DefaultConfig()

	// Larger packets
	cfg.SmallPacketMean = 600
	cfg.MediumPacketMean = 1200
	cfg.SmallPacketRatio = 0.5 // 50/50 split

	// Larger bursts
	cfg.MaxBurstSize = 256000 // 256KB
	cfg.MinBurstInterval = 20 * time.Millisecond

	// Less idle
	cfg.IdleInsertionRate = 0.05 // 5% chance
	cfg.IdleMaxDuration = 500 * time.Millisecond

	// Shorter backoff
	cfg.InitialBackoff = 1 * time.Second
	cfg.SilenceAfterRST = 10 * time.Second
	cfg.SilenceAfterHandshake = 30 * time.Second

	return cfg
}

// ConservativeConfig returns configuration for hostile conditions
func ConservativeConfig() Config {
	cfg := DefaultConfig()

	// Smaller packets
	cfg.SmallPacketMean = 300
	cfg.MediumPacketMean = 800
	cfg.SmallPacketRatio = 0.75 // 75% small

	// Smaller bursts
	cfg.MaxBurstSize = 20000 // 20KB
	cfg.MinBurstInterval = 500 * time.Millisecond

	// More idle
	cfg.IdleInsertionRate = 0.25 // 25% chance
	cfg.IdleMinDuration = 500 * time.Millisecond
	cfg.IdleMaxDuration = 5 * time.Second

	// Longer backoff
	cfg.InitialBackoff = 5 * time.Second
	cfg.MaxBackoff = 10 * time.Minute
	cfg.SilenceAfterRST = 2 * time.Minute
	cfg.SilenceAfterHandshake = 10 * time.Minute
	cfg.SilenceAfterCurtain = 15 * time.Minute

	// Rate limit
	cfg.MaxThroughput = 50000 // 50KB/s

	return cfg
}

// StealthConfig returns configuration for extreme stealth
func StealthConfig() Config {
	cfg := ConservativeConfig()

	// Very small packets
	cfg.SmallPacketMean = 250
	cfg.SmallPacketStdDev = 100
	cfg.MediumPacketMean = 600
	cfg.SmallPacketRatio = 0.85 // 85% small

	// Very small bursts
	cfg.MaxBurstSize = 5000 // 5KB
	cfg.MinBurstInterval = 2 * time.Second

	// Maximum idle
	cfg.IdleInsertionRate = 0.35 // 35% chance
	cfg.IdleMaxDuration = 10 * time.Second

	// Maximum backoff
	cfg.InitialBackoff = 10 * time.Second
	cfg.MaxBackoff = 30 * time.Minute
	cfg.SilenceAfterRST = 5 * time.Minute
	cfg.SilenceAfterHandshake = 30 * time.Minute
	cfg.SilenceAfterCurtain = 60 * time.Minute

	// Strict rate limit
	cfg.MaxThroughput = 5000 // 5KB/s

	return cfg
}

// Validate checks if configuration is valid
func (c *Config) Validate() error {
	if c.SmallPacketMean < 100 || c.SmallPacketMean > 1500 {
		return ErrInvalidConfig
	}
	if c.MediumPacketMean < 100 || c.MediumPacketMean > 1500 {
		return ErrInvalidConfig
	}
	if c.SmallPacketRatio < 0 || c.SmallPacketRatio > 1 {
		return ErrInvalidConfig
	}
	if c.MaxBurstSize < 1000 {
		return ErrInvalidConfig
	}
	if c.MinBurstInterval < 0 {
		return ErrInvalidConfig
	}
	if c.BackoffMultiplier < 1.0 {
		return ErrInvalidConfig
	}
	return nil
}
