package provider

import (
	"testing"
	"time"
)

func TestCapabilitiesCache_GetSet(t *testing.T) {
	cache := NewCapabilitiesCache(5 * time.Minute)

	// Initially empty
	if got := cache.Get("account-1"); got != nil {
		t.Errorf("expected nil for missing entry, got %v", got)
	}

	// Set and retrieve
	caps := &Capabilities{
		AccountID: "account-1",
		Regions: []Region{
			{Slug: "nyc1", Name: "New York 1", Available: true},
		},
		FetchedAt: time.Now(),
	}
	cache.Set("account-1", caps)

	got := cache.Get("account-1")
	if got == nil {
		t.Fatal("expected cached entry, got nil")
	}
	if got.AccountID != "account-1" {
		t.Errorf("expected account-1, got %s", got.AccountID)
	}
	if len(got.Regions) != 1 {
		t.Errorf("expected 1 region, got %d", len(got.Regions))
	}
}

func TestCapabilitiesCache_Expiration(t *testing.T) {
	// Use very short TTL for testing
	cache := NewCapabilitiesCache(10 * time.Millisecond)

	caps := &Capabilities{
		AccountID: "account-1",
		FetchedAt: time.Now(),
	}
	cache.Set("account-1", caps)

	// Should be available immediately
	if got := cache.Get("account-1"); got == nil {
		t.Error("expected cached entry immediately after set")
	}

	// Wait for expiration
	time.Sleep(15 * time.Millisecond)

	// Should be expired
	if got := cache.Get("account-1"); got != nil {
		t.Error("expected nil after expiration")
	}
}

func TestCapabilitiesCache_Invalidate(t *testing.T) {
	cache := NewCapabilitiesCache(5 * time.Minute)

	caps := &Capabilities{
		AccountID: "account-1",
		FetchedAt: time.Now(),
	}
	cache.Set("account-1", caps)

	// Verify it's cached
	if got := cache.Get("account-1"); got == nil {
		t.Fatal("expected cached entry")
	}

	// Invalidate
	cache.Invalidate("account-1")

	// Should be gone
	if got := cache.Get("account-1"); got != nil {
		t.Error("expected nil after invalidation")
	}
}

func TestCapabilitiesCache_InvalidateAll(t *testing.T) {
	cache := NewCapabilitiesCache(5 * time.Minute)

	cache.Set("account-1", &Capabilities{AccountID: "account-1", FetchedAt: time.Now()})
	cache.Set("account-2", &Capabilities{AccountID: "account-2", FetchedAt: time.Now()})
	cache.Set("account-3", &Capabilities{AccountID: "account-3", FetchedAt: time.Now()})

	if cache.Size() != 3 {
		t.Errorf("expected 3 entries, got %d", cache.Size())
	}

	cache.InvalidateAll()

	if cache.Size() != 0 {
		t.Errorf("expected 0 entries after InvalidateAll, got %d", cache.Size())
	}
}

func TestCapabilitiesCache_MaxEntries(t *testing.T) {
	cache := NewCapabilitiesCache(5 * time.Minute)

	// Fill cache to max
	for i := 0; i < MaxCacheEntries+5; i++ {
		accountID := string(rune('a' + i))
		cache.Set(accountID, &Capabilities{AccountID: accountID, FetchedAt: time.Now()})
	}

	// Should not exceed max entries
	if cache.Size() > MaxCacheEntries {
		t.Errorf("cache size %d exceeds max %d", cache.Size(), MaxCacheEntries)
	}
}

func TestCapabilitiesCache_SetError(t *testing.T) {
	cache := NewCapabilitiesCache(5 * time.Minute)

	// Set an error
	cache.SetError("account-1", ErrTokenMissing)

	// Should be stored
	if cache.Size() != 1 {
		t.Errorf("expected 1 entry, got %d", cache.Size())
	}

	// GetLastError should return the error message
	if got := cache.GetLastError("account-1"); got == "" {
		t.Error("expected error message, got empty string")
	}
}

func TestCapabilities_IsExpired(t *testing.T) {
	tests := []struct {
		name      string
		fetchedAt time.Time
		ttl       time.Duration
		expected  bool
	}{
		{
			name:      "not expired",
			fetchedAt: time.Now(),
			ttl:       5 * time.Minute,
			expected:  false,
		},
		{
			name:      "expired",
			fetchedAt: time.Now().Add(-10 * time.Minute),
			ttl:       5 * time.Minute,
			expected:  true,
		},
		{
			name:      "just before boundary",
			fetchedAt: time.Now().Add(-4 * time.Minute),
			ttl:       5 * time.Minute,
			expected:  false, // 4 minutes ago, TTL is 5 minutes - not expired
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caps := &Capabilities{FetchedAt: tt.fetchedAt}
			if got := caps.IsExpired(tt.ttl); got != tt.expected {
				t.Errorf("IsExpired() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestCapabilitiesCache_Concurrency(t *testing.T) {
	cache := NewCapabilitiesCache(5 * time.Minute)

	done := make(chan bool)

	// Concurrent writers
	for i := 0; i < 10; i++ {
		go func(id int) {
			accountID := string(rune('a' + id))
			for j := 0; j < 100; j++ {
				cache.Set(accountID, &Capabilities{AccountID: accountID, FetchedAt: time.Now()})
				cache.Get(accountID)
				if j%10 == 0 {
					cache.Invalidate(accountID)
				}
			}
			done <- true
		}(i)
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	// Should complete without panics or data races
}
