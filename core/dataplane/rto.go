package dataplane

import (
	"math"
	"sync"
	"time"
)

// RTOEstimator implements RFC 6298 RTO estimation
type RTOEstimator struct {
	SRTT   time.Duration // Smoothed Round-Trip Time
	RTTVAR time.Duration // Round-Trip Time Variation
	RTO    time.Duration // Retransmission Timeout

	MinRTO time.Duration // Minimum RTO (default 200ms)
	MaxRTO time.Duration // Maximum RTO (default 3s)

	Alpha float64 // SRTT smoothing factor (1/8)
	Beta  float64 // RTTVAR smoothing factor (1/4)

	mu sync.Mutex
}

// NewRTOEstimator creates a new RTO estimator with RFC 6298 defaults
func NewRTOEstimator() *RTOEstimator {
	return &RTOEstimator{
		SRTT:   0,
		RTTVAR: 0,
		RTO:    1 * time.Second, // Initial RTO
		MinRTO: 200 * time.Millisecond,
		MaxRTO: 3 * time.Second,
		Alpha:  0.125, // 1/8
		Beta:   0.25,  // 1/4
	}
}

// NewRTOEstimatorWithConfig creates a new RTO estimator with custom config
func NewRTOEstimatorWithConfig(minRTO, maxRTO time.Duration) *RTOEstimator {
	return &RTOEstimator{
		SRTT:   0,
		RTTVAR: 0,
		RTO:    1 * time.Second,
		MinRTO: minRTO,
		MaxRTO: maxRTO,
		Alpha:  0.125,
		Beta:   0.25,
	}
}

// Update updates the RTO based on a new RTT measurement
// Implements RFC 6298:
//
//	On the first RTT measurement R:
//	  SRTT = R
//	  RTTVAR = R/2
//	  RTO = SRTT + max(G, K*RTTVAR)  where K = 4
//
//	On subsequent RTT measurements:
//	  RTTVAR = (1-beta)*RTTVAR + beta*|SRTT - R|
//	  SRTT = (1-alpha)*SRTT + alpha*R
//	  RTO = SRTT + max(G, K*RTTVAR)  where K = 4
func (r *RTOEstimator) Update(rtt time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.SRTT == 0 {
		// First measurement
		r.SRTT = rtt
		r.RTTVAR = rtt / 2
	} else {
		// RFC 6298 formula
		// RTTVAR = (1-beta)*RTTVAR + beta*|SRTT - R|
		rttDiff := r.SRTT - rtt
		if rttDiff < 0 {
			rttDiff = -rttDiff
		}
		r.RTTVAR = time.Duration((1-r.Beta)*float64(r.RTTVAR) + r.Beta*float64(rttDiff))

		// SRTT = (1-alpha)*SRTT + alpha*R
		r.SRTT = time.Duration((1-r.Alpha)*float64(r.SRTT) + r.Alpha*float64(rtt))
	}

	// RTO = SRTT + max(G, 4*RTTVAR)
	// G (clock granularity) is typically small, so we use 4*RTTVAR
	r.RTO = r.SRTT + 4*r.RTTVAR

	// Clamp to [MinRTO, MaxRTO]
	if r.RTO < r.MinRTO {
		r.RTO = r.MinRTO
	}
	if r.RTO > r.MaxRTO {
		r.RTO = r.MaxRTO
	}
}

// Get returns the current RTO value
func (r *RTOEstimator) Get() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.RTO
}

// GetSRTT returns the current smoothed RTT
func (r *RTOEstimator) GetSRTT() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.SRTT
}

// GetRTTVAR returns the current RTT variation
func (r *RTOEstimator) GetRTTVAR() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.RTTVAR
}

// Reset resets the RTO estimator to initial state
func (r *RTOEstimator) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.SRTT = 0
	r.RTTVAR = 0
	r.RTO = 1 * time.Second
}

// BackoffRTO applies exponential backoff to RTO (used after timeout)
// RTO = min(RTO * 2, MaxRTO)
func (r *RTOEstimator) BackoffRTO() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.RTO = r.RTO * 2
	if r.RTO > r.MaxRTO {
		r.RTO = r.MaxRTO
	}
}

// SetMinRTO sets the minimum RTO value
func (r *RTOEstimator) SetMinRTO(minRTO time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.MinRTO = minRTO

	// Re-clamp current RTO
	if r.RTO < r.MinRTO {
		r.RTO = r.MinRTO
	}
}

// SetMaxRTO sets the maximum RTO value
func (r *RTOEstimator) SetMaxRTO(maxRTO time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.MaxRTO = maxRTO

	// Re-clamp current RTO
	if r.RTO > r.MaxRTO {
		r.RTO = r.MaxRTO
	}
}

// GetStats returns current RTO statistics
type RTOStats struct {
	SRTT   time.Duration
	RTTVAR time.Duration
	RTO    time.Duration
	MinRTO time.Duration
	MaxRTO time.Duration
}

// GetStats returns current statistics
func (r *RTOEstimator) GetStats() RTOStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	return RTOStats{
		SRTT:   r.SRTT,
		RTTVAR: r.RTTVAR,
		RTO:    r.RTO,
		MinRTO: r.MinRTO,
		MaxRTO: r.MaxRTO,
	}
}

// abs returns absolute value of duration
func abs(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// MaxFilter tracks maximum value over a time window (for BBR)
func NewMaxFilter(windowRTTs int) *MaxFilter {
	return &MaxFilter{
		Value:  0,
		Window: time.Duration(windowRTTs) * time.Second, // Approximate
	}
}

// Update updates the max filter
func (mf *MaxFilter) Update(value float64, now time.Time) {
	mf.mu.Lock()
	defer mf.mu.Unlock()

	// If expired, reset
	if now.After(mf.Expiry) {
		mf.Value = value
		mf.Expiry = now.Add(mf.Window)
		return
	}

	// Track max
	if value > mf.Value {
		mf.Value = value
		mf.Expiry = now.Add(mf.Window)
	}
}

// Get returns current max value
func (mf *MaxFilter) Get() float64 {
	mf.mu.Lock()
	defer mf.mu.Unlock()

	return mf.Value
}

// MinFilter tracks minimum value over a time window (for BBR RTprop)
func NewMinFilter(window time.Duration) *MinFilter {
	return &MinFilter{
		Value:  time.Duration(math.MaxInt64),
		Window: window,
	}
}

// Update updates the min filter
func (mf *MinFilter) Update(value time.Duration, now time.Time) {
	mf.mu.Lock()
	defer mf.mu.Unlock()

	// If expired, reset
	if now.After(mf.Expiry) {
		mf.Value = value
		mf.Expiry = now.Add(mf.Window)
		return
	}

	// Track min
	if value < mf.Value {
		mf.Value = value
		mf.Expiry = now.Add(mf.Window)
	}
}

// Get returns current min value
func (mf *MinFilter) Get() time.Duration {
	mf.mu.Lock()
	defer mf.mu.Unlock()

	return mf.Value
}

// IsExpired returns true if the filter window has expired
func (mf *MinFilter) IsExpired(now time.Time) bool {
	mf.mu.Lock()
	defer mf.mu.Unlock()

	return now.After(mf.Expiry)
}
