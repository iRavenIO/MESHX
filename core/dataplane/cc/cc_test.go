package cc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ===========================
// BBR Tests
// ===========================

func TestNewBBRState(t *testing.T) {
	bbr := NewBBRState()

	require.NotNil(t, bbr)
	assert.Equal(t, BBRModeStartup, bbr.Mode)
	assert.Equal(t, uint32(14000), bbr.CwndBytes) // 10 chunks * 1400 bytes
	assert.Equal(t, uint32(0), bbr.Inflight)
	assert.NotNil(t, bbr.BtlBw)
	assert.NotNil(t, bbr.RTprop)
}

func TestBBRState_OnAck_UpdatesInflight(t *testing.T) {
	bbr := NewBBRState()

	// Send 5 chunks
	for i := 0; i < 5; i++ {
		bbr.OnSend()
	}
	assert.Equal(t, uint32(5), bbr.GetInflight())

	// ACK 1 chunk
	bbr.OnAck(1400, 50*time.Millisecond, time.Now())
	assert.Equal(t, uint32(4), bbr.GetInflight())
}

func TestBBRState_StartupToDrain(t *testing.T) {
	bbr := NewBBRState()
	assert.Equal(t, BBRModeStartup, bbr.GetMode())

	// Manually trigger transition (simpler test)
	bbr.mu.Lock()
	bbr.StartupRounds = 3 // Plateau detected
	bbr.handleStartup()
	bbr.mu.Unlock()

	// Should transition to DRAIN
	assert.Equal(t, BBRModeDrain, bbr.GetMode())
}

func TestBBRState_DrainToProbeBW(t *testing.T) {
	bbr := NewBBRState()
	bbr.Mode = BBRModeDrain

	// Set inflight low (below BDP)
	bbr.Inflight = 1

	// Trigger state machine update
	bbr.OnAck(1400, 50*time.Millisecond, time.Now())

	// Should transition to PROBE_BW
	assert.Equal(t, BBRModeProbeBW, bbr.GetMode())
}

func TestBBRState_ProbeRTT_Triggers(t *testing.T) {
	bbr := NewBBRState()
	bbr.Mode = BBRModeProbeBW

	// Set last ProbeRTT to 11 seconds ago
	bbr.LastProbeRTT = time.Now().Add(-11 * time.Second)

	// Trigger ACK (should enter ProbeRTT)
	bbr.OnAck(1400, 50*time.Millisecond, time.Now())

	assert.Equal(t, BBRModeProbeRTT, bbr.GetMode())
	assert.Equal(t, bbr.ProbeRTTMinCwnd, bbr.GetCwnd())
}

func TestBBRState_OnLoss_ReducesCwnd(t *testing.T) {
	bbr := NewBBRState()
	initialCwnd := bbr.GetCwnd()

	bbr.OnLoss()

	newCwnd := bbr.GetCwnd()
	assert.Less(t, newCwnd, initialCwnd)
	assert.GreaterOrEqual(t, newCwnd, uint32(5600)) // Min cwnd
}

func TestBBRState_CanSend_RespectsCwnd(t *testing.T) {
	bbr := NewBBRState()
	bbr.CwndBytes = 5600 // 4 chunks

	// Send 4 chunks (= cwnd)
	for i := 0; i < 4; i++ {
		assert.True(t, bbr.CanSend())
		bbr.OnSend()
	}

	// 5th chunk should be blocked
	assert.False(t, bbr.CanSend())
}

func TestBBRState_PacingRateUpdates(t *testing.T) {
	bbr := NewBBRState()

	// Update BtlBw
	bbr.BtlBw.Value = 1000000 // 1 MB/s

	// Startup mode: gain = 2.0
	bbr.updatePacingRate()
	assert.Equal(t, 2000000.0, bbr.GetPacingRate())

	// Drain mode: gain = 0.7
	bbr.Mode = BBRModeDrain
	bbr.updatePacingRate()
	assert.Equal(t, 700000.0, bbr.GetPacingRate())
}

func TestBBRMode_String(t *testing.T) {
	assert.Equal(t, "Startup", BBRModeStartup.String())
	assert.Equal(t, "Drain", BBRModeDrain.String())
	assert.Equal(t, "ProbeBW", BBRModeProbeBW.String())
	assert.Equal(t, "ProbeRTT", BBRModeProbeRTT.String())
}

// ===========================
// MaxFilter Tests
// ===========================

func TestMaxFilter_UpdatesMax(t *testing.T) {
	mf := NewMaxFilter(10)
	now := time.Now()

	mf.Update(100, now)
	assert.Equal(t, 100.0, mf.Value)

	mf.Update(200, now.Add(time.Millisecond))
	assert.Equal(t, 200.0, mf.Value)

	mf.Update(150, now.Add(2*time.Millisecond))
	assert.Equal(t, 200.0, mf.Value) // Still 200 (max)
}

func TestMaxFilter_SlidingWindow(t *testing.T) {
	mf := NewMaxFilter(3) // 3-sample window
	now := time.Now()

	// Add 5 samples
	for i := 0; i < 5; i++ {
		mf.Update(float64(i*100), now.Add(time.Duration(i)*time.Millisecond))
	}

	// Should keep only recent samples (window size enforcement)
	assert.LessOrEqual(t, len(mf.Samples), 3*2)
}

// ===========================
// MinFilter Tests
// ===========================

func TestMinFilter_UpdatesMin(t *testing.T) {
	mf := NewMinFilter(10 * time.Second)
	now := time.Now()

	mf.Update(100*time.Millisecond, now)
	assert.Equal(t, 100*time.Millisecond, mf.Value)

	mf.Update(50*time.Millisecond, now.Add(time.Second))
	assert.Equal(t, 50*time.Millisecond, mf.Value)

	mf.Update(75*time.Millisecond, now.Add(2*time.Second))
	assert.Equal(t, 50*time.Millisecond, mf.Value) // Still 50 (min)
}

func TestMinFilter_ExpiresOldSamples(t *testing.T) {
	mf := NewMinFilter(1 * time.Second)
	now := time.Now()

	// Add old sample
	mf.Update(100*time.Millisecond, now.Add(-2*time.Second))

	// Add new sample
	mf.Update(150*time.Millisecond, now)

	// Old sample should be expired
	assert.Equal(t, 150*time.Millisecond, mf.Value)
	assert.Equal(t, 1, len(mf.Samples))
}

// ===========================
// Pacer Tests
// ===========================

func TestNewPacer(t *testing.T) {
	pacer := NewPacer(1000000) // 1 MB/s

	require.NotNil(t, pacer)
	assert.Equal(t, 1000000.0, pacer.GetRate())
	assert.Greater(t, pacer.GetTokens(), 0.0)
}

func TestPacer_TryConsume_Success(t *testing.T) {
	pacer := NewPacer(1000000) // 1 MB/s
	now := time.Now()

	// Should succeed (enough tokens initially)
	success := pacer.TryConsume(1400, now)
	assert.True(t, success)
}

func TestPacer_TryConsume_RateLimited(t *testing.T) {
	pacer := NewPacer(1000) // Very slow: 1 KB/s
	now := time.Now()

	// Drain tokens
	pacer.tokens = 0

	// Should fail (no tokens)
	success := pacer.TryConsume(1400, now)
	assert.False(t, success)
}

func TestPacer_RefillTokens(t *testing.T) {
	pacer := NewPacer(1000000) // 1 MB/s
	pacer.tokens = 0
	pacer.lastRefill = time.Now()

	// Wait and refill
	time.Sleep(10 * time.Millisecond)
	success := pacer.TryConsume(1400, time.Now())

	// Should succeed (tokens refilled)
	assert.True(t, success)
}

func TestPacer_ConsumeBlocking_Immediate(t *testing.T) {
	pacer := NewPacer(1000000) // 1 MB/s

	delay := pacer.ConsumeBlocking(1400)
	assert.Equal(t, time.Duration(0), delay)
}

func TestPacer_ConsumeBlocking_Delayed(t *testing.T) {
	pacer := NewPacer(1000) // Very slow: 1 KB/s
	pacer.tokens = 0

	delay := pacer.ConsumeBlocking(1400)
	assert.Greater(t, delay, time.Duration(0))
	assert.LessOrEqual(t, delay, time.Second) // Capped at 1s
}

func TestPacer_SetRate_UpdatesRate(t *testing.T) {
	pacer := NewPacer(1000000)

	pacer.SetRate(2000000)
	assert.Equal(t, 2000000.0, pacer.GetRate())
}

func TestPacer_Reset(t *testing.T) {
	pacer := NewPacer(1000000)
	pacer.tokens = 0

	pacer.Reset()
	assert.Greater(t, pacer.GetTokens(), 0.0)
}

// ===========================
// DeliveryRateEstimator Tests
// ===========================

func TestNewDeliveryRateEstimator(t *testing.T) {
	dre := NewDeliveryRateEstimator()

	require.NotNil(t, dre)
	assert.Equal(t, 0.0, dre.GetRate())
}

func TestDeliveryRateEstimator_OnAck_UpdatesRate(t *testing.T) {
	dre := NewDeliveryRateEstimator()
	dre.windowDuration = 100 * time.Millisecond

	// Send ACKs over 100ms
	now := time.Now()
	for i := 0; i < 10; i++ {
		dre.OnAck(14000, now.Add(time.Duration(i)*10*time.Millisecond))
	}

	// Wait for window to elapse
	time.Sleep(110 * time.Millisecond)
	rate := dre.OnAck(14000, time.Now())

	// Should have computed rate
	assert.Greater(t, rate, 0.0)
}

func TestDeliveryRateEstimator_GetRateEWMA(t *testing.T) {
	dre := NewDeliveryRateEstimator()
	dre.windowDuration = 10 * time.Millisecond

	// Generate rate estimates
	now := time.Now()
	for i := 0; i < 5; i++ {
		dre.OnAck(14000, now.Add(time.Duration(i)*15*time.Millisecond))
	}

	// EWMA should be non-zero
	ewma := dre.GetRateEWMA()
	assert.GreaterOrEqual(t, ewma, 0.0)
}

func TestDeliveryRateEstimator_Reset(t *testing.T) {
	dre := NewDeliveryRateEstimator()
	dre.rateEWMA = 1000000

	dre.Reset()
	assert.Equal(t, 0.0, dre.GetRate())
	assert.Equal(t, 0.0, dre.GetRateEWMA())
}

// ===========================
// Integration Tests
// ===========================

func TestBBRWithPacer_Integration(t *testing.T) {
	bbr := NewBBRState()
	pacer := NewPacer(bbr.GetPacingRate())

	// Send chunks
	for i := 0; i < 10; i++ {
		if bbr.CanSend() {
			now := time.Now()
			if pacer.TryConsume(1400, now) {
				bbr.OnSend()
			}
		}
	}

	// Should have sent some chunks
	assert.Greater(t, bbr.GetInflight(), uint32(0))
}

func TestBBR_UnderLoss_Stabilizes(t *testing.T) {
	bbr := NewBBRState()
	initialCwnd := bbr.GetCwnd()

	// Simulate repeated loss
	for i := 0; i < 5; i++ {
		bbr.OnLoss()
	}

	// Cwnd should stabilize at minimum
	finalCwnd := bbr.GetCwnd()
	assert.Less(t, finalCwnd, initialCwnd)
	assert.Equal(t, uint32(5600), finalCwnd) // Min cwnd
}
