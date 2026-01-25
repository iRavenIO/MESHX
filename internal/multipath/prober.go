// Package multipath implements Phase 2 roadmap: Proactive Path Probing
package multipath

import (
	"context"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

const (
	// Phase 2: Probing intervals
	ProbeIntervalNormal   = 30 * time.Second
	ProbeIntervalDegraded = 10 * time.Second
	ProbeTimeout          = 2 * time.Second

	// Probing strategy
	LightweightProbeSize = 64 // bytes
)

// ProbeResult represents the result of a path probe
type ProbeResult struct {
	PathID      PathID
	Success     bool
	RTT         time.Duration
	Timestamp   time.Time
	Error       error
}

// PathProber manages proactive path probing
type PathProber struct {
	mu sync.RWMutex

	pathCache *EnhancedPathCache
	logger    *zap.Logger

	// Probing state
	probeInterval time.Duration
	lastProbes    map[PathID]time.Time

	// Statistics
	totalProbes    int
	successfulProbes int
	failedProbes   int

	// Context for lifecycle
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewPathProber creates a new path prober
func NewPathProber(pathCache *EnhancedPathCache, logger *zap.Logger) *PathProber {
	ctx, cancel := context.WithCancel(context.Background())

	return &PathProber{
		pathCache:     pathCache,
		logger:        logger,
		probeInterval: ProbeIntervalNormal,
		lastProbes:    make(map[PathID]time.Time),
		ctx:           ctx,
		cancel:        cancel,
	}
}

// Start begins proactive probing
func (pp *PathProber) Start() {
	pp.wg.Add(1)
	go pp.probeLoop()
}

// Stop stops the prober
func (pp *PathProber) Stop() {
	pp.cancel()
	pp.wg.Wait()
}

// probeLoop runs the periodic probing loop
func (pp *PathProber) probeLoop() {
	defer pp.wg.Done()

	ticker := time.NewTicker(pp.probeInterval)
	defer ticker.Stop()

	for {
		select {
		case <-pp.ctx.Done():
			return
		case <-ticker.C:
			pp.probeAllPaths()
		}
	}
}

// probeAllPaths probes all cached paths
func (pp *PathProber) probeAllPaths() {
	// Get all paths from cache
	allPaths := pp.pathCache.GetTopPathsEnhanced(crypto.NodeID{}, 100) // Get all

	if len(allPaths) == 0 {
		return
	}

	pp.logger.Debug("probing paths",
		zap.Int("count", len(allPaths)),
	)

	// Probe each path in parallel
	var wg sync.WaitGroup
	for _, pathState := range allPaths {
		wg.Add(1)
		go func(ps *EnhancedPathState) {
			defer wg.Done()
			pp.probePath(ps.Path.ID)
		}(pathState)
	}

	wg.Wait()
}

// probePath probes a single path
func (pp *PathProber) probePath(pathID PathID) {
	pp.mu.Lock()
	lastProbe, exists := pp.lastProbes[pathID]
	pp.mu.Unlock()

	// Check if probe needed
	if exists && time.Since(lastProbe) < pp.probeInterval {
		return
	}

	// Perform probe
	start := time.Now()
	success, rtt := pp.sendProbe(pathID)

	pp.mu.Lock()
	pp.lastProbes[pathID] = time.Now()
	pp.totalProbes++
	if success {
		pp.successfulProbes++
	} else {
		pp.failedProbes++
	}
	pp.mu.Unlock()

	// Update path cache
	if success {
		pp.pathCache.UpdateRTT(pathID, rtt)
		pp.pathCache.RecordHandshakeResult(pathID, true)
	} else {
		pp.pathCache.RecordHandshakeResult(pathID, false)
	}

	pp.logger.Debug("path probe result",
		zap.String("path_id", pathID.String()),
		zap.Bool("success", success),
		zap.Duration("rtt", rtt),
		zap.Duration("elapsed", time.Since(start)),
	)
}

// sendProbe sends a lightweight probe packet
// In real implementation, this would send an ICMP echo or small QUIC packet
func (pp *PathProber) sendProbe(pathID PathID) (bool, time.Duration) {
	start := time.Now()

	// Simulated probe (in real implementation, send actual packet)
	// For now, simulate success with some randomness
	time.Sleep(10 * time.Millisecond) // Simulate network delay

	rtt := time.Since(start)
	success := true // Simplified: assume success

	return success, rtt
}

// SetInterval adjusts the probe interval (Phase 2: degrade to 10s when needed)
func (pp *PathProber) SetInterval(interval time.Duration) {
	pp.mu.Lock()
	defer pp.mu.Unlock()

	pp.probeInterval = interval
	pp.logger.Info("probe interval changed",
		zap.Duration("new_interval", interval),
	)
}

// AdaptInterval adapts probe interval based on network conditions
func (pp *PathProber) AdaptInterval(degraded bool) {
	if degraded {
		pp.SetInterval(ProbeIntervalDegraded)
	} else {
		pp.SetInterval(ProbeIntervalNormal)
	}
}

// GetStats returns probing statistics
func (pp *PathProber) GetStats() map[string]interface{} {
	pp.mu.RLock()
	defer pp.mu.RUnlock()

	successRate := 0.0
	if pp.totalProbes > 0 {
		successRate = float64(pp.successfulProbes) / float64(pp.totalProbes)
	}

	return map[string]interface{}{
		"total_probes":      pp.totalProbes,
		"successful_probes": pp.successfulProbes,
		"failed_probes":     pp.failedProbes,
		"success_rate":      successRate,
		"probe_interval":    pp.probeInterval,
		"paths_tracked":     len(pp.lastProbes),
	}
}
