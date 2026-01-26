package netsim

import (
	"testing"
	"time"
)

// TestNoLoss verifies that NoLoss never drops packets.
func TestNoLoss(t *testing.T) {
	rng := NewRNG(123)
	noLoss := &NoLoss{}

	for i := 0; i < 1000; i++ {
		if noLoss.ShouldDrop(time.Now(), 1024, rng) {
			t.Error("NoLoss dropped a packet")
		}
	}
}

// TestRandomLoss_Determinism verifies that RandomLoss is deterministic with same seed.
func TestRandomLoss_Determinism(t *testing.T) {
	seed := uint64(12345)
	dropProb := 0.03 // 3% loss

	// Run 1
	rng1 := NewRNG(seed)
	loss1 := NewRandomLoss(dropProb)
	drops1 := 0
	for i := 0; i < 1000; i++ {
		if loss1.ShouldDrop(time.Now(), 1024, rng1) {
			drops1++
		}
	}

	// Run 2 with same seed
	rng2 := NewRNG(seed)
	loss2 := NewRandomLoss(dropProb)
	drops2 := 0
	for i := 0; i < 1000; i++ {
		if loss2.ShouldDrop(time.Now(), 1024, rng2) {
			drops2++
		}
	}

	if drops1 != drops2 {
		t.Errorf("RandomLoss not deterministic: run1=%d drops, run2=%d drops", drops1, drops2)
	}

	t.Logf("RandomLoss: %d/%d packets dropped (%.1f%%)", drops1, 1000, float64(drops1)/10.0)
}

// TestRandomLoss_Probability verifies that drop rate matches configured probability.
func TestRandomLoss_Probability(t *testing.T) {
	rng := NewRNG(789)
	dropProb := 0.05 // 5% loss
	loss := NewRandomLoss(dropProb)

	totalPkts := 10000
	drops := 0
	for i := 0; i < totalPkts; i++ {
		if loss.ShouldDrop(time.Now(), 1024, rng) {
			drops++
		}
	}

	actualRate := float64(drops) / float64(totalPkts)
	expectedRate := dropProb

	// Allow 20% variance (e.g., 4-6% for 5% target)
	tolerance := expectedRate * 0.20
	if actualRate < expectedRate-tolerance || actualRate > expectedRate+tolerance {
		t.Errorf("Drop rate %.4f not within tolerance of expected %.4f", actualRate, expectedRate)
	}

	t.Logf("RandomLoss: %d/%d packets dropped (%.2f%%, expected %.2f%%)",
		drops, totalPkts, actualRate*100, expectedRate*100)
}

// TestBurstLoss_Determinism verifies that BurstLoss is deterministic.
func TestBurstLoss_Determinism(t *testing.T) {
	seed := uint64(456)
	startTime := time.Now()

	period := 1000 * time.Millisecond
	burstDuration := 100 * time.Millisecond
	burstDropProb := 0.10
	baseDropProb := 0.0

	// Run 1
	rng1 := NewRNG(seed)
	loss1 := NewBurstLoss(period, burstDuration, burstDropProb, baseDropProb, startTime)

	drops1 := make([]bool, 1000)
	for i := 0; i < 1000; i++ {
		// Advance time by 1ms per packet
		pktTime := startTime.Add(time.Duration(i) * time.Millisecond)
		drops1[i] = loss1.ShouldDrop(pktTime, 1024, rng1)
	}

	// Run 2 with same seed
	rng2 := NewRNG(seed)
	loss2 := NewBurstLoss(period, burstDuration, burstDropProb, baseDropProb, startTime)

	drops2 := make([]bool, 1000)
	for i := 0; i < 1000; i++ {
		pktTime := startTime.Add(time.Duration(i) * time.Millisecond)
		drops2[i] = loss2.ShouldDrop(pktTime, 1024, rng2)
	}

	// Compare
	for i := 0; i < 1000; i++ {
		if drops1[i] != drops2[i] {
			t.Errorf("BurstLoss not deterministic at packet %d", i)
			break
		}
	}

	t.Log("BurstLoss determinism verified")
}

// TestBurstLoss_Schedule verifies that bursts occur at the right times.
func TestBurstLoss_Schedule(t *testing.T) {
	rng := NewRNG(999)
	startTime := time.Unix(0, 0)

	period := 1000 * time.Millisecond       // Burst every 1 second
	burstDuration := 100 * time.Millisecond // Burst lasts 100ms
	burstDropProb := 1.0                    // 100% drop during burst
	baseDropProb := 0.0                     // 0% drop outside burst

	loss := NewBurstLoss(period, burstDuration, burstDropProb, baseDropProb, startTime)

	testCases := []struct {
		timeMs    int64
		shouldDrop bool
		desc       string
	}{
		{0, true, "start of first burst"},
		{50, true, "middle of first burst"},
		{99, true, "end of first burst"},
		{100, false, "just after first burst"},
		{500, false, "between bursts"},
		{1000, true, "start of second burst"},
		{1050, true, "middle of second burst"},
		{1100, false, "after second burst"},
		{2000, true, "start of third burst"},
	}

	for _, tc := range testCases {
		pktTime := startTime.Add(time.Duration(tc.timeMs) * time.Millisecond)
		dropped := loss.ShouldDrop(pktTime, 1024, rng)

		if dropped != tc.shouldDrop {
			t.Errorf("At %dms (%s): expected drop=%v, got drop=%v",
				tc.timeMs, tc.desc, tc.shouldDrop, dropped)
		}
	}

	t.Log("BurstLoss schedule verified")
}

// TestBurstLoss_ProbabilityDuringBurst verifies drop probability during burst window.
func TestBurstLoss_ProbabilityDuringBurst(t *testing.T) {
	rng := NewRNG(111)
	startTime := time.Unix(0, 0)

	period := 10 * time.Second          // Long period
	burstDuration := 5 * time.Second    // Long burst
	burstDropProb := 0.10               // 10% drop during burst
	baseDropProb := 0.0                 // 0% drop outside burst

	loss := NewBurstLoss(period, burstDuration, burstDropProb, baseDropProb, startTime)

	// Test during burst (0-5s)
	burstDrops := 0
	burstTotal := 1000
	for i := 0; i < burstTotal; i++ {
		// All packets in first 5 seconds (burst window)
		pktTime := startTime.Add(time.Duration(i) * time.Millisecond)
		if loss.ShouldDrop(pktTime, 1024, rng) {
			burstDrops++
		}
	}

	burstRate := float64(burstDrops) / float64(burstTotal)
	expectedRate := burstDropProb
	tolerance := expectedRate * 0.30 // Allow 30% variance

	if burstRate < expectedRate-tolerance || burstRate > expectedRate+tolerance {
		t.Errorf("Burst drop rate %.4f not within tolerance of expected %.4f",
			burstRate, expectedRate)
	}

	t.Logf("BurstLoss during burst: %d/%d dropped (%.2f%%, expected %.2f%%)",
		burstDrops, burstTotal, burstRate*100, expectedRate*100)

	// Test outside burst (5-10s)
	outsideBurstDrops := 0
	outsideBurstTotal := 1000
	for i := 0; i < outsideBurstTotal; i++ {
		// All packets in 5-10 second range (outside burst)
		pktTime := startTime.Add(5*time.Second + time.Duration(i)*time.Millisecond)
		if loss.ShouldDrop(pktTime, 1024, rng) {
			outsideBurstDrops++
		}
	}

	if outsideBurstDrops != 0 {
		t.Errorf("Expected 0 drops outside burst, got %d", outsideBurstDrops)
	}

	t.Logf("BurstLoss outside burst: %d/%d dropped (correct)", outsideBurstDrops, outsideBurstTotal)
}

// TestLink_RandomLoss verifies that Link correctly applies random loss.
func TestLink_RandomLoss(t *testing.T) {
	rng := NewRNG(222)
	delay := 10 * time.Millisecond
	dropProb := 0.05 // 5% loss
	lossModel := NewRandomLoss(dropProb)

	link := NewLinkWithLoss("test-link", delay, 0.0, 100, lossModel, rng)
	link.Start()
	defer link.Stop()

	totalPkts := 1000
	for i := 0; i < totalPkts; i++ {
		link.Send([]byte("test packet"))
	}

	// Wait for delivery
	time.Sleep(100 * time.Millisecond)

	stats := link.GetDetailedStats()

	// Check that some packets were dropped due to loss
	if stats.LossDroppedPkt == 0 {
		t.Error("Expected some packets to be dropped due to loss model")
	}

	lossRate := float64(stats.LossDroppedPkt) / float64(totalPkts)
	expectedRate := dropProb
	tolerance := expectedRate * 0.30

	if lossRate < expectedRate-tolerance || lossRate > expectedRate+tolerance {
		t.Errorf("Loss rate %.4f not within tolerance of expected %.4f",
			lossRate, expectedRate)
	}

	t.Logf("Link with RandomLoss: %d/%d packets dropped (%.2f%%, expected %.2f%%)",
		stats.LossDroppedPkt, totalPkts, lossRate*100, expectedRate*100)
}

// TestLink_BurstLoss verifies that Link correctly applies burst loss.
func TestLink_BurstLoss(t *testing.T) {
	rng := NewRNG(333)
	delay := 10 * time.Millisecond
	startTime := time.Now()

	period := 500 * time.Millisecond
	burstDuration := 50 * time.Millisecond
	burstDropProb := 1.0 // 100% drop during burst
	baseDropProb := 0.0  // 0% drop outside burst

	lossModel := NewBurstLoss(period, burstDuration, burstDropProb, baseDropProb, startTime)

	link := NewLinkWithLoss("test-link", delay, 0.0, 100, lossModel, rng)
	link.Start()
	defer link.Stop()

	// Send packets continuously
	totalPkts := 100
	for i := 0; i < totalPkts; i++ {
		link.Send([]byte("test packet"))
		time.Sleep(5 * time.Millisecond) // Send packets over time
	}

	// Wait for delivery
	time.Sleep(200 * time.Millisecond)

	stats := link.GetDetailedStats()

	// We expect some packets to be dropped (those sent during burst windows)
	if stats.LossDroppedPkt == 0 {
		t.Error("Expected some packets to be dropped during burst windows")
	}

	t.Logf("Link with BurstLoss: %d/%d packets dropped during burst windows",
		stats.LossDroppedPkt, totalPkts)
}
