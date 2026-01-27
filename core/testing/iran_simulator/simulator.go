package iran_simulator

import (
	"math/rand"
	"net"
	"sync"
	"time"
)

// CensorshipMode represents different Iranian censorship patterns
type CensorshipMode int

const (
	ModeOpen CensorshipMode = iota
	ModeSNIFiltering
	ModeDNSPoisoning
	Mode16KBCurtain
	ModeProtocolWhitelist
	ModePartialReachability
	ModeProbabilistic
	ModeFullBlackout
)

// Simulator provides deterministic Iranian censorship simulation
type Simulator struct {
	mode      CensorshipMode
	rng       *rand.Rand
	mu        sync.RWMutex
	bytesRead map[string]int64 // Track bytes per connection for 16KB curtain
}

// Config holds simulator configuration
type Config struct {
	Mode           CensorshipMode
	Seed           int64 // Deterministic RNG seed
	BlockedASNs    []int // ASNs to block (partial reachability)
	SuccessRate    float64 // Probabilistic blocking (0.0-1.0)
	CurtainSize    int // 16KB curtain threshold
	RSTimeoutMin   time.Duration // Min delay before RST (15ms)
	RSTimeoutMax   time.Duration // Max delay before RST (60ms)
}

// NewSimulator creates a new deterministic censorship simulator
func NewSimulator(cfg Config) *Simulator {
	if cfg.Seed == 0 {
		cfg.Seed = 42 // Default deterministic seed
	}
	if cfg.CurtainSize == 0 {
		cfg.CurtainSize = 16384 // 16KB default
	}
	if cfg.RSTimeoutMin == 0 {
		cfg.RSTimeoutMin = 15 * time.Millisecond
	}
	if cfg.RSTimeoutMax == 0 {
		cfg.RSTimeoutMax = 60 * time.Millisecond
	}

	return &Simulator{
		mode:      cfg.Mode,
		rng:       rand.New(rand.NewSource(cfg.Seed)),
		bytesRead: make(map[string]int64),
	}
}

// ShouldBlock determines if a connection should be blocked
// Returns (shouldBlock bool, reason string)
func (s *Simulator) ShouldBlock(remoteAddr string, sni string) (bool, string) {
	s.mu.RLock()
	mode := s.mode
	s.mu.RUnlock()

	switch mode {
	case ModeOpen:
		return false, ""

	case ModeSNIFiltering:
		// Block based on SNI inspection
		if sni != "" {
			// Simulate Iran's SNI filtering patterns
			// Block specific domains or patterns
			return true, "SNI filtered"
		}
		return false, ""

	case ModeDNSPoisoning:
		// DNS poisoning returns 10.10.34.0/24
		// Handled at DNS resolution layer, not connection
		return false, ""

	case Mode16KBCurtain:
		// Handled by ShouldStall method
		return false, ""

	case ModeProtocolWhitelist:
		// Block non-HTTPS protocols
		// In real scenario, port 443 is allowed, others blocked
		return false, ""

	case ModePartialReachability:
		// Deterministic ASN-based blocking
		// Use last octet of IP as pseudo-ASN for testing
		host, _, err := net.SplitHostPort(remoteAddr)
		if err == nil {
			ip := net.ParseIP(host)
			if ip != nil && ip.To4() != nil {
				lastOctet := int(ip.To4()[3])
				// Block if last octet is even (50% blocked)
				if lastOctet%2 == 0 {
					return true, "ASN blocked"
				}
			}
		}
		return false, ""

	case ModeProbabilistic:
		// Deterministic probabilistic blocking
		threshold := s.rng.Float64()
		if threshold > 0.33 { // 67% blocked (33% success)
			return true, "probabilistic block"
		}
		return false, ""

	case ModeFullBlackout:
		return true, "full blackout"

	default:
		return false, ""
	}
}

// ShouldStall determines if a connection should stall (16KB curtain)
// connID uniquely identifies the connection
// bytesRead is cumulative for this connection
func (s *Simulator) ShouldStall(connID string, bytesRead int64) bool {
	s.mu.RLock()
	mode := s.mode
	s.mu.RUnlock()

	if mode != Mode16KBCurtain {
		return false
	}

	// 16KB curtain: stall after 16384-16500 bytes
	// Add small jitter for realism
	s.mu.Lock()
	s.bytesRead[connID] = bytesRead
	s.mu.Unlock()

	curtainThreshold := int64(16384 + s.rng.Intn(117)) // 16384-16500
	return bytesRead >= curtainThreshold
}

// GetRSTDelay returns delay before sending TCP RST (for SNI filtering)
func (s *Simulator) GetRSTDelay() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Deterministic delay between 15-60ms
	minMs := int64(15)
	maxMs := int64(60)
	delayMs := minMs + s.rng.Int63n(maxMs-minMs+1)
	return time.Duration(delayMs) * time.Millisecond
}

// SetMode changes the censorship mode (for simulation scenarios)
func (s *Simulator) SetMode(mode CensorshipMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
}

// GetMode returns current censorship mode
func (s *Simulator) GetMode() CensorshipMode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mode
}

// Reset clears connection tracking (for test isolation)
func (s *Simulator) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bytesRead = make(map[string]int64)
}

// PoisonedDNSIP returns the IP returned by DNS poisoning
func PoisonedDNSIP() string {
	return "10.10.34.35" // Typical Iran DNS poisoning range
}

// IsDatacenterASN checks if an IP belongs to datacenter ASN (for exit selection tests)
func IsDatacenterASN(ip string) bool {
	parsedIP := net.ParseIP(ip)
	if parsedIP == nil || parsedIP.To4() == nil {
		return false
	}
	// For testing: IPs ending in 0-99 are datacenter, 100-255 are residential
	lastOctet := int(parsedIP.To4()[3])
	return lastOctet < 100
}
