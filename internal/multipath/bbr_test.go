package multipath

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestNewBBRState(t *testing.T) {
	bbr := NewBBRState()
	assert.NotNil(t, bbr)
	assert.Equal(t, BBRStartup, bbr.mode)
	assert.Equal(t, float64(InitialCwnd), bbr.cwnd)
	assert.Greater(t, bbr.pacingRate, 0.0)
}

func TestBBROnAck(t *testing.T) {
	bbr := NewBBRState()

	now := time.Now()
	rtt := 100 * time.Millisecond

	// Process first ack
	bbr.OnAck(10, rtt, now)

	assert.Equal(t, uint64(10), bbr.delivered)
	assert.Equal(t, rtt, bbr.minRTT)
	assert.Equal(t, rtt, bbr.rtProp)
}

func TestBBRStateTransitions(t *testing.T) {
	bbr := NewBBRState()

	// Should start in Startup
	assert.Equal(t, BBRStartup, bbr.mode)

	// Can manually transition to Drain
	bbr.mu.Lock()
	bbr.mode = BBRDrain
	bbr.mu.Unlock()

	assert.Equal(t, BBRDrain, bbr.mode)

	// Can manually transition to ProbeBW
	bbr.mu.Lock()
	bbr.mode = BBRProbeBW
	bbr.mu.Unlock()

	assert.Equal(t, BBRProbeBW, bbr.mode)

	// ProbeRTT works
	bbr.ProbeRTT(time.Now())
	assert.Equal(t, BBRProbeRTT, bbr.mode)
}

func TestBBRUpdatePacingRate(t *testing.T) {
	bbr := NewBBRState()

	initialRate := bbr.GetPacingRate()
	assert.Greater(t, initialRate, 0.0)

	// Process acks
	now := time.Now()
	bbr.OnAck(100, 100*time.Millisecond, now)

	newRate := bbr.GetPacingRate()
	assert.Greater(t, newRate, 0.0)
}

func TestBBRUpdateCwnd(t *testing.T) {
	bbr := NewBBRState()

	initialCwnd := bbr.GetCwnd()
	assert.Equal(t, float64(InitialCwnd), initialCwnd)

	// Process acks
	now := time.Now()
	for i := 0; i < 10; i++ {
		bbr.OnAck(uint64(i*10), 100*time.Millisecond, now.Add(time.Duration(i)*100*time.Millisecond))
	}

	newCwnd := bbr.GetCwnd()
	// Cwnd may increase or decrease based on mode
	assert.Greater(t, newCwnd, 0.0)
}

func TestBBRProbeRTT(t *testing.T) {
	bbr := NewBBRState()

	now := time.Now()
	bbr.ProbeRTT(now)

	assert.Equal(t, BBRProbeRTT, bbr.mode)
	assert.Equal(t, float64(ProbeRTTCwnd), bbr.GetCwnd())
}

func TestBBRCanSend(t *testing.T) {
	bbr := NewBBRState()

	now := time.Now()

	// Initially should be able to send
	canSend := bbr.CanSend(now, 1000)
	assert.True(t, canSend)
}

func TestBBROnSend(t *testing.T) {
	bbr := NewBBRState()

	now := time.Now()

	bbr.OnSend(now, 1000)

	// Next send time should be set
	bbr.mu.RLock()
	nextSend := bbr.nextSendTime
	bbr.mu.RUnlock()

	assert.True(t, nextSend.After(now) || nextSend.Equal(now))
}

func TestBBRGainCycle(t *testing.T) {
	bbr := NewBBRState()

	// Force into ProbeBW mode
	bbr.mu.Lock()
	bbr.mode = BBRProbeBW
	bbr.cycleIndex = 0
	bbr.mu.Unlock()

	gains := make([]float64, BBRGainCycleLen)
	for i := 0; i < BBRGainCycleLen; i++ {
		bbr.mu.Lock()
		bbr.cycleIndex = i
		gain := bbr.getPacingGain()
		bbr.mu.Unlock()

		gains[i] = gain
	}

	// Verify we got all gain values
	assert.Len(t, gains, BBRGainCycleLen)
	for _, gain := range gains {
		assert.Greater(t, gain, 0.0)
	}
}

func TestBBRGetBtlBw(t *testing.T) {
	bbr := NewBBRState()

	btlBw := bbr.GetBtlBw()
	assert.Equal(t, InitialPacingRate, btlBw)
}

func TestBBRGetRTProp(t *testing.T) {
	bbr := NewBBRState()

	rtProp := bbr.GetRTProp()
	assert.Greater(t, rtProp, time.Duration(0))
}

func TestBBRReset(t *testing.T) {
	bbr := NewBBRState()

	// Modify state
	now := time.Now()
	for i := 0; i < 10; i++ {
		bbr.OnAck(uint64(i*10), 100*time.Millisecond, now.Add(time.Duration(i)*100*time.Millisecond))
	}

	// Reset
	bbr.Reset()

	assert.Equal(t, BBRStartup, bbr.mode)
	assert.Equal(t, float64(InitialCwnd), bbr.cwnd)
	assert.Equal(t, InitialPacingRate, bbr.btlBw)
}

func TestBBRMinRTTTracking(t *testing.T) {
	bbr := NewBBRState()

	now := time.Now()

	rtts := []time.Duration{
		150 * time.Millisecond,
		100 * time.Millisecond,
		200 * time.Millisecond,
		90 * time.Millisecond,
	}

	for i, rtt := range rtts {
		bbr.OnAck(uint64(i*10), rtt, now.Add(time.Duration(i)*100*time.Millisecond))
	}

	minRTT := bbr.GetRTProp()
	assert.Equal(t, 90*time.Millisecond, minRTT)
}

func TestBBRDeliveryRateCalculation(t *testing.T) {
	bbr := NewBBRState()

	now := time.Now()

	// First ack
	bbr.OnAck(100, 100*time.Millisecond, now)

	// Second ack (500ms later, 200 more bytes delivered)
	bbr.OnAck(300, 100*time.Millisecond, now.Add(500*time.Millisecond))

	// Delivery rate should be computed
	assert.Greater(t, bbr.deliveryRate, 0.0)
}
