package dataplane

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewRTOEstimator(t *testing.T) {
	rto := NewRTOEstimator()

	require.NotNil(t, rto)
	assert.Equal(t, time.Duration(0), rto.SRTT)
	assert.Equal(t, time.Duration(0), rto.RTTVAR)
	assert.Equal(t, 1*time.Second, rto.RTO)
	assert.Equal(t, 200*time.Millisecond, rto.MinRTO)
	assert.Equal(t, 3*time.Second, rto.MaxRTO)
	assert.Equal(t, 0.125, rto.Alpha)
	assert.Equal(t, 0.25, rto.Beta)
}

func TestNewRTOEstimatorWithConfig(t *testing.T) {
	rto := NewRTOEstimatorWithConfig(100*time.Millisecond, 5*time.Second)

	assert.Equal(t, 100*time.Millisecond, rto.MinRTO)
	assert.Equal(t, 5*time.Second, rto.MaxRTO)
}

func TestRTOEstimator_Update_FirstMeasurement(t *testing.T) {
	rto := NewRTOEstimator()

	// First RTT measurement
	rto.Update(100 * time.Millisecond)

	// RFC 6298: SRTT = R, RTTVAR = R/2
	assert.Equal(t, 100*time.Millisecond, rto.GetSRTT())
	assert.Equal(t, 50*time.Millisecond, rto.GetRTTVAR())

	// RTO = SRTT + 4*RTTVAR = 100 + 4*50 = 300ms
	expectedRTO := 300 * time.Millisecond
	assert.Equal(t, expectedRTO, rto.Get())
}

func TestRTOEstimator_Update_SubsequentMeasurements(t *testing.T) {
	rto := NewRTOEstimator()

	// First measurement
	rto.Update(100 * time.Millisecond)

	// Second measurement (higher RTT)
	rto.Update(200 * time.Millisecond)

	// SRTT should increase (EWMA)
	assert.Greater(t, rto.GetSRTT(), 100*time.Millisecond)
	assert.Less(t, rto.GetSRTT(), 200*time.Millisecond)

	// RTTVAR should increase (due to variance)
	assert.Greater(t, rto.GetRTTVAR(), 50*time.Millisecond)
}

func TestRTOEstimator_Update_RFC6298_Correctness(t *testing.T) {
	rto := NewRTOEstimator()

	// First measurement: 100ms
	rto.Update(100 * time.Millisecond)

	// Expected: SRTT = 100ms, RTTVAR = 50ms, RTO = 100 + 4*50 = 300ms
	assert.Equal(t, 100*time.Millisecond, rto.GetSRTT())
	assert.Equal(t, 50*time.Millisecond, rto.GetRTTVAR())
	assert.Equal(t, 300*time.Millisecond, rto.Get())

	// Second measurement: 200ms
	rto.Update(200 * time.Millisecond)

	// RTTVAR = (1-0.25)*50 + 0.25*|100-200| = 37.5 + 25 = 62.5ms
	// SRTT = (1-0.125)*100 + 0.125*200 = 87.5 + 25 = 112.5ms
	// RTO = 112.5 + 4*62.5 = 362.5ms

	assert.InDelta(t, 112.5, float64(rto.GetSRTT().Microseconds())/1000, 0.1)
	assert.InDelta(t, 62.5, float64(rto.GetRTTVAR().Microseconds())/1000, 0.1)
	assert.InDelta(t, 362.5, float64(rto.Get().Microseconds())/1000, 1.0)
}

func TestRTOEstimator_Clamp_MinRTO(t *testing.T) {
	rto := NewRTOEstimator()

	// Very small RTT (5ms)
	rto.Update(5 * time.Millisecond)

	// RTO should be clamped to MinRTO (200ms)
	assert.Equal(t, 200*time.Millisecond, rto.Get())
}

func TestRTOEstimator_Clamp_MaxRTO(t *testing.T) {
	rto := NewRTOEstimator()

	// Very large RTT (10s)
	rto.Update(10 * time.Second)

	// RTO should be clamped to MaxRTO (3s)
	assert.Equal(t, 3*time.Second, rto.Get())
}

func TestRTOEstimator_BackoffRTO(t *testing.T) {
	rto := NewRTOEstimator()
	rto.Update(100 * time.Millisecond)

	initialRTO := rto.Get()

	// Apply backoff
	rto.BackoffRTO()

	// RTO should double
	assert.Equal(t, initialRTO*2, rto.Get())

	// Apply backoff again
	rto.BackoffRTO()

	// RTO should double again
	assert.Equal(t, initialRTO*4, rto.Get())
}

func TestRTOEstimator_BackoffRTO_MaxClamp(t *testing.T) {
	rto := NewRTOEstimator()

	// Set RTO to 2s
	rto.mu.Lock()
	rto.RTO = 2 * time.Second
	rto.mu.Unlock()

	// Backoff (would be 4s, but clamped to 3s)
	rto.BackoffRTO()

	assert.Equal(t, 3*time.Second, rto.Get())

	// Backoff again (stays at 3s)
	rto.BackoffRTO()
	assert.Equal(t, 3*time.Second, rto.Get())
}

func TestRTOEstimator_Reset(t *testing.T) {
	rto := NewRTOEstimator()

	// Update with measurements
	rto.Update(100 * time.Millisecond)
	rto.Update(200 * time.Millisecond)

	// Reset
	rto.Reset()

	assert.Equal(t, time.Duration(0), rto.GetSRTT())
	assert.Equal(t, time.Duration(0), rto.GetRTTVAR())
	assert.Equal(t, 1*time.Second, rto.Get())
}

func TestRTOEstimator_SetMinRTO(t *testing.T) {
	rto := NewRTOEstimator()

	// Set new minimum
	rto.SetMinRTO(500 * time.Millisecond)

	assert.Equal(t, 500*time.Millisecond, rto.MinRTO)

	// RTO below new minimum should be clamped
	rto.Update(10 * time.Millisecond)
	assert.Equal(t, 500*time.Millisecond, rto.Get())
}

func TestRTOEstimator_SetMaxRTO(t *testing.T) {
	rto := NewRTOEstimator()

	// Set new maximum
	rto.SetMaxRTO(2 * time.Second)

	assert.Equal(t, 2*time.Second, rto.MaxRTO)

	// RTO above new maximum should be clamped
	rto.Update(5 * time.Second)
	assert.Equal(t, 2*time.Second, rto.Get())
}

func TestRTOEstimator_GetStats(t *testing.T) {
	rto := NewRTOEstimator()
	rto.Update(100 * time.Millisecond)

	stats := rto.GetStats()

	assert.Equal(t, rto.GetSRTT(), stats.SRTT)
	assert.Equal(t, rto.GetRTTVAR(), stats.RTTVAR)
	assert.Equal(t, rto.Get(), stats.RTO)
	assert.Equal(t, 200*time.Millisecond, stats.MinRTO)
	assert.Equal(t, 3*time.Second, stats.MaxRTO)
}

func TestRTOEstimator_ConcurrentAccess(t *testing.T) {
	rto := NewRTOEstimator()

	done := make(chan bool, 10)

	// Concurrent updates
	for i := 0; i < 10; i++ {
		go func(i int) {
			rto.Update(time.Duration(100+i*10) * time.Millisecond)
			_ = rto.Get()
			_ = rto.GetSRTT()
			_ = rto.GetRTTVAR()
			done <- true
		}(i)
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	// Should complete without race conditions
	assert.NotEqual(t, time.Duration(0), rto.GetSRTT())
}

func TestMaxFilter(t *testing.T) {
	mf := NewMaxFilter(10)

	now := time.Now()

	// First update
	mf.Update(100, now)
	assert.Equal(t, 100.0, mf.Get())

	// Higher value
	mf.Update(200, now.Add(1*time.Second))
	assert.Equal(t, 200.0, mf.Get())

	// Lower value (doesn't update max)
	mf.Update(150, now.Add(2*time.Second))
	assert.Equal(t, 200.0, mf.Get())

	// Expired window
	mf.Update(120, now.Add(20*time.Second))
	assert.Equal(t, 120.0, mf.Get())
}

func TestMinFilter(t *testing.T) {
	mf := NewMinFilter(10 * time.Second)

	now := time.Now()

	// First update
	mf.Update(100*time.Millisecond, now)
	assert.Equal(t, 100*time.Millisecond, mf.Get())

	// Lower value
	mf.Update(50*time.Millisecond, now.Add(1*time.Second))
	assert.Equal(t, 50*time.Millisecond, mf.Get())

	// Higher value (doesn't update min)
	mf.Update(80*time.Millisecond, now.Add(2*time.Second))
	assert.Equal(t, 50*time.Millisecond, mf.Get())

	// Expired window
	mf.Update(120*time.Millisecond, now.Add(15*time.Second))
	assert.Equal(t, 120*time.Millisecond, mf.Get())
}

func TestMinFilter_IsExpired(t *testing.T) {
	mf := NewMinFilter(10 * time.Second)

	now := time.Now()
	mf.Update(100*time.Millisecond, now)

	// Not expired
	assert.False(t, mf.IsExpired(now.Add(5*time.Second)))

	// Expired
	assert.True(t, mf.IsExpired(now.Add(15*time.Second)))
}

func TestAbsFunction(t *testing.T) {
	assert.Equal(t, 100*time.Millisecond, abs(100*time.Millisecond))
	assert.Equal(t, 100*time.Millisecond, abs(-100*time.Millisecond))
	assert.Equal(t, time.Duration(0), abs(0))
}
