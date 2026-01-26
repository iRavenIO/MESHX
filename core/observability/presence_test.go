package observability

import (
	"testing"
	"time"
)

func TestPresenceStore_RecordPresence(t *testing.T) {
	cfg := DefaultPresenceStoreConfig()
	cfg.WindowDuration = 1 * time.Minute
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x01}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	snapshot := ps.GetSnapshot()
	if len(snapshot) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(snapshot))
	}

	entry := snapshot[0]
	if entry.NodeID != nodeID {
		t.Errorf("wrong NodeID")
	}
	if entry.Role != RoleClient {
		t.Errorf("wrong role")
	}
	if entry.RegionOrASN != "us-west" {
		t.Errorf("wrong region")
	}
}

func TestPresenceStore_UpdateExisting(t *testing.T) {
	cfg := DefaultPresenceStoreConfig()
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x02}

	// First record
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)
	time.Sleep(10 * time.Millisecond)

	// Update
	ps.RecordPresence(nodeID, RoleClient, "us-east", 100, 1.0)

	snapshot := ps.GetSnapshot()
	if len(snapshot) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(snapshot))
	}

	entry := snapshot[0]
	if entry.RegionOrASN != "us-east" {
		t.Errorf("region not updated")
	}
	if entry.SRTTMsBucket != 100 {
		t.Errorf("SRTT not updated")
	}
}

func TestPresenceStore_TTLExpiration(t *testing.T) {
	cfg := DefaultPresenceStoreConfig()
	cfg.WindowDuration = 100 * time.Millisecond
	cfg.CleanupInterval = 50 * time.Millisecond
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x03}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	// Should be present
	snapshot := ps.GetSnapshot()
	if len(snapshot) != 1 {
		t.Fatalf("expected 1 entry immediately")
	}

	// Wait for expiration
	time.Sleep(200 * time.Millisecond)

	// Should be removed by cleanup
	snapshot = ps.GetSnapshot()
	if len(snapshot) != 0 {
		t.Errorf("expected 0 entries after expiration, got %d", len(snapshot))
	}
}

func TestPresenceStore_MaxNodesEviction(t *testing.T) {
	cfg := DefaultPresenceStoreConfig()
	cfg.MaxNodes = 10
	cfg.EvictionBatch = 2
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	// Add 11 nodes
	for i := 0; i < 11; i++ {
		nodeID := NodeID{byte(i)}
		ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)
		time.Sleep(1 * time.Millisecond) // Small delay for ordering
	}

	snapshot := ps.GetSnapshot()
	// Should evict 2 when adding 11th
	if len(snapshot) > 10 {
		t.Errorf("expected <= 10 entries, got %d", len(snapshot))
	}
}

func TestPresenceStore_BucketSRTT(t *testing.T) {
	tests := []struct {
		input    uint32
		expected uint32
	}{
		{0, 0},
		{5, 10},
		{15, 25},
		{30, 50},
		{75, 100},
		{150, 250},
		{400, 500},
		{1000, 500},
	}

	for _, tt := range tests {
		result := bucketSRTT(tt.input)
		if result != tt.expected {
			t.Errorf("bucketSRTT(%d) = %d, want %d", tt.input, result, tt.expected)
		}
	}
}

func TestPresenceStore_BucketLoss(t *testing.T) {
	tests := []struct {
		input    float64
		expected uint8
	}{
		{-1.0, 0}, // unknown
		{0.0, 1},  // 0-1%
		{0.5, 1},
		{1.0, 1},
		{1.5, 2}, // 1-5%
		{3.0, 2},
		{5.0, 2},
		{5.1, 3}, // >5%
		{10.0, 3},
	}

	for _, tt := range tests {
		result := bucketLoss(tt.input)
		if result != tt.expected {
			t.Errorf("bucketLoss(%f) = %d, want %d", tt.input, result, tt.expected)
		}
	}
}

func TestPresenceStore_GetStats(t *testing.T) {
	cfg := DefaultPresenceStoreConfig()
	cfg.WindowDuration = 1 * time.Minute
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	// Add some nodes
	for i := 0; i < 5; i++ {
		nodeID := NodeID{byte(i)}
		ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)
	}

	stats := ps.GetStats()
	if stats.TotalEntries != 5 {
		t.Errorf("expected 5 total entries, got %d", stats.TotalEntries)
	}
	if stats.WithinWindow != 5 {
		t.Errorf("expected 5 within window, got %d", stats.WithinWindow)
	}
	if stats.MemoryEstimate == 0 {
		t.Errorf("expected non-zero memory estimate")
	}
}

func TestPresenceStore_ConcurrentAccess(t *testing.T) {
	cfg := DefaultPresenceStoreConfig()
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	done := make(chan struct{})

	// Concurrent writes
	for i := 0; i < 10; i++ {
		go func(id byte) {
			nodeID := NodeID{id}
			for j := 0; j < 100; j++ {
				ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)
			}
			done <- struct{}{}
		}(byte(i))
	}

	// Concurrent reads
	for i := 0; i < 5; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				ps.GetSnapshot()
				ps.GetStats()
			}
			done <- struct{}{}
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 15; i++ {
		<-done
	}

	// Should not panic or deadlock
}

func TestPresenceStore_GetWindowBounds(t *testing.T) {
	cfg := DefaultPresenceStoreConfig()
	cfg.WindowDuration = 10 * time.Minute
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	start, end := ps.GetWindowBounds()

	// Window should be approximately 10 minutes
	duration := end.Sub(start)
	if duration < 9*time.Minute || duration > 11*time.Minute {
		t.Errorf("window duration %v not in expected range", duration)
	}

	// End should be now
	if time.Since(end) > 1*time.Second {
		t.Errorf("window end not recent: %v", end)
	}
}
