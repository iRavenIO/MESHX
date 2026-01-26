package netsim

import (
	"testing"
	"time"
)

// TestBlackholeLoss_Schedule verifies that blackhole drops occur at correct times.
func TestBlackholeLoss_Schedule(t *testing.T) {
	rng := NewRNG(123)
	startTime := time.Unix(0, 0)
	duration := 2 * time.Second

	blackhole := NewBlackholeLoss(startTime, duration, nil)

	testCases := []struct {
		timeOffset time.Duration
		shouldDrop bool
		desc       string
	}{
		{-1 * time.Second, false, "before blackhole starts"},
		{0, true, "blackhole start"},
		{500 * time.Millisecond, true, "middle of blackhole"},
		{1999 * time.Millisecond, true, "end of blackhole"},
		{2 * time.Second, false, "just after blackhole"},
		{5 * time.Second, false, "well after blackhole"},
	}

	for _, tc := range testCases {
		pktTime := startTime.Add(tc.timeOffset)
		dropped := blackhole.ShouldDrop(pktTime, 1024, rng)

		if dropped != tc.shouldDrop {
			t.Errorf("At %v (%s): expected drop=%v, got drop=%v",
				tc.timeOffset, tc.desc, tc.shouldDrop, dropped)
		}
	}

	t.Log("Blackhole schedule verified")
}

// TestBlackholeLoss_Determinism verifies that blackhole is deterministic.
func TestBlackholeLoss_Determinism(t *testing.T) {
	seed := uint64(456)
	startTime := time.Unix(0, 0)
	duration := 1 * time.Second

	// Run 1
	rng1 := NewRNG(seed)
	blackhole1 := NewBlackholeLoss(startTime, duration, nil)

	drops1 := make([]bool, 100)
	for i := 0; i < 100; i++ {
		pktTime := startTime.Add(time.Duration(i*50) * time.Millisecond)
		drops1[i] = blackhole1.ShouldDrop(pktTime, 1024, rng1)
	}

	// Run 2
	rng2 := NewRNG(seed)
	blackhole2 := NewBlackholeLoss(startTime, duration, nil)

	drops2 := make([]bool, 100)
	for i := 0; i < 100; i++ {
		pktTime := startTime.Add(time.Duration(i*50) * time.Millisecond)
		drops2[i] = blackhole2.ShouldDrop(pktTime, 1024, rng2)
	}

	// Compare
	for i := 0; i < 100; i++ {
		if drops1[i] != drops2[i] {
			t.Errorf("Blackhole not deterministic at packet %d", i)
		}
	}

	t.Log("Blackhole determinism verified")
}

// TestBlackholeLoss_WithBaseModel verifies blackhole with base loss model.
func TestBlackholeLoss_WithBaseModel(t *testing.T) {
	rng := NewRNG(789)
	startTime := time.Unix(0, 0)
	duration := 1 * time.Second

	// Base model: 5% random loss
	baseModel := NewRandomLoss(0.05)
	blackhole := NewBlackholeLoss(startTime, duration, baseModel)

	// During blackhole: all packets dropped
	droppedDuringBlackhole := 0
	for i := 0; i < 100; i++ {
		pktTime := startTime.Add(time.Duration(i*5) * time.Millisecond)
		if blackhole.ShouldDrop(pktTime, 1024, rng) {
			droppedDuringBlackhole++
		}
	}

	if droppedDuringBlackhole != 100 {
		t.Errorf("Expected all 100 packets dropped during blackhole, got %d", droppedDuringBlackhole)
	}

	// After blackhole: base model applies (~5% loss)
	droppedAfterBlackhole := 0
	totalAfter := 1000
	for i := 0; i < totalAfter; i++ {
		pktTime := startTime.Add(2*time.Second + time.Duration(i)*time.Millisecond)
		if blackhole.ShouldDrop(pktTime, 1024, rng) {
			droppedAfterBlackhole++
		}
	}

	lossRate := float64(droppedAfterBlackhole) / float64(totalAfter)
	expectedRate := 0.05
	tolerance := expectedRate * 0.30

	if lossRate < expectedRate-tolerance || lossRate > expectedRate+tolerance {
		t.Errorf("Loss rate after blackhole %.4f not within tolerance of expected %.4f",
			lossRate, expectedRate)
	}

	t.Logf("Blackhole with base model: during=%d/100 (100%%), after=%d/%d (%.2f%%)",
		droppedDuringBlackhole, droppedAfterBlackhole, totalAfter, lossRate*100)
}

// TestLink_Blackhole verifies that Link correctly applies blackhole.
func TestLink_Blackhole(t *testing.T) {
	rng := NewRNG(999)
	delay := 10 * time.Millisecond
	startTime := time.Now()
	duration := 100 * time.Millisecond

	blackholeModel := NewBlackholeLoss(startTime, duration, nil)

	link := NewLinkWithLoss("test-link", delay, 0.0, 100, blackholeModel, rng)
	link.Start()
	defer link.Stop()

	// Send packets before, during, and after blackhole
	totalPkts := 30
	for i := 0; i < totalPkts; i++ {
		link.Send([]byte("test packet"))
		time.Sleep(5 * time.Millisecond) // Space out sends
	}

	// Wait for delivery
	time.Sleep(200 * time.Millisecond)

	stats := link.GetDetailedStats()

	// Some packets should be dropped due to blackhole
	if stats.BlackholeDropped == 0 {
		t.Error("Expected some packets to be dropped by blackhole")
	}

	t.Logf("Link with Blackhole: %d/%d packets dropped by blackhole",
		stats.BlackholeDropped, totalPkts)
}

// TestLink_BlackholeComplete verifies 100% drop during blackhole window.
func TestLink_BlackholeComplete(t *testing.T) {
	rng := NewRNG(111)
	delay := 10 * time.Millisecond

	// Blackhole that covers all packet sends
	startTime := time.Now()
	duration := 1 * time.Second

	blackholeModel := NewBlackholeLoss(startTime, duration, nil)

	link := NewLinkWithLoss("test-link", delay, 0.0, 100, blackholeModel, rng)
	link.Start()
	defer link.Stop()

	// Send all packets during blackhole window
	totalPkts := 50
	for i := 0; i < totalPkts; i++ {
		link.Send([]byte("test packet"))
	}

	// Wait briefly (all should be dropped immediately)
	time.Sleep(50 * time.Millisecond)

	stats := link.GetDetailedStats()

	// All packets should be dropped by blackhole
	if stats.BlackholeDropped != uint64(totalPkts) {
		t.Errorf("Expected %d packets dropped by blackhole, got %d",
			totalPkts, stats.BlackholeDropped)
	}

	// No packets should be successfully sent
	if stats.SentPkt != 0 {
		t.Errorf("Expected 0 packets sent, got %d", stats.SentPkt)
	}

	t.Logf("Link with complete blackhole: %d/%d packets dropped (correct)",
		stats.BlackholeDropped, totalPkts)
}
