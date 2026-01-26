package observability

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

func TestConvertLossBucketToFloat(t *testing.T) {
	tests := []struct {
		bucket   proto.LossBucket
		expected float64
	}{
		{proto.LossBucket_LOSS_BUCKET_0_1, 0.5},
		{proto.LossBucket_LOSS_BUCKET_1_5, 3.0},
		{proto.LossBucket_LOSS_BUCKET_GT_5, 7.5},
		{proto.LossBucket_LOSS_BUCKET_UNKNOWN, 0.0},
		{proto.LossBucket(99), 0.0}, // Unknown/invalid
	}

	for _, tt := range tests {
		result := convertLossBucketToFloat(tt.bucket)
		if result != tt.expected {
			t.Errorf("convertLossBucketToFloat(%v) = %f, want %f", tt.bucket, result, tt.expected)
		}
	}
}

func TestDefaultEndpointConfig(t *testing.T) {
	cfg := DefaultEndpointConfig()

	if cfg.Enabled {
		t.Error("expected default Enabled to be false")
	}

	if cfg.Address != "0.0.0.0:9443" {
		t.Errorf("expected default address 0.0.0.0:9443, got %s", cfg.Address)
	}

	if cfg.AuthType != "mtls" {
		t.Errorf("expected default auth type mtls, got %s", cfg.AuthType)
	}

	if !cfg.RequireClientCerts {
		t.Error("expected default RequireClientCerts to be true")
	}

	if cfg.RateLimitPerAdmin != 1*time.Minute {
		t.Errorf("expected default rate limit 1m, got %v", cfg.RateLimitPerAdmin)
	}

	if cfg.MaxWindowDuration != 10*time.Minute {
		t.Errorf("expected default max window 10m, got %v", cfg.MaxWindowDuration)
	}
}

func TestDefaultPollerConfig(t *testing.T) {
	cfg := DefaultPollerConfig()

	if cfg.PollInterval != 60*time.Second {
		t.Errorf("expected poll interval 60s, got %v", cfg.PollInterval)
	}

	if cfg.RequestTimeout != 3*time.Second {
		t.Errorf("expected request timeout 3s, got %v", cfg.RequestTimeout)
	}
}

func TestDefaultReportGeneratorConfig(t *testing.T) {
	cfg := DefaultReportGeneratorConfig()

	if cfg.MaxNodesPerReport != 5000 {
		t.Errorf("expected max nodes 5000, got %d", cfg.MaxNodesPerReport)
	}

	if cfg.MaxWindowDuration != 15*time.Minute {
		t.Errorf("expected max window 15m, got %v", cfg.MaxWindowDuration)
	}
}

func TestDefaultPresenceStoreConfig(t *testing.T) {
	cfg := DefaultPresenceStoreConfig()

	if cfg.WindowDuration != 10*time.Minute {
		t.Errorf("expected window duration 10m, got %v", cfg.WindowDuration)
	}

	if cfg.MaxNodes != 5000 {
		t.Errorf("expected max nodes 5000, got %d", cfg.MaxNodes)
	}

	if cfg.CleanupInterval != 1*time.Minute {
		t.Errorf("expected cleanup interval 1m, got %v", cfg.CleanupInterval)
	}

	if cfg.EvictionBatch != 100 {
		t.Errorf("expected eviction batch 100, got %d", cfg.EvictionBatch)
	}
}
