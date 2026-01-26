package netsim

import (
	"testing"
	"time"
)

// TestProbabilisticReorder_Determinism verifies that reordering is deterministic.
func TestProbabilisticReorder_Determinism(t *testing.T) {
	seed := uint64(456)
	reorderProb := 0.10
	minDelay := 10 * time.Millisecond
	maxDelay := 50 * time.Millisecond

	// Run 1
	rng1 := NewRNG(seed)
	reorder1 := NewProbabilisticReorder(reorderProb, minDelay, maxDelay)

	reorders1 := make([]bool, 100)
	delays1 := make([]time.Duration, 100)
	now := time.Now()

	for i := 0; i < 100; i++ {
		reorders1[i] = reorder1.ShouldReorder(now, 1024, rng1)
		if reorders1[i] {
			delays1[i] = reorder1.ReorderDelay(now, 1024, rng1)
		}
	}

	// Run 2
	rng2 := NewRNG(seed)
	reorder2 := NewProbabilisticReorder(reorderProb, minDelay, maxDelay)

	reorders2 := make([]bool, 100)
	delays2 := make([]time.Duration, 100)

	for i := 0; i < 100; i++ {
		reorders2[i] = reorder2.ShouldReorder(now, 1024, rng2)
		if reorders2[i] {
			delays2[i] = reorder2.ReorderDelay(now, 1024, rng2)
		}
	}

	// Compare
	for i := 0; i < 100; i++ {
		if reorders1[i] != reorders2[i] {
			t.Errorf("Reorder decision not deterministic at packet %d", i)
		}
		if reorders1[i] && delays1[i] != delays2[i] {
			t.Errorf("Reorder delay not deterministic at packet %d: %v vs %v", i, delays1[i], delays2[i])
		}
	}

	t.Log("Reorder determinism verified")
}

// TestProbabilisticReorder_Accuracy verifies that reorder ratio is accurate.
func TestProbabilisticReorder_Accuracy(t *testing.T) {
	seed := uint64(789)
	reorderProb := 0.08 // 8% reorder
	minDelay := 10 * time.Millisecond
	maxDelay := 30 * time.Millisecond

	rng := NewRNG(seed)
	reorder := NewProbabilisticReorder(reorderProb, minDelay, maxDelay)

	totalPkts := 1000
	reorderedCount := 0
	now := time.Now()

	for i := 0; i < totalPkts; i++ {
		if reorder.ShouldReorder(now, 1024, rng) {
			reorderedCount++
		}
	}

	actualRatio := float64(reorderedCount) / float64(totalPkts)
	expectedRatio := reorderProb
	tolerance := expectedRatio * 0.20 // ±20% tolerance

	if actualRatio < expectedRatio-tolerance || actualRatio > expectedRatio+tolerance {
		t.Errorf("Reorder ratio %.4f not within tolerance of expected %.4f (±%.4f)",
			actualRatio, expectedRatio, tolerance)
	}

	t.Logf("Reorder accuracy verified: %d/%d reordered (%.2f%%, expected %.2f%%)",
		reorderedCount, totalPkts, actualRatio*100, expectedRatio*100)
}

// TestProbabilisticReorder_DelayBounds verifies delay is within bounds.
func TestProbabilisticReorder_DelayBounds(t *testing.T) {
	seed := uint64(999)
	reorderProb := 1.0 // Always reorder for this test
	minDelay := 10 * time.Millisecond
	maxDelay := 50 * time.Millisecond

	rng := NewRNG(seed)
	reorder := NewProbabilisticReorder(reorderProb, minDelay, maxDelay)

	now := time.Now()
	for i := 0; i < 100; i++ {
		delay := reorder.ReorderDelay(now, 1024, rng)
		if delay < minDelay || delay > maxDelay {
			t.Errorf("Reorder delay %v out of bounds [%v, %v]", delay, minDelay, maxDelay)
		}
	}

	t.Log("Reorder delay bounds verified")
}

// TestLink_Reordering verifies that Link correctly applies reordering.
func TestLink_Reordering(t *testing.T) {
	seed := uint64(111)
	rng := NewRNG(seed)
	delay := 10 * time.Millisecond
	reorderProb := 0.20 // 20% reorder for clear signal
	minReorderDelay := 20 * time.Millisecond
	maxReorderDelay := 50 * time.Millisecond

	reorderModel := NewProbabilisticReorder(reorderProb, minReorderDelay, maxReorderDelay)
	link := NewLinkWithImpairments("test-link", delay, 0.0, 100, nil, reorderModel, rng)
	link.Start()
	defer link.Stop()

	// Send packets
	totalPkts := 100
	for i := 0; i < totalPkts; i++ {
		link.Send([]byte("test packet"))
	}

	// Wait for delivery
	time.Sleep(200 * time.Millisecond)

	stats := link.GetDetailedStats()

	// Some packets should be reordered
	if stats.ReorderedPkt == 0 {
		t.Error("Expected some packets to be reordered")
	}

	// Verify reorder ratio is approximately correct
	actualRatio := float64(stats.ReorderedPkt) / float64(totalPkts)
	expectedRatio := reorderProb
	tolerance := expectedRatio * 0.30 // ±30% tolerance (loose for small sample)

	if actualRatio < expectedRatio-tolerance || actualRatio > expectedRatio+tolerance {
		t.Errorf("Reorder ratio %.4f not within tolerance of expected %.4f",
			actualRatio, expectedRatio)
	}

	t.Logf("Link with reordering: %d/%d packets reordered (%.2f%%)",
		stats.ReorderedPkt, totalPkts, actualRatio*100)
}

// TestLink_ReorderingWithLoss verifies composition of loss and reordering.
func TestLink_ReorderingWithLoss(t *testing.T) {
	seed := uint64(222)
	rng := NewRNG(seed)
	delay := 10 * time.Millisecond

	// Loss model: 5% random loss
	lossModel := NewRandomLoss(0.05)

	// Reorder model: 10% reorder
	reorderModel := NewProbabilisticReorder(0.10, 20*time.Millisecond, 40*time.Millisecond)

	link := NewLinkWithImpairments("test-link", delay, 0.0, 100, lossModel, reorderModel, rng)
	link.Start()
	defer link.Stop()

	// Send packets
	totalPkts := 200
	for i := 0; i < totalPkts; i++ {
		link.Send([]byte("test packet"))
	}

	// Wait for delivery
	time.Sleep(300 * time.Millisecond)

	stats := link.GetDetailedStats()

	// Should have both loss and reordering
	if stats.LossDroppedPkt == 0 {
		t.Error("Expected some packets to be lost")
	}

	if stats.ReorderedPkt == 0 {
		t.Error("Expected some packets to be reordered")
	}

	lossRatio := float64(stats.LossDroppedPkt) / float64(totalPkts)
	reorderRatio := float64(stats.ReorderedPkt) / float64(totalPkts)

	t.Logf("Link with loss + reordering: loss=%.2f%%, reorder=%.2f%%",
		lossRatio*100, reorderRatio*100)
}

// TestNoReorder verifies no-op reorder model.
func TestNoReorder(t *testing.T) {
	seed := uint64(333)
	rng := NewRNG(seed)

	noReorder := NewNoReorder()
	now := time.Now()

	for i := 0; i < 100; i++ {
		if noReorder.ShouldReorder(now, 1024, rng) {
			t.Error("NoReorder should never reorder")
		}
		if delay := noReorder.ReorderDelay(now, 1024, rng); delay != 0 {
			t.Errorf("NoReorder should return 0 delay, got %v", delay)
		}
	}

	t.Log("NoReorder verified")
}
