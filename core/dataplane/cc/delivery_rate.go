package cc

import (
	"sync"
	"time"
)

// DeliveryRateEstimator tracks delivery rate using sliding window
type DeliveryRateEstimator struct {
	// Tracking
	bytesDelivered   uint64
	deliveryStartTime time.Time

	// Delivery rate (bytes/sec)
	rate       float64
	rateEWMA   float64 // Smoothed rate
	ewmaAlpha  float64 // 0.2 default

	// Sample window
	windowDuration time.Duration // 1 RTT or 100ms, whichever is larger

	mu sync.Mutex
}

// NewDeliveryRateEstimator creates a new delivery rate estimator
func NewDeliveryRateEstimator() *DeliveryRateEstimator {
	return &DeliveryRateEstimator{
		deliveryStartTime: time.Now(),
		windowDuration:    100 * time.Millisecond,
		ewmaAlpha:         0.2,
	}
}

// OnAck updates delivery rate estimate when ACK received
func (dre *DeliveryRateEstimator) OnAck(bytesAcked uint32, now time.Time) float64 {
	dre.mu.Lock()
	defer dre.mu.Unlock()

	dre.bytesDelivered += uint64(bytesAcked)

	// Compute delivery rate over current window
	elapsed := now.Sub(dre.deliveryStartTime)
	if elapsed >= dre.windowDuration {
		// Compute rate
		currentRate := float64(dre.bytesDelivered) / elapsed.Seconds()

		// Update EWMA
		if dre.rateEWMA == 0 {
			dre.rateEWMA = currentRate
		} else {
			dre.rateEWMA = (1-dre.ewmaAlpha)*dre.rateEWMA + dre.ewmaAlpha*currentRate
		}

		dre.rate = currentRate

		// Reset window
		dre.bytesDelivered = 0
		dre.deliveryStartTime = now
	}

	return dre.rateEWMA
}

// GetRate returns current delivery rate estimate (bytes/sec)
func (dre *DeliveryRateEstimator) GetRate() float64 {
	dre.mu.Lock()
	defer dre.mu.Unlock()

	return dre.rateEWMA
}

// GetRateEWMA returns smoothed delivery rate (bytes/sec)
func (dre *DeliveryRateEstimator) GetRateEWMA() float64 {
	dre.mu.Lock()
	defer dre.mu.Unlock()

	return dre.rateEWMA
}

// SetWindowDuration updates the sample window duration
func (dre *DeliveryRateEstimator) SetWindowDuration(d time.Duration) {
	dre.mu.Lock()
	defer dre.mu.Unlock()

	dre.windowDuration = d
}

// Reset resets the estimator state
func (dre *DeliveryRateEstimator) Reset() {
	dre.mu.Lock()
	defer dre.mu.Unlock()

	dre.bytesDelivered = 0
	dre.deliveryStartTime = time.Now()
	dre.rate = 0
	dre.rateEWMA = 0
}
