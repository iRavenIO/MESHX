package cc

import (
	"sync"
	"time"
)

// BBRState represents BBR congestion control state machine
type BBRState struct {
	// Filters
	BtlBw  *MaxFilter // Max delivery rate over 10 RTTs (bytes/sec)
	RTprop *MinFilter // Min RTT over 10s

	// State
	Mode       BBRMode
	PacingRate float64 // bytes/sec
	CwndBytes  uint32  // Current congestion window (bytes)
	Inflight   uint32  // Currently inflight chunks

	// Pacing gain cycle for PROBE_BW
	PacingGainCycle []float64
	CycleIndex      int

	// ProbeRTT
	LastProbeRTT     time.Time
	ProbeRTTInterval time.Duration // 10s default
	ProbeRTTMinCwnd  uint32        // 4 chunks default

	// Startup detection
	StartupRounds       int // Rounds without BW increase
	LastBtlBw           float64
	BwPlateauThreshold  float64 // 1.25 = 25% increase required

	mu sync.Mutex
}

// BBRMode represents BBR state machine modes
type BBRMode int

const (
	BBRModeStartup  BBRMode = iota // High-gain startup
	BBRModeDrain                   // Drain excess queue
	BBRModeProbeBW                 // Probe bandwidth with gain cycle
	BBRModeProbeRTT                // Probe min RTT
)

// String returns string representation of BBRMode
func (bm BBRMode) String() string {
	switch bm {
	case BBRModeStartup:
		return "Startup"
	case BBRModeDrain:
		return "Drain"
	case BBRModeProbeBW:
		return "ProbeBW"
	case BBRModeProbeRTT:
		return "ProbeRTT"
	default:
		return "Unknown"
	}
}

// NewBBRState creates a new BBR state instance
func NewBBRState() *BBRState {
	return &BBRState{
		BtlBw:               NewMaxFilter(10),                                     // 10 RTT window
		RTprop:              NewMinFilter(10 * time.Second),                      // 10s window
		Mode:                BBRModeStartup,
		PacingGainCycle:     []float64{1.25, 0.75, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0}, // 8-phase cycle
		CycleIndex:          0,
		CwndBytes:           14000, // 10 chunks * 1400 bytes (initial cwnd)
		ProbeRTTInterval:    10 * time.Second,
		ProbeRTTMinCwnd:     5600, // 4 chunks * 1400 bytes
		LastProbeRTT:        time.Now(),
		BwPlateauThreshold:  1.25,
		StartupRounds:       0,
		LastBtlBw:           0,
	}
}

// OnAck processes an ACK and updates BBR state
func (bbr *BBRState) OnAck(delivered uint32, rtt time.Duration, now time.Time) {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	// Update filters
	deliveryRate := float64(delivered) / rtt.Seconds()
	bbr.BtlBw.Update(deliveryRate, now)
	bbr.RTprop.Update(rtt, now)

	// Update inflight (decrease on ACK)
	if bbr.Inflight > 0 {
		bbr.Inflight--
	}

	// State machine transitions
	switch bbr.Mode {
	case BBRModeStartup:
		bbr.handleStartup()
	case BBRModeDrain:
		bbr.handleDrain()
	case BBRModeProbeBW:
		bbr.handleProbeBW()
	case BBRModeProbeRTT:
		bbr.handleProbeRTT(now)
	}

	// Check if we should enter ProbeRTT
	if bbr.Mode != BBRModeProbeRTT && now.Sub(bbr.LastProbeRTT) >= bbr.ProbeRTTInterval {
		bbr.enterProbeRTT(now)
	}

	// Update pacing rate and cwnd
	bbr.updatePacingRate()
	bbr.updateCwnd()
}

// handleStartup implements STARTUP mode logic
func (bbr *BBRState) handleStartup() {
	// Check for bandwidth plateau (no significant increase for 3 rounds)
	currentBtlBw := bbr.BtlBw.Value
	if currentBtlBw > bbr.LastBtlBw*bbr.BwPlateauThreshold {
		// Bandwidth still increasing, reset counter
		bbr.StartupRounds = 0
		bbr.LastBtlBw = currentBtlBw
	} else {
		bbr.StartupRounds++
	}

	// Exit STARTUP after 3 rounds without significant increase
	if bbr.StartupRounds >= 3 {
		bbr.Mode = BBRModeDrain
	}
}

// handleDrain implements DRAIN mode logic
func (bbr *BBRState) handleDrain() {
	// Exit DRAIN when inflight <= BDP
	bdp := bbr.computeBDP()
	if bbr.Inflight <= bdp {
		bbr.Mode = BBRModeProbeBW
		bbr.CycleIndex = 0 // Start cycle at first phase
	}
}

// handleProbeBW implements PROBE_BW mode logic
func (bbr *BBRState) handleProbeBW() {
	// Advance through pacing gain cycle
	// (Cycle advancement happens on RTT boundary, simplified here per ACK batch)
	// In real implementation, track RTT count to advance cycle properly
}

// handleProbeRTT implements PROBE_RTT mode logic
func (bbr *BBRState) handleProbeRTT(now time.Time) {
	// ProbeRTT lasts for ~200ms with minimal cwnd
	probeRTTDuration := 200 * time.Millisecond
	if now.Sub(bbr.LastProbeRTT) >= probeRTTDuration {
		// Exit ProbeRTT, return to previous mode (typically ProbeBW)
		bbr.Mode = BBRModeProbeBW
		bbr.CycleIndex = 0
	}
}

// enterProbeRTT transitions to PROBE_RTT mode
func (bbr *BBRState) enterProbeRTT(now time.Time) {
	bbr.Mode = BBRModeProbeRTT
	bbr.LastProbeRTT = now
	bbr.CwndBytes = bbr.ProbeRTTMinCwnd
}

// updatePacingRate computes pacing rate based on current mode
func (bbr *BBRState) updatePacingRate() {
	var gain float64

	switch bbr.Mode {
	case BBRModeStartup:
		gain = 2.0 // High gain for fast startup
	case BBRModeDrain:
		gain = 0.7 // Drain excess queue
	case BBRModeProbeBW:
		// Use gain cycle
		gain = bbr.PacingGainCycle[bbr.CycleIndex]
	case BBRModeProbeRTT:
		gain = 1.0 // Neutral gain
	}

	bbr.PacingRate = gain * bbr.BtlBw.Value
}

// updateCwnd computes cwnd based on BDP and current mode
func (bbr *BBRState) updateCwnd() {
	var cwndGain float64

	switch bbr.Mode {
	case BBRModeStartup:
		cwndGain = 2.0 // High cwnd for startup
	case BBRModeDrain:
		cwndGain = 2.0 // Maintain high cwnd while draining
	case BBRModeProbeBW:
		cwndGain = 2.0 // Allow some buffering
	case BBRModeProbeRTT:
		// Use minimal cwnd (already set in enterProbeRTT)
		return
	}

	bdp := bbr.computeBDP()
	bbr.CwndBytes = uint32(cwndGain * float64(bdp))

	// Min cwnd = 4 chunks = 5600 bytes
	if bbr.CwndBytes < 5600 {
		bbr.CwndBytes = 5600
	}
}

// computeBDP computes bandwidth-delay product
func (bbr *BBRState) computeBDP() uint32 {
	if bbr.RTprop.Value == 0 || bbr.BtlBw.Value == 0 {
		return 14000 // Default: 10 chunks
	}

	bdpBytes := bbr.BtlBw.Value * bbr.RTprop.Value.Seconds()
	return uint32(bdpBytes)
}

// OnSend updates inflight count when sending a chunk
func (bbr *BBRState) OnSend() {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	bbr.Inflight++
}

// OnLoss handles loss events (simplified: reduce cwnd)
func (bbr *BBRState) OnLoss() {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	// Simple multiplicative decrease (not full BBR loss recovery)
	bbr.CwndBytes = uint32(float64(bbr.CwndBytes) * 0.7)
	if bbr.CwndBytes < 5600 {
		bbr.CwndBytes = 5600
	}
}

// CanSend returns true if another chunk can be sent (cwnd check)
func (bbr *BBRState) CanSend() bool {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	inflightBytes := bbr.Inflight * 1400 // Assume 1400 bytes per chunk
	return inflightBytes < bbr.CwndBytes
}

// GetPacingRate returns current pacing rate (bytes/sec)
func (bbr *BBRState) GetPacingRate() float64 {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	return bbr.PacingRate
}

// GetMode returns current BBR mode
func (bbr *BBRState) GetMode() BBRMode {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	return bbr.Mode
}

// GetCwnd returns current congestion window (bytes)
func (bbr *BBRState) GetCwnd() uint32 {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	return bbr.CwndBytes
}

// GetInflight returns current inflight count
func (bbr *BBRState) GetInflight() uint32 {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	return bbr.Inflight
}

// MaxFilter tracks maximum value over a sliding window
type MaxFilter struct {
	Value     float64
	WindowRTT int // Window size in RTT units
	Samples   []filterSample
	mu        sync.Mutex
}

// MinFilter tracks minimum value over a sliding time window
type MinFilter struct {
	Value     time.Duration
	Window    time.Duration
	Samples   []filterSampleTime
	mu        sync.Mutex
}

type filterSample struct {
	Value     float64
	Timestamp time.Time
}

type filterSampleTime struct {
	Value     time.Duration
	Timestamp time.Time
}

// NewMaxFilter creates a new max filter
func NewMaxFilter(windowRTT int) *MaxFilter {
	return &MaxFilter{
		WindowRTT: windowRTT,
		Samples:   make([]filterSample, 0, windowRTT+1),
	}
}

// NewMinFilter creates a new min filter
func NewMinFilter(window time.Duration) *MinFilter {
	return &MinFilter{
		Window:  window,
		Samples: make([]filterSampleTime, 0, 100),
	}
}

// Update adds a sample and updates the max value
func (mf *MaxFilter) Update(value float64, now time.Time) {
	mf.mu.Lock()
	defer mf.mu.Unlock()

	// Add new sample
	mf.Samples = append(mf.Samples, filterSample{Value: value, Timestamp: now})

	// Keep only recent samples (simple: keep last N samples)
	if len(mf.Samples) > mf.WindowRTT*2 {
		mf.Samples = mf.Samples[len(mf.Samples)-mf.WindowRTT:]
	}

	// Find max
	mf.Value = 0
	for _, s := range mf.Samples {
		if s.Value > mf.Value {
			mf.Value = s.Value
		}
	}
}

// Update adds a sample and updates the min value
func (mf *MinFilter) Update(value time.Duration, now time.Time) {
	mf.mu.Lock()
	defer mf.mu.Unlock()

	// Remove expired samples
	cutoff := now.Add(-mf.Window)
	validSamples := make([]filterSampleTime, 0, len(mf.Samples))
	for _, s := range mf.Samples {
		if s.Timestamp.After(cutoff) {
			validSamples = append(validSamples, s)
		}
	}
	mf.Samples = validSamples

	// Add new sample
	mf.Samples = append(mf.Samples, filterSampleTime{Value: value, Timestamp: now})

	// Find min
	if len(mf.Samples) > 0 {
		mf.Value = mf.Samples[0].Value
		for _, s := range mf.Samples {
			if s.Value < mf.Value {
				mf.Value = s.Value
			}
		}
	}
}
