package gossip

import (
	"testing"
	"time"
)

func TestBudgetEnforcer_PerNeighborLimit(t *testing.T) {
	config := BudgetConfig{
		PerNeighborBytesPerSec: 1000,   // 1 KB/s per neighbor
		GlobalBytesPerSec:      100000, // 100 KB/s global (not limiting)
	}

	enforcer := NewBudgetEnforcer(config)

	// Send 1000 bytes to neighbor1 (should succeed)
	if !enforcer.CanSend("neighbor1", 1000, P1) {
		t.Error("Expected first send to succeed within per-neighbor budget")
	}

	// Immediate second send to same neighbor (should fail - no refill yet)
	if enforcer.CanSend("neighbor1", 100, P1) {
		t.Error("Expected second send to fail (per-neighbor budget exhausted)")
	}

	// Send to different neighbor (should succeed - separate bucket)
	if !enforcer.CanSend("neighbor2", 1000, P1) {
		t.Error("Expected send to different neighbor to succeed")
	}
}

func TestBudgetEnforcer_GlobalLimit(t *testing.T) {
	config := BudgetConfig{
		PerNeighborBytesPerSec: 100000, // 100 KB/s per neighbor (not limiting)
		GlobalBytesPerSec:      1000,   // 1 KB/s global
	}

	enforcer := NewBudgetEnforcer(config)

	// Send 1000 bytes to neighbor1 (should succeed)
	if !enforcer.CanSend("neighbor1", 1000, P1) {
		t.Error("Expected first send to succeed within global budget")
	}

	// Send to different neighbor (should fail - global budget exhausted)
	if enforcer.CanSend("neighbor2", 100, P1) {
		t.Error("Expected send to neighbor2 to fail (global budget exhausted)")
	}
}

func TestBudgetEnforcer_P0BypassesLimits(t *testing.T) {
	config := BudgetConfig{
		PerNeighborBytesPerSec: 100,   // Very restrictive
		GlobalBytesPerSec:      100,   // Very restrictive
	}

	enforcer := NewBudgetEnforcer(config)

	// Exhaust budgets with P1 message
	enforcer.CanSend("neighbor1", 100, P1)

	// P0 should still be allowed (bypass budgets)
	if !enforcer.CanSend("neighbor1", 100, P0) {
		t.Error("Expected P0 to bypass budget limits")
	}

	// P1 should still be blocked
	if enforcer.CanSend("neighbor1", 100, P1) {
		t.Error("Expected P1 to be blocked after P0 bypass")
	}
}

func TestBudgetEnforcer_PriorityDropOrder(t *testing.T) {
	config := BudgetConfig{
		PerNeighborBytesPerSec: 100,
		GlobalBytesPerSec:      100,
	}

	enforcer := NewBudgetEnforcer(config)

	// Exhaust budget
	enforcer.CanSend("neighbor1", 100, P1)

	// Try sending P2 (should be dropped)
	enforcer.CanSend("neighbor1", 50, P2)

	// Try sending P1 (should be dropped)
	enforcer.CanSend("neighbor1", 50, P1)

	metrics := enforcer.GetMetrics()

	// Verify P2 and P1 were dropped
	if metrics.DroppedP2 == 0 {
		t.Error("Expected P2 to be dropped")
	}

	if metrics.DroppedP1 == 0 {
		t.Error("Expected P1 to be dropped")
	}

	// P0 should not be dropped
	if metrics.DroppedP0 > 0 {
		t.Error("Expected P0 to never be dropped")
	}
}

func TestBudgetEnforcer_Metrics(t *testing.T) {
	config := BudgetConfig{
		PerNeighborBytesPerSec: 100000,
		GlobalBytesPerSec:      100000,
	}

	enforcer := NewBudgetEnforcer(config)

	// Send some messages
	enforcer.CanSend("neighbor1", 1000, P0)
	enforcer.CanSend("neighbor2", 2000, P1)

	metrics := enforcer.GetMetrics()

	// Verify bytes sent
	expectedBytes := uint64(3000)
	if metrics.BytesSentTotal != expectedBytes {
		t.Errorf("Expected %d bytes sent, got %d", expectedBytes, metrics.BytesSentTotal)
	}
}

func TestTokenBucket_Refill(t *testing.T) {
	bucket := NewTokenBucket(1000, 1000) // 1000 bytes capacity, 1000 bytes/sec refill

	// Consume all tokens
	if !bucket.Allow(1000) {
		t.Error("Expected to consume 1000 tokens initially")
	}

	// Immediate second attempt should fail
	if bucket.Allow(100) {
		t.Error("Expected second attempt to fail (no refill yet)")
	}

	// Wait for refill (1 second)
	time.Sleep(1100 * time.Millisecond)

	// Should succeed after refill
	if !bucket.Allow(900) {
		t.Error("Expected to consume tokens after refill")
	}
}

func TestTokenBucket_PartialRefill(t *testing.T) {
	bucket := NewTokenBucket(1000, 1000) // 1000 bytes/sec refill

	// Consume all tokens
	bucket.Allow(1000)

	// Wait for partial refill (500ms = ~500 tokens)
	time.Sleep(550 * time.Millisecond)

	// Should be able to consume ~500 tokens
	if !bucket.Allow(400) {
		t.Error("Expected to consume tokens after partial refill")
	}

	// Should not be able to consume another 500 (only ~100 left)
	if bucket.Allow(200) {
		t.Error("Expected to fail consuming more than available after partial refill")
	}
}

func TestTokenBucket_CapacityLimit(t *testing.T) {
	bucket := NewTokenBucket(1000, 1000)

	// Don't consume any tokens, wait for over-refill
	time.Sleep(2 * time.Second)

	// Should not have more than capacity (1000)
	// Try to consume 1100 (should fail)
	if bucket.Allow(1100) {
		t.Error("Expected to fail consuming more than capacity")
	}

	// Should be able to consume exactly capacity
	if !bucket.Allow(1000) {
		t.Error("Expected to consume exactly capacity")
	}
}

func TestBudgetEnforcer_ManyNeighbors(t *testing.T) {
	config := BudgetConfig{
		PerNeighborBytesPerSec: 1000,   // 1 KB/s per neighbor
		GlobalBytesPerSec:      5000,   // 5 KB/s global
	}

	enforcer := NewBudgetEnforcer(config)

	// Send to 10 neighbors (each 500 bytes = 5000 total)
	successCount := 0
	for i := 0; i < 10; i++ {
		neighborID := string(rune('A' + i))
		if enforcer.CanSend(neighborID, 500, P1) {
			successCount++
		}
	}

	// Global budget is 5000, so exactly 10 neighbors × 500 bytes should succeed
	if successCount != 10 {
		t.Errorf("Expected exactly 10 neighbors to succeed, got %d", successCount)
	}

	// 11th neighbor should fail (global budget exhausted)
	if enforcer.CanSend("neighbor11", 500, P1) {
		t.Error("Expected 11th neighbor to fail (global budget exhausted)")
	}
}
