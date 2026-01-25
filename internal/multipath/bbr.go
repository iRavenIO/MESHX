package multipath

import (
	"math"
	"sync"
	"time"
)

const (
	// BBR gain cycle values
	BBRHighGain     = 2.89 // 2/ln(2)
	BBRDrainGain    = 1.0 / BBRHighGain
	BBRProbeRTTGain = 0.75

	// BBR cycle length
	BBRGainCycleLen = 8

	// Probe RTT parameters
	ProbeRTTInterval  = 10 * time.Second
	ProbeRTTDuration  = 200 * time.Millisecond
	ProbeRTTCwnd      = 4 // Minimum cwnd during ProbeRTT

	// Initial values
	InitialCwnd       = 10
	InitialPacingRate = 1000000.0 // 1 MB/s
)

// BBRMode represents BBR state machine modes
type BBRMode int

const (
	BBRStartup BBRMode = iota
	BBRDrain
	BBRProbeBW
	BBRProbeRTT
)

// BBRState implements BBR-like congestion control
type BBRState struct {
	mu sync.RWMutex

	// Core BBR state
	mode          BBRMode
	btlBw         float64       // Bottleneck bandwidth (bytes/sec)
	rtProp        time.Duration // Round-trip propagation time
	pacingRate    float64       // Current pacing rate (bytes/sec)
	cwnd          float64       // Congestion window (chunks)

	// Bandwidth estimation
	deliveryRate  float64       // Recent delivery rate
	delivered     uint64        // Total chunks delivered
	deliveredTime time.Time     // Time of last delivery

	// RTT tracking
	minRTT        time.Duration
	minRTTStamp   time.Time

	// Gain cycling
	cycleIndex    int
	cycleStamp    time.Time

	// ProbeRTT
	probeRTTStamp     time.Time
	probeRTTDoneStamp time.Time
	probeRTTRoundDone bool

	// Pacing
	nextSendTime time.Time
}

var gainCycle = []float64{1.25, 0.75, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0}

// NewBBRState creates a new BBR state
func NewBBRState() *BBRState {
	return &BBRState{
		mode:         BBRStartup,
		btlBw:        InitialPacingRate,
		rtProp:       time.Second,
		pacingRate:   InitialPacingRate,
		cwnd:         InitialCwnd,
		deliveryRate: InitialPacingRate,
		minRTT:       time.Second,
		minRTTStamp:  time.Now(),
		cycleIndex:   0,
		cycleStamp:   time.Now(),
	}
}

// OnAck processes an acknowledgment
func (bbr *BBRState) OnAck(delivered uint64, rtt time.Duration, now time.Time) {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	// Update delivery rate
	if !bbr.deliveredTime.IsZero() {
		elapsed := now.Sub(bbr.deliveredTime)
		if elapsed > 0 {
			deltaDelivered := delivered - bbr.delivered
			bbr.deliveryRate = float64(deltaDelivered) / elapsed.Seconds()

			// Update BtlBw estimate
			if bbr.deliveryRate > bbr.btlBw {
				bbr.btlBw = bbr.deliveryRate
			}
		}
	}

	bbr.delivered = delivered
	bbr.deliveredTime = now

	// Update RTprop (min RTT)
	if rtt > 0 && (rtt < bbr.minRTT || bbr.minRTT == 0) {
		bbr.minRTT = rtt
		bbr.minRTTStamp = now
	}

	bbr.rtProp = bbr.minRTT

	// State machine
	bbr.updateStateMachine(now)

	// Update pacing rate and cwnd
	bbr.updatePacingRate()
	bbr.updateCwnd()
}

// updateStateMachine updates the BBR state machine
func (bbr *BBRState) updateStateMachine(now time.Time) {
	switch bbr.mode {
	case BBRStartup:
		// Exit startup when BtlBw stops growing
		// Simplified: transition to Drain after fixed time
		if now.Sub(bbr.deliveredTime) > 2*time.Second {
			bbr.mode = BBRDrain
		}

	case BBRDrain:
		// Drain queue, then enter ProbeBW
		if bbr.cwnd <= float64(ProbeRTTCwnd)*2 {
			bbr.mode = BBRProbeBW
			bbr.cycleStamp = now
		}

	case BBRProbeBW:
		// Cycle through gain values
		if now.Sub(bbr.cycleStamp) >= bbr.rtProp {
			bbr.cycleIndex = (bbr.cycleIndex + 1) % BBRGainCycleLen
			bbr.cycleStamp = now
		}

		// Check if ProbeRTT is due
		if now.Sub(bbr.minRTTStamp) >= ProbeRTTInterval {
			bbr.mode = BBRProbeRTT
			bbr.probeRTTStamp = now
		}

	case BBRProbeRTT:
		// Probe RTT by reducing cwnd
		if now.Sub(bbr.probeRTTStamp) >= ProbeRTTDuration {
			bbr.mode = BBRProbeBW
			bbr.cycleStamp = now
		}
	}
}

// updatePacingRate updates the pacing rate
func (bbr *BBRState) updatePacingRate() {
	gain := bbr.getPacingGain()
	bbr.pacingRate = gain * bbr.btlBw
}

// updateCwnd updates the congestion window
func (bbr *BBRState) updateCwnd() {
	if bbr.mode == BBRProbeRTT {
		bbr.cwnd = float64(ProbeRTTCwnd)
		return
	}

	gain := bbr.getCwndGain()

	// Target cwnd = BtlBw * RTprop * gain
	bdp := bbr.btlBw * bbr.rtProp.Seconds()
	target := gain * bdp

	// Limit cwnd growth
	if bbr.cwnd < target {
		bbr.cwnd = math.Min(bbr.cwnd+1, target)
	} else if bbr.cwnd > target {
		bbr.cwnd = math.Max(bbr.cwnd-1, float64(ProbeRTTCwnd))
	}
}

// getPacingGain returns the current pacing gain
func (bbr *BBRState) getPacingGain() float64 {
	switch bbr.mode {
	case BBRStartup:
		return BBRHighGain
	case BBRDrain:
		return BBRDrainGain
	case BBRProbeBW:
		return gainCycle[bbr.cycleIndex]
	case BBRProbeRTT:
		return 1.0
	default:
		return 1.0
	}
}

// getCwndGain returns the current cwnd gain
func (bbr *BBRState) getCwndGain() float64 {
	switch bbr.mode {
	case BBRStartup:
		return BBRHighGain
	case BBRDrain:
		return BBRHighGain
	case BBRProbeBW:
		return 2.0
	case BBRProbeRTT:
		return 1.0
	default:
		return 2.0
	}
}

// GetPacingRate returns the current pacing rate
func (bbr *BBRState) GetPacingRate() float64 {
	bbr.mu.RLock()
	defer bbr.mu.RUnlock()
	return bbr.pacingRate
}

// GetCwnd returns the current congestion window
func (bbr *BBRState) GetCwnd() float64 {
	bbr.mu.RLock()
	defer bbr.mu.RUnlock()
	return bbr.cwnd
}

// GetBtlBw returns the bottleneck bandwidth estimate
func (bbr *BBRState) GetBtlBw() float64 {
	bbr.mu.RLock()
	defer bbr.mu.RUnlock()
	return bbr.btlBw
}

// GetRTProp returns the minimum RTT
func (bbr *BBRState) GetRTProp() time.Duration {
	bbr.mu.RLock()
	defer bbr.mu.RUnlock()
	return bbr.rtProp
}

// GetMode returns the current BBR mode
func (bbr *BBRState) GetMode() BBRMode {
	bbr.mu.RLock()
	defer bbr.mu.RUnlock()
	return bbr.mode
}

// CanSend checks if a chunk can be sent based on pacing
func (bbr *BBRState) CanSend(now time.Time, chunkSize int) bool {
	bbr.mu.RLock()
	defer bbr.mu.RUnlock()

	return now.After(bbr.nextSendTime)
}

// OnSend updates state when a chunk is sent
func (bbr *BBRState) OnSend(now time.Time, chunkSize int) {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	// Calculate next send time based on pacing rate
	if bbr.pacingRate > 0 {
		delay := time.Duration(float64(chunkSize) / bbr.pacingRate * float64(time.Second))
		bbr.nextSendTime = now.Add(delay)
	}
}

// ProbeRTT forces a ProbeRTT phase
func (bbr *BBRState) ProbeRTT(now time.Time) {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	if bbr.mode != BBRProbeRTT {
		bbr.mode = BBRProbeRTT
		bbr.probeRTTStamp = now
		bbr.cwnd = float64(ProbeRTTCwnd)
	}
}

// Reset resets BBR state
func (bbr *BBRState) Reset() {
	bbr.mu.Lock()
	defer bbr.mu.Unlock()

	bbr.mode = BBRStartup
	bbr.btlBw = InitialPacingRate
	bbr.rtProp = time.Second
	bbr.pacingRate = InitialPacingRate
	bbr.cwnd = InitialCwnd
	bbr.minRTT = time.Second
	bbr.cycleIndex = 0
}
