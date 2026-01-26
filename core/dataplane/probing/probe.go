package probing

import (
	"sync"
	"time"
)

// ProbePacket represents a lightweight probe for path health monitoring
type ProbePacket struct {
	ProbeID   uint64
	FlowID    [16]byte
	PathID    uint32
	SentAt    time.Time
	Size      uint32 // Fixed 64 bytes
	Nonce     uint64
}

// ProbeAck represents acknowledgment of a probe
type ProbeAck struct {
	ProbeID   uint64
	FlowID    [16]byte
	PathID    uint32
	ReceivedAt time.Time
}

// ProbeResult contains probe measurement results
type ProbeResult struct {
	ProbeID   uint64
	PathID    uint32
	RTT       time.Duration
	Success   bool
	Timestamp time.Time
}

// ProbeManager manages probe scheduling and budget enforcement
type ProbeManager struct {
	// Configuration
	globalBudget float64 // probes/sec (default: 10)
	perPathBudget float64 // probes/sec (default: 2)

	// Token buckets for rate limiting
	globalTokens float64
	pathTokens   map[uint32]float64 // per-path tokens

	// Inflight probes
	inflight map[uint64]*inflightProbe

	// Budget tracking
	lastRefill time.Time
	nextProbeID uint64

	mu sync.Mutex
}

type inflightProbe struct {
	probe *ProbePacket
	timeout time.Time
}

// NewProbeManager creates a new probe manager
func NewProbeManager() *ProbeManager {
	return &ProbeManager{
		globalBudget:  10.0, // 10 probes/sec global
		perPathBudget: 2.0,  // 2 probes/sec per path
		globalTokens:  10.0,
		pathTokens:    make(map[uint32]float64),
		inflight:      make(map[uint64]*inflightProbe),
		lastRefill:    time.Now(),
		nextProbeID:   1,
	}
}

// CanProbe checks if a probe can be sent (budget check)
func (pm *ProbeManager) CanProbe(pathID uint32) bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	// Refill tokens
	pm.refillTokens()

	// Check global budget
	if pm.globalTokens < 1.0 {
		return false
	}

	// Check per-path budget
	pathTokens, ok := pm.pathTokens[pathID]
	if !ok {
		pm.pathTokens[pathID] = pm.perPathBudget
		pathTokens = pm.perPathBudget
	}

	if pathTokens < 1.0 {
		return false
	}

	return true
}

// SendProbe creates and sends a probe packet
func (pm *ProbeManager) SendProbe(flowID [16]byte, pathID uint32, srtt time.Duration) (*ProbePacket, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	// Refill tokens
	pm.refillTokens()

	// Check budgets (should already be checked by CanProbe)
	if pm.globalTokens < 1.0 {
		return nil, ErrGlobalBudgetExceeded
	}

	// Initialize path tokens if not exists
	pathTokens, ok := pm.pathTokens[pathID]
	if !ok {
		pm.pathTokens[pathID] = pm.perPathBudget
		pathTokens = pm.perPathBudget
	}

	if pathTokens < 1.0 {
		return nil, ErrPerPathBudgetExceeded
	}

	// Consume tokens
	pm.globalTokens -= 1.0
	pm.pathTokens[pathID] -= 1.0

	// Create probe
	probeID := pm.nextProbeID
	pm.nextProbeID++

	probe := &ProbePacket{
		ProbeID: probeID,
		FlowID:  flowID,
		PathID:  pathID,
		SentAt:  time.Now(),
		Size:    64, // Fixed size
		Nonce:   uint64(time.Now().UnixNano()),
	}

	// Compute timeout: max(200ms, 2*srtt)
	timeout := 200 * time.Millisecond
	if srtt > 0 && 2*srtt > timeout {
		timeout = 2 * srtt
	}

	// Track inflight
	pm.inflight[probeID] = &inflightProbe{
		probe:   probe,
		timeout: time.Now().Add(timeout),
	}

	return probe, nil
}

// OnProbeAck processes a probe acknowledgment
func (pm *ProbeManager) OnProbeAck(ack *ProbeAck) *ProbeResult {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	// Find inflight probe
	inflight, ok := pm.inflight[ack.ProbeID]
	if !ok {
		// Late or duplicate ACK
		return nil
	}

	// Compute RTT
	rtt := ack.ReceivedAt.Sub(inflight.probe.SentAt)

	// Remove from inflight
	delete(pm.inflight, ack.ProbeID)

	return &ProbeResult{
		ProbeID:   ack.ProbeID,
		PathID:    inflight.probe.PathID,
		RTT:       rtt,
		Success:   true,
		Timestamp: ack.ReceivedAt,
	}
}

// CheckTimeouts checks for timed-out probes
func (pm *ProbeManager) CheckTimeouts(now time.Time) []*ProbeResult {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	var timeouts []*ProbeResult

	for probeID, inflight := range pm.inflight {
		if now.After(inflight.timeout) {
			// Probe timed out
			timeouts = append(timeouts, &ProbeResult{
				ProbeID:   probeID,
				PathID:    inflight.probe.PathID,
				RTT:       0,
				Success:   false,
				Timestamp: now,
			})

			delete(pm.inflight, probeID)
		}
	}

	return timeouts
}

// refillTokens refills token buckets based on elapsed time
func (pm *ProbeManager) refillTokens() {
	now := time.Now()
	elapsed := now.Sub(pm.lastRefill)
	if elapsed <= 0 {
		return
	}

	// Refill global tokens
	tokensToAdd := pm.globalBudget * elapsed.Seconds()
	pm.globalTokens += tokensToAdd
	if pm.globalTokens > pm.globalBudget*2 {
		pm.globalTokens = pm.globalBudget * 2 // Max 2 seconds worth
	}

	// Refill per-path tokens
	for pathID := range pm.pathTokens {
		pathTokensToAdd := pm.perPathBudget * elapsed.Seconds()
		pm.pathTokens[pathID] += pathTokensToAdd
		if pm.pathTokens[pathID] > pm.perPathBudget*2 {
			pm.pathTokens[pathID] = pm.perPathBudget * 2
		}
	}

	pm.lastRefill = now
}

// GetInflightCount returns number of inflight probes
func (pm *ProbeManager) GetInflightCount() int {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	return len(pm.inflight)
}

// SetGlobalBudget updates global probe budget
func (pm *ProbeManager) SetGlobalBudget(budget float64) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	pm.globalBudget = budget
}

// SetPerPathBudget updates per-path probe budget
func (pm *ProbeManager) SetPerPathBudget(budget float64) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	pm.perPathBudget = budget
}

// Errors
var (
	ErrGlobalBudgetExceeded  = &ProbeError{"global probe budget exceeded"}
	ErrPerPathBudgetExceeded = &ProbeError{"per-path probe budget exceeded"}
)

// ProbeError represents a probing error
type ProbeError struct {
	msg string
}

func (e *ProbeError) Error() string {
	return e.msg
}
