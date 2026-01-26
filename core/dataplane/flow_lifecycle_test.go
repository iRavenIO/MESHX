package dataplane

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ===========================
// FlowLifecycleManager Tests
// ===========================

func TestNewFlowLifecycleManager(t *testing.T) {
	flm := NewFlowLifecycleManager()

	require.NotNil(t, flm)
	assert.Equal(t, FlowLifecycleEstablishing, flm.GetState())
	assert.Equal(t, 5*time.Second, flm.establishTimeout)
	assert.Equal(t, 30*time.Second, flm.idleTimeout)
	assert.Equal(t, 2*time.Second, flm.drainTimeout)
}

func TestFlowLifecycle_EstablishingToActive(t *testing.T) {
	flm := NewFlowLifecycleManager()

	err := flm.Establish()
	require.NoError(t, err)
	assert.Equal(t, FlowLifecycleActive, flm.GetState())
}

func TestFlowLifecycle_ActiveToDraining(t *testing.T) {
	flm := NewFlowLifecycleManager()

	flm.Establish()
	err := flm.BeginDrain()
	require.NoError(t, err)
	assert.Equal(t, FlowLifecycleDraining, flm.GetState())
}

func TestFlowLifecycle_DrainingToClosed(t *testing.T) {
	flm := NewFlowLifecycleManager()

	flm.Establish()
	flm.BeginDrain()
	err := flm.Close()
	require.NoError(t, err)
	assert.Equal(t, FlowLifecycleClosed, flm.GetState())
	assert.True(t, flm.IsTerminal())
}

func TestFlowLifecycle_AnyToAborted(t *testing.T) {
	// From Establishing
	flm1 := NewFlowLifecycleManager()
	flm1.Abort("test reason")
	assert.Equal(t, FlowLifecycleAborted, flm1.GetState())
	assert.True(t, flm1.IsTerminal())

	// From Active
	flm2 := NewFlowLifecycleManager()
	flm2.Establish()
	flm2.Abort("test reason")
	assert.Equal(t, FlowLifecycleAborted, flm2.GetState())
}

func TestFlowLifecycle_InvalidTransitions(t *testing.T) {
	flm := NewFlowLifecycleManager()

	// Cannot drain before active
	err := flm.BeginDrain()
	assert.Error(t, err)

	// Establish
	flm.Establish()

	// Cannot establish again
	err = flm.Establish()
	assert.Error(t, err)
}

func TestFlowLifecycle_EstablishTimeout(t *testing.T) {
	flm := NewFlowLifecycleManager()
	flm.establishTimeout = 100 * time.Millisecond

	// No timeout initially
	timeout := flm.CheckTimeouts(time.Now())
	assert.Equal(t, TimeoutEventNone, timeout)

	// Wait for timeout
	time.Sleep(150 * time.Millisecond)

	timeout = flm.CheckTimeouts(time.Now())
	assert.Equal(t, TimeoutEventEstablishTimeout, timeout)
}

func TestFlowLifecycle_IdleTimeout(t *testing.T) {
	flm := NewFlowLifecycleManager()
	flm.idleTimeout = 100 * time.Millisecond

	flm.Establish()

	// No timeout initially
	timeout := flm.CheckTimeouts(time.Now())
	assert.Equal(t, TimeoutEventNone, timeout)

	// Wait for timeout
	time.Sleep(150 * time.Millisecond)

	timeout = flm.CheckTimeouts(time.Now())
	assert.Equal(t, TimeoutEventIdleTimeout, timeout)
}

func TestFlowLifecycle_TouchResetsIdle(t *testing.T) {
	flm := NewFlowLifecycleManager()
	flm.idleTimeout = 200 * time.Millisecond

	flm.Establish()

	// Touch after 100ms
	time.Sleep(100 * time.Millisecond)
	flm.Touch()

	// Check after another 100ms (should not timeout yet)
	time.Sleep(100 * time.Millisecond)
	timeout := flm.CheckTimeouts(time.Now())
	assert.Equal(t, TimeoutEventNone, timeout)
}

func TestFlowLifecycle_DrainTimeout(t *testing.T) {
	flm := NewFlowLifecycleManager()
	flm.drainTimeout = 100 * time.Millisecond

	flm.Establish()
	flm.BeginDrain()

	// No timeout initially
	timeout := flm.CheckTimeouts(time.Now())
	assert.Equal(t, TimeoutEventNone, timeout)

	// Wait for timeout
	time.Sleep(150 * time.Millisecond)

	timeout = flm.CheckTimeouts(time.Now())
	assert.Equal(t, TimeoutEventDrainTimeout, timeout)
}

func TestFlowLifecycle_AbortCallback(t *testing.T) {
	flm := NewFlowLifecycleManager()

	var abortCalled bool
	var abortReason string

	flm.SetOnAbort(func(reason string) {
		abortCalled = true
		abortReason = reason
	})

	flm.Abort("test abort")

	assert.True(t, abortCalled)
	assert.Equal(t, "test abort", abortReason)
}

func TestFlowLifecycle_CloseCallback(t *testing.T) {
	flm := NewFlowLifecycleManager()

	var closeCalled bool

	flm.SetOnClose(func() {
		closeCalled = true
	})

	flm.Establish()
	flm.Close()

	assert.True(t, closeCalled)
}

func TestFlowLifecycleState_String(t *testing.T) {
	assert.Equal(t, "Establishing", FlowLifecycleEstablishing.String())
	assert.Equal(t, "Active", FlowLifecycleActive.String())
	assert.Equal(t, "Draining", FlowLifecycleDraining.String())
	assert.Equal(t, "Closed", FlowLifecycleClosed.String())
	assert.Equal(t, "Aborted", FlowLifecycleAborted.String())
}

func TestTimeoutEvent_String(t *testing.T) {
	assert.Equal(t, "None", TimeoutEventNone.String())
	assert.Equal(t, "EstablishTimeout", TimeoutEventEstablishTimeout.String())
	assert.Equal(t, "IdleTimeout", TimeoutEventIdleTimeout.String())
	assert.Equal(t, "DrainTimeout", TimeoutEventDrainTimeout.String())
}

// ===========================
// BackpressureManager Tests
// ===========================

func TestNewBackpressureManager(t *testing.T) {
	bpm := NewBackpressureManager(100)

	require.NotNil(t, bpm)
	assert.Equal(t, uint32(100), bpm.GetAdvertisedWindow())
	assert.Equal(t, uint64(140000), bpm.GetAdvertisedWindowBytes())
	assert.Equal(t, 0.0, bpm.GetBufferPressure())
}

func TestBackpressure_UpdateAdvertisedWindow(t *testing.T) {
	bpm := NewBackpressureManager(100)

	bpm.UpdateAdvertisedWindow(200)

	assert.Equal(t, uint32(200), bpm.GetAdvertisedWindow())
	assert.Equal(t, uint64(280000), bpm.GetAdvertisedWindowBytes())
}

func TestBackpressure_UpdateBufferPressure(t *testing.T) {
	bpm := NewBackpressureManager(100)

	bpm.UpdateBufferPressure(50.0)
	assert.Equal(t, 50.0, bpm.GetBufferPressure())
	assert.False(t, bpm.ShouldBackoff())

	// High pressure activates backoff
	bpm.UpdateBufferPressure(85.0)
	assert.True(t, bpm.ShouldBackoff())

	// Low pressure deactivates backoff (after backoff period)
	time.Sleep(1100 * time.Millisecond)
	bpm.UpdateBufferPressure(40.0)
	assert.False(t, bpm.ShouldBackoff())
}

func TestBackpressure_ClampInflight(t *testing.T) {
	bpm := NewBackpressureManager(100)

	// Below window: no clamping
	clamped := bpm.ClampInflight(50)
	assert.Equal(t, uint32(50), clamped)

	// Above window: clamped
	clamped = bpm.ClampInflight(150)
	assert.Equal(t, uint32(100), clamped)
}

func TestBackpressure_ComputePacingRateWithBackoff(t *testing.T) {
	bpm := NewBackpressureManager(100)

	// No backoff: normal rate
	rate := bpm.ComputePacingRateWithBackoff(1000000)
	assert.Equal(t, 1000000.0, rate)

	// Activate backoff
	bpm.UpdateBufferPressure(85.0)

	// With backoff: 50% rate
	rate = bpm.ComputePacingRateWithBackoff(1000000)
	assert.Equal(t, 500000.0, rate)
}

func TestBackpressure_BackoffExpiry(t *testing.T) {
	bpm := NewBackpressureManager(100)

	// Activate backoff
	bpm.UpdateBufferPressure(85.0)
	assert.True(t, bpm.ShouldBackoff())

	// Wait for backoff period to expire
	time.Sleep(1100 * time.Millisecond)

	// Should no longer backoff
	assert.False(t, bpm.ShouldBackoff())
}

// ===========================
// RelayQueueWatermark Tests
// ===========================

func TestNewRelayQueueWatermark(t *testing.T) {
	rqw := NewRelayQueueWatermark(1000)

	require.NotNil(t, rqw)
	assert.Equal(t, uint32(1000), rqw.queueCapacity)
	assert.Equal(t, uint32(800), rqw.highWatermark)
	assert.Equal(t, uint32(500), rqw.lowWatermark)
	assert.False(t, rqw.IsCongested())
}

func TestRelayQueue_CongestionDetection(t *testing.T) {
	rqw := NewRelayQueueWatermark(1000)

	// Below high watermark: no congestion
	congested := rqw.UpdateQueueSize(700)
	assert.False(t, congested)
	assert.False(t, rqw.IsCongested())

	// Above high watermark: congestion detected
	congested = rqw.UpdateQueueSize(850)
	assert.True(t, congested)
	assert.True(t, rqw.IsCongested())
}

func TestRelayQueue_Hysteresis(t *testing.T) {
	rqw := NewRelayQueueWatermark(1000)

	// Trigger congestion
	rqw.UpdateQueueSize(850)
	assert.True(t, rqw.IsCongested())

	// Reduce to mid-range (600): still congested (hysteresis)
	rqw.UpdateQueueSize(600)
	assert.True(t, rqw.IsCongested())

	// Reduce below low watermark (500): no longer congested
	rqw.UpdateQueueSize(400)
	assert.False(t, rqw.IsCongested())
}

func TestRelayQueue_GetUtilization(t *testing.T) {
	rqw := NewRelayQueueWatermark(1000)

	rqw.UpdateQueueSize(0)
	assert.Equal(t, 0.0, rqw.GetUtilization())

	rqw.UpdateQueueSize(500)
	assert.Equal(t, 50.0, rqw.GetUtilization())

	rqw.UpdateQueueSize(1000)
	assert.Equal(t, 100.0, rqw.GetUtilization())
}

// ===========================
// Integration Tests
// ===========================

func TestBackpressure_EndToEnd(t *testing.T) {
	bpm := NewBackpressureManager(100)

	// Simulate sender with desired inflight
	desiredInflight := uint32(150)

	// Initially clamped to window
	actualInflight := bpm.ClampInflight(desiredInflight)
	assert.Equal(t, uint32(100), actualInflight)

	// Receiver increases window
	bpm.UpdateAdvertisedWindow(200)

	// Now can use more
	actualInflight = bpm.ClampInflight(desiredInflight)
	assert.Equal(t, uint32(150), actualInflight)

	// Receiver signals high pressure
	bpm.UpdateBufferPressure(85.0)

	// Pacing rate reduced
	normalRate := 1000000.0
	backoffRate := bpm.ComputePacingRateWithBackoff(normalRate)
	assert.Equal(t, 500000.0, backoffRate)

	// Wait for backoff to expire
	time.Sleep(1100 * time.Millisecond)

	// Pressure drops
	bpm.UpdateBufferPressure(40.0)

	// Back to normal
	rate := bpm.ComputePacingRateWithBackoff(normalRate)
	assert.Equal(t, normalRate, rate)
}
