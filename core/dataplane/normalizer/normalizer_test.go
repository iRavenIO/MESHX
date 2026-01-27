package normalizer

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"go.uber.org/zap/zaptest"
)

// mockSessionIO is a mock SessionIO for testing
type mockSessionIO struct {
	chunksSent   uint64
	chunksRecv   uint64
	sendDelay    time.Duration
	sendErrors   int
	currentError int
	closed       bool
}

func newMockSessionIO() *mockSessionIO {
	return &mockSessionIO{}
}

func (m *mockSessionIO) SendControl(ctx context.Context, msg *gossip.MessageEnvelope) error {
	return nil
}

func (m *mockSessionIO) SendChunk(ctx context.Context, chunk *proto.Chunk) error {
	if m.sendDelay > 0 {
		time.Sleep(m.sendDelay)
	}

	if m.currentError < m.sendErrors {
		m.currentError++
		return ErrInvalidConfig // Simulate error
	}

	atomic.AddUint64(&m.chunksSent, 1)
	return nil
}

func (m *mockSessionIO) OnChunk(handler func(from gossip.NodeID, chunk *proto.Chunk)) {
}

func (m *mockSessionIO) Close() error {
	m.closed = true
	return nil
}

func (m *mockSessionIO) IsClosed() bool {
	return m.closed
}

func (m *mockSessionIO) GetStats() dataplane_adapter.SessionIOStats {
	return dataplane_adapter.SessionIOStats{
		ChunksSent:     atomic.LoadUint64(&m.chunksSent),
		ChunksReceived: atomic.LoadUint64(&m.chunksRecv),
	}
}

func TestTrafficNormalizer_Basic(t *testing.T) {
	logger := zaptest.NewLogger(t)
	mock := newMockSessionIO()
	remoteID := gossip.NodeID{}

	cfg := DefaultConfig()
	norm, err := New(mock, remoteID, cfg, logger)
	if err != nil {
		t.Fatalf("Failed to create normalizer: %v", err)
	}
	defer norm.Close()

	// Send a chunk
	chunk := &proto.Chunk{
		HopHeaderCiphertext: make([]byte, 100),
		E2ECiphertext:       make([]byte, 1000),
	}

	ctx := context.Background()
	err = norm.SendChunk(ctx, chunk)
	if err != nil {
		t.Fatalf("Failed to send chunk: %v", err)
	}

	// Should have sent at least one fragment
	if mock.chunksSent == 0 {
		t.Error("Expected chunks to be sent")
	}

	t.Logf("Sent %d fragments for 1000-byte payload", mock.chunksSent)
}

func TestPacketSizer_Distribution(t *testing.T) {
	cfg := DefaultConfig()
	sizer := NewPacketSizer(cfg)

	// Generate many sizes and check distribution
	sizes := make([]int, 1000)
	for i := 0; i < 1000; i++ {
		sizes[i] = sizer.NextPacketSize(10000)
	}

	// Calculate statistics
	var sum, small, medium int
	for _, size := range sizes {
		sum += size
		if size < 700 {
			small++
		} else {
			medium++
		}
	}

	mean := sum / len(sizes)
	smallRatio := float64(small) / float64(len(sizes))

	t.Logf("Mean size: %d bytes", mean)
	t.Logf("Small packets: %.1f%% (target: %.1f%%)",
		smallRatio*100, cfg.SmallPacketRatio*100)

	// Check distribution is reasonable
	if mean < 300 || mean > 900 {
		t.Errorf("Mean size %d out of expected range", mean)
	}

	// Allow some variance (±15%)
	expectedRatio := cfg.SmallPacketRatio
	if smallRatio < expectedRatio-0.15 || smallRatio > expectedRatio+0.15 {
		t.Errorf("Small packet ratio %.2f not close to target %.2f",
			smallRatio, expectedRatio)
	}
}

func TestBurstController(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxBurstSize = 10000
	cfg.MinBurstInterval = 100 * time.Millisecond

	bc := NewBurstController(cfg)

	// First burst should succeed
	canSend, bytes, wait := bc.CanSend(5000)
	if !canSend {
		t.Fatal("First burst should allow send")
	}
	if bytes != 5000 {
		t.Errorf("Expected 5000 bytes, got %d", bytes)
	}

	bc.RecordSent(5000)

	// Second send in same burst should succeed
	canSend, bytes, wait = bc.CanSend(5000)
	if !canSend {
		t.Fatal("Second send in burst should succeed")
	}

	bc.RecordSent(5000)

	// Burst exhausted, should need to wait
	canSend, _, wait = bc.CanSend(5000)
	if canSend {
		t.Error("Burst exhausted, should not allow send")
	}
	// Allow small tolerance for timing precision (99.999ms vs 100ms)
	tolerance := 1 * time.Millisecond
	if wait < cfg.MinBurstInterval-tolerance {
		t.Errorf("Wait time %v less than min interval %v", wait, cfg.MinBurstInterval)
	}

	t.Logf("Burst controller enforced %v wait after exhaustion", wait)
}

func TestPacketPacer_Variability(t *testing.T) {
	cfg := DefaultConfig()
	pacer := NewPacketPacer(cfg)

	// Generate many delays and check they vary
	delays := make([]time.Duration, 100)
	for i := 0; i < 100; i++ {
		delays[i] = pacer.WaitBeforeSend()
	}

	// Check that delays are not all the same
	allSame := true
	first := delays[0]
	for _, d := range delays[1:] {
		if d != first {
			allSame = false
			break
		}
	}

	if allSame {
		t.Error("All delays are identical, no variability")
	}

	// Check some delays are idle gaps (longer)
	hasIdleGap := false
	for _, d := range delays {
		if d > cfg.MaxInterPacketDelay {
			hasIdleGap = true
			break
		}
	}

	if !hasIdleGap {
		t.Log("No idle gaps detected (probabilistic, may be OK)")
	}

	t.Logf("Pacing delays range from %v to %v", minDuration(delays), maxDuration(delays))
}

func TestBackoffPolicy_Exponential(t *testing.T) {
	cfg := DefaultConfig()
	cfg.InitialBackoff = 1 * time.Second
	cfg.BackoffMultiplier = 2.0

	bp := NewBackoffPolicy(cfg)

	now := time.Now()

	// First attempt
	canRetry, wait := bp.ShouldRetry(now)
	if !canRetry {
		t.Fatal("First attempt should be allowed")
	}

	// Record failure
	bp.RecordAttempt(now, false, FailureTimeout)

	// Immediate retry should not be allowed
	canRetry, wait = bp.ShouldRetry(now)
	if canRetry {
		t.Error("Immediate retry should not be allowed")
	}
	if wait < cfg.InitialBackoff {
		t.Errorf("Wait time %v less than initial backoff %v", wait, cfg.InitialBackoff)
	}

	t.Logf("First backoff: %v", wait)

	// Record second failure
	now = now.Add(wait)
	bp.RecordAttempt(now, false, FailureTimeout)

	// Backoff should increase
	_, wait2 := bp.ShouldRetry(now)
	if wait2 <= wait {
		t.Errorf("Second backoff %v not greater than first %v", wait2, wait)
	}

	t.Logf("Second backoff: %v (multiplier: %.1fx)", wait2, float64(wait2)/float64(wait))

	// Success should reset
	bp.RecordAttempt(time.Now(), true, FailureNone)
	if bp.GetAttemptCount() != 0 {
		t.Error("Success should reset attempt count")
	}
}

func TestBackoffPolicy_Silence(t *testing.T) {
	cfg := DefaultConfig()
	cfg.EnableSilence = true
	cfg.SilenceAfterCurtain = 5 * time.Minute

	bp := NewBackoffPolicy(cfg)

	now := time.Now()

	// Record curtain hit
	bp.RecordAttempt(now, false, FailureCurtain)

	// Should enter silence
	if !bp.IsSilent(now) {
		t.Error("Should be in silence after curtain")
	}

	remaining := bp.GetSilenceRemaining(now)
	t.Logf("Silence duration: %v", remaining)

	if remaining < 4*time.Minute {
		t.Errorf("Silence too short: %v (expected ~5min with jitter)", remaining)
	}

	// Retry should not be allowed during silence
	canRetry, _ := bp.ShouldRetry(now)
	if canRetry {
		t.Error("Retry should not be allowed during silence")
	}

	// After silence, retry should be allowed
	future := now.Add(remaining + time.Second)
	canRetry, _ = bp.ShouldRetry(future)
	if !canRetry {
		t.Error("Retry should be allowed after silence")
	}
}

func TestMetrics_RTTTracking(t *testing.T) {
	m := NewMetrics()

	// Record some RTT samples
	samples := []time.Duration{
		100 * time.Millisecond,
		120 * time.Millisecond,
		110 * time.Millisecond,
		130 * time.Millisecond,
		105 * time.Millisecond,
	}

	for _, rtt := range samples {
		m.RecordRTT(rtt)
	}

	meanRTT := m.GetMeanRTT()
	stdDev := m.GetRTTStdDev()

	t.Logf("Mean RTT: %v", meanRTT)
	t.Logf("RTT StdDev: %v", stdDev)

	// Check mean is reasonable
	if meanRTT < 100*time.Millisecond || meanRTT > 130*time.Millisecond {
		t.Errorf("Mean RTT %v out of expected range", meanRTT)
	}

	// Min/Max should be tracked
	if m.MinRTT != 100*time.Millisecond {
		t.Errorf("MinRTT %v, expected 100ms", m.MinRTT)
	}
	if m.MaxRTT != 130*time.Millisecond {
		t.Errorf("MaxRTT %v, expected 130ms", m.MaxRTT)
	}
}

func TestTrafficNormalizer_IntegrationWithBackoff(t *testing.T) {
	logger := zaptest.NewLogger(t)
	mock := newMockSessionIO()
	remoteID := gossip.NodeID{}

	cfg := ConservativeConfig() // Use conservative for faster test
	cfg.InitialBackoff = 100 * time.Millisecond
	cfg.EnableSilence = false // Disable for this test

	norm, err := New(mock, remoteID, cfg, logger)
	if err != nil {
		t.Fatalf("Failed to create normalizer: %v", err)
	}
	defer norm.Close()

	chunk := &proto.Chunk{
		HopHeaderCiphertext: make([]byte, 50),
		E2ECiphertext:       make([]byte, 500),
	}

	ctx := context.Background()

	// First send should succeed
	err = norm.SendChunk(ctx, chunk)
	if err != nil {
		t.Fatalf("First send failed: %v", err)
	}

	// Record failure to trigger backoff
	norm.RecordFailure(FailureTimeout)

	// Immediate second send should fail (backoff)
	err = norm.SendChunk(ctx, chunk)
	if err == nil {
		t.Error("Send during backoff should fail")
	}

	// Check how long we need to wait
	canRetry, waitDuration := norm.backoff.ShouldRetry(time.Now())
	if canRetry {
		t.Error("Should not be able to retry immediately")
	}
	t.Logf("Backoff wait duration: %v", waitDuration)

	// Wait for backoff plus a bit extra
	time.Sleep(waitDuration + 50*time.Millisecond)

	// Now should succeed
	err = norm.SendChunk(ctx, chunk)
	if err != nil {
		t.Errorf("Send after backoff wait failed: %v", err)
	}

	t.Logf("Total chunks sent: %d", mock.chunksSent)
}

// Helpers

func minDuration(durations []time.Duration) time.Duration {
	if len(durations) == 0 {
		return 0
	}
	m := durations[0]
	for _, d := range durations[1:] {
		if d < m {
			m = d
		}
	}
	return m
}

func maxDuration(durations []time.Duration) time.Duration {
	if len(durations) == 0 {
		return 0
	}
	m := durations[0]
	for _, d := range durations[1:] {
		if d > m {
			m = d
		}
	}
	return m
}
