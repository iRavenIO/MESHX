package multipath

import (
	"math"
	"sync"
	"time"
)

// CoupledCC implements coupled congestion control across multiple paths
// Based on the MPTCP coupled congestion control algorithm
type CoupledCC struct {
	mu sync.RWMutex

	// Per-path BBR states
	pathStates map[PathID]*BBRState

	// Coupled parameters
	alpha         float64 // Aggression parameter
	totalCwnd     float64 // Sum of all path cwnds
	totalBandwidth float64 // Sum of all path bandwidths
}

// NewCoupledCC creates a new coupled congestion controller
func NewCoupledCC() *CoupledCC {
	return &CoupledCC{
		pathStates: make(map[PathID]*BBRState),
		alpha:      1.0,
	}
}

// RegisterPath registers a path with its BBR state
func (cc *CoupledCC) RegisterPath(pathID PathID, bbr *BBRState) {
	cc.mu.Lock()
	defer cc.mu.Unlock()

	cc.pathStates[pathID] = bbr
	cc.updateCoupledParameters()
}

// RemovePath removes a path
func (cc *CoupledCC) RemovePath(pathID PathID) {
	cc.mu.Lock()
	defer cc.mu.Unlock()

	delete(cc.pathStates, pathID)
	cc.updateCoupledParameters()
}

// OnAck processes an acknowledgment on a specific path
func (cc *CoupledCC) OnAck(pathID PathID, delivered uint64, rtt time.Duration, now time.Time) {
	cc.mu.Lock()
	bbr, exists := cc.pathStates[pathID]
	cc.mu.Unlock()

	if !exists {
		return
	}

	// Update path-specific BBR
	bbr.OnAck(delivered, rtt, now)

	// Update coupled parameters
	cc.mu.Lock()
	cc.updateCoupledParameters()
	cc.applyCoupledControl(pathID)
	cc.mu.Unlock()
}

// updateCoupledParameters recalculates coupled parameters
func (cc *CoupledCC) updateCoupledParameters() {
	cc.totalCwnd = 0
	cc.totalBandwidth = 0

	for _, bbr := range cc.pathStates {
		cc.totalCwnd += bbr.GetCwnd()
		cc.totalBandwidth += bbr.GetBtlBw()
	}

	// Calculate alpha (aggression parameter)
	// alpha = total_cwnd * max(cwnd_i/rtt_i^2) / (sum(cwnd_i/rtt_i))^2
	if len(cc.pathStates) > 0 {
		cc.alpha = cc.calculateAlpha()
	}
}

// calculateAlpha computes the MPTCP alpha parameter
func (cc *CoupledCC) calculateAlpha() float64 {
	if len(cc.pathStates) == 0 {
		return 1.0
	}

	maxTerm := 0.0
	sumTerm := 0.0

	for _, bbr := range cc.pathStates {
		cwnd := bbr.GetCwnd()
		rtt := bbr.GetRTProp().Seconds()
		if rtt == 0 {
			rtt = 0.001
		}

		rtt2 := rtt * rtt
		term := cwnd / rtt2

		if term > maxTerm {
			maxTerm = term
		}

		sumTerm += cwnd / rtt
	}

	if sumTerm == 0 {
		return 1.0
	}

	alpha := cc.totalCwnd * maxTerm / (sumTerm * sumTerm)

	// Bound alpha
	if alpha < 0.1 {
		alpha = 0.1
	}
	if alpha > 10.0 {
		alpha = 10.0
	}

	return alpha
}

// applyCoupledControl applies coupled control to a path's cwnd
func (cc *CoupledCC) applyCoupledControl(pathID PathID) {
	bbr, exists := cc.pathStates[pathID]
	if !exists {
		return
	}

	// Get current cwnd
	currentCwnd := bbr.GetCwnd()

	// Apply coupled adjustment
	// For MPTCP: increase by min(alpha/total_cwnd, 1/cwnd)
	// Simplified: scale by alpha factor
	adjustment := cc.alpha * 0.1

	newCwnd := currentCwnd + adjustment

	// Ensure minimum
	if newCwnd < float64(ProbeRTTCwnd) {
		newCwnd = float64(ProbeRTTCwnd)
	}

	// Update BBR cwnd (direct access for coupling)
	bbr.mu.Lock()
	bbr.cwnd = newCwnd
	bbr.mu.Unlock()
}

// GetPathCwnd returns the cwnd for a specific path
func (cc *CoupledCC) GetPathCwnd(pathID PathID) float64 {
	cc.mu.RLock()
	defer cc.mu.RUnlock()

	bbr, exists := cc.pathStates[pathID]
	if !exists {
		return 0
	}

	return bbr.GetCwnd()
}

// GetTotalCwnd returns the total cwnd across all paths
func (cc *CoupledCC) GetTotalCwnd() float64 {
	cc.mu.RLock()
	defer cc.mu.RUnlock()
	return cc.totalCwnd
}

// GetAlpha returns the current alpha value
func (cc *CoupledCC) GetAlpha() float64 {
	cc.mu.RLock()
	defer cc.mu.RUnlock()
	return cc.alpha
}

// BalancePaths redistributes traffic based on path quality
func (cc *CoupledCC) BalancePaths() map[PathID]float64 {
	cc.mu.RLock()
	defer cc.mu.RUnlock()

	weights := make(map[PathID]float64)

	if cc.totalBandwidth == 0 {
		// Equal distribution
		equalWeight := 1.0 / float64(len(cc.pathStates))
		for pathID := range cc.pathStates {
			weights[pathID] = equalWeight
		}
		return weights
	}

	// Weight by bandwidth
	for pathID, bbr := range cc.pathStates {
		bw := bbr.GetBtlBw()
		weights[pathID] = bw / cc.totalBandwidth
	}

	return weights
}

// GetPathMetrics returns metrics for all paths
func (cc *CoupledCC) GetPathMetrics() map[PathID]*PathCCMetrics {
	cc.mu.RLock()
	defer cc.mu.RUnlock()

	metrics := make(map[PathID]*PathCCMetrics)

	for pathID, bbr := range cc.pathStates {
		metrics[pathID] = &PathCCMetrics{
			Cwnd:       bbr.GetCwnd(),
			BtlBw:      bbr.GetBtlBw(),
			RTprop:     bbr.GetRTProp(),
			PacingRate: bbr.GetPacingRate(),
			Mode:       bbr.GetMode(),
		}
	}

	return metrics
}

// PathCCMetrics contains congestion control metrics for a path
type PathCCMetrics struct {
	Cwnd       float64
	BtlBw      float64
	RTprop     time.Duration
	PacingRate float64
	Mode       BBRMode
}

// ShouldUsePath determines if a path should be used based on its quality
func (cc *CoupledCC) ShouldUsePath(pathID PathID) bool {
	cc.mu.RLock()
	defer cc.mu.RUnlock()

	bbr, exists := cc.pathStates[pathID]
	if !exists {
		return false
	}

	// Use path if:
	// 1. Has positive bandwidth estimate
	// 2. Has reasonable RTT
	// 3. Not in ProbeRTT mode (optional)

	bw := bbr.GetBtlBw()
	rtt := bbr.GetRTProp()

	if bw <= 0 {
		return false
	}

	if rtt > 5*time.Second {
		return false
	}

	return true
}

// GetBestPath returns the path with highest throughput
func (cc *CoupledCC) GetBestPath() (PathID, bool) {
	cc.mu.RLock()
	defer cc.mu.RUnlock()

	var bestPath PathID
	bestThroughput := 0.0

	for pathID, bbr := range cc.pathStates {
		rtt := bbr.GetRTProp().Seconds()
		if rtt == 0 {
			rtt = 0.001
		}

		throughput := bbr.GetBtlBw() / rtt

		if throughput > bestThroughput {
			bestThroughput = throughput
			bestPath = pathID
		}
	}

	if bestThroughput == 0 {
		return PathID{}, false
	}

	return bestPath, true
}

// AdaptToLoss reduces cwnd on all paths in response to loss
func (cc *CoupledCC) AdaptToLoss(pathID PathID, lossRate float64) {
	cc.mu.Lock()
	defer cc.mu.Unlock()

	bbr, exists := cc.pathStates[pathID]
	if !exists {
		return
	}

	// Reduce cwnd based on loss rate
	reduction := math.Max(0.5, 1.0-lossRate)

	bbr.mu.Lock()
	bbr.cwnd *= reduction
	if bbr.cwnd < float64(ProbeRTTCwnd) {
		bbr.cwnd = float64(ProbeRTTCwnd)
	}
	bbr.mu.Unlock()

	cc.updateCoupledParameters()
}
