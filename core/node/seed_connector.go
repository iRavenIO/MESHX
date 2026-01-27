package node

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane/normalizer"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"go.uber.org/zap"
)

const (
	// MIN_SEED_SESSIONS is the minimum number of seed sessions to maintain
	MIN_SEED_SESSIONS = 1

	// Dial timing parameters
	SEED_MAINTENANCE_INTERVAL = 5 * time.Second
	DIAL_BASE_BACKOFF         = 1 * time.Second
	DIAL_MAX_BACKOFF          = 60 * time.Second
	DIAL_CONCURRENCY          = 2
	DIAL_TIMEOUT              = 10 * time.Second
)

// SeedConnector maintains persistent connections to configured seed nodes
type SeedConnector struct {
	node   *Node
	seeds  []bootstrap.SeedDescriptor
	logger *zap.Logger

	// State tracking
	mu              sync.RWMutex
	backoffs        map[string]time.Time // endpoint -> next dial time
	dialInProgress  map[string]bool      // endpoint -> is dialing
	activeSessions  map[string]bool      // endpoint -> has active session
	desiredSessions int

	// Lifecycle
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewSeedConnector creates a new seed connector
func NewSeedConnector(node *Node, seeds []bootstrap.SeedDescriptor, logger *zap.Logger) *SeedConnector {
	ctx, cancel := context.WithCancel(context.Background())

	desiredSessions := MIN_SEED_SESSIONS
	if len(seeds) < desiredSessions {
		desiredSessions = len(seeds)
	}

	return &SeedConnector{
		node:            node,
		seeds:           seeds,
		logger:          logger,
		backoffs:        make(map[string]time.Time),
		dialInProgress:  make(map[string]bool),
		activeSessions:  make(map[string]bool),
		desiredSessions: desiredSessions,
		ctx:             ctx,
		cancel:          cancel,
	}
}

// Start begins the seed connection maintenance loop
func (sc *SeedConnector) Start() error {
	sc.logger.Info("Starting seed connector",
		zap.Int("seed_count", len(sc.seeds)),
		zap.Int("desired_sessions", sc.desiredSessions))

	// Immediate first connection attempt to all seeds
	sc.wg.Add(1)
	go sc.initialConnect()

	// Start maintenance loop
	sc.wg.Add(1)
	go sc.maintenanceLoop()

	return nil
}

// Stop gracefully stops the seed connector
func (sc *SeedConnector) Stop() {
	sc.logger.Info("Stopping seed connector")
	sc.cancel()
	sc.wg.Wait()
	sc.logger.Info("Seed connector stopped")
}

// initialConnect attempts to connect to all seeds immediately on startup
func (sc *SeedConnector) initialConnect() {
	defer sc.wg.Done()

	// Randomize seed order
	shuffled := make([]bootstrap.SeedDescriptor, len(sc.seeds))
	copy(shuffled, sc.seeds)
	rand.Shuffle(len(shuffled), func(i, j int) {
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	})

	sc.logger.Info("Initial seed connection phase starting")

	// Dial all seeds with concurrency limit
	semaphore := make(chan struct{}, DIAL_CONCURRENCY)
	var wg sync.WaitGroup

	for _, seed := range shuffled {
		for _, endpoint := range seed.Endpoints {
			wg.Add(1)
			go func(ep string) {
				defer wg.Done()

				select {
				case <-sc.ctx.Done():
					return
				case semaphore <- struct{}{}:
					defer func() { <-semaphore }()

					sc.dialSeed(ep)
				}
			}(endpoint)
		}
	}

	wg.Wait()

	sc.mu.RLock()
	activeCount := len(sc.activeSessions)
	sc.mu.RUnlock()

	sc.logger.Info("Initial seed connection phase complete",
		zap.Int("active_sessions", activeCount),
		zap.Int("desired", sc.desiredSessions))
}

// maintenanceLoop periodically checks and maintains seed connections
func (sc *SeedConnector) maintenanceLoop() {
	defer sc.wg.Done()

	ticker := time.NewTicker(SEED_MAINTENANCE_INTERVAL)
	defer ticker.Stop()

	for {
		select {
		case <-sc.ctx.Done():
			return
		case <-ticker.C:
			sc.maintainSeeds()
		}
	}
}

// maintainSeeds ensures we have the desired number of seed sessions
func (sc *SeedConnector) maintainSeeds() {
	sc.mu.Lock()
	activeCount := len(sc.activeSessions)
	needed := sc.desiredSessions - activeCount
	sc.mu.Unlock()

	if needed <= 0 {
		// We have enough sessions
		return
	}

	sc.logger.Debug("Maintaining seed sessions",
		zap.Int("active", activeCount),
		zap.Int("desired", sc.desiredSessions),
		zap.Int("needed", needed))

	// Find seeds we're not connected to and can dial now
	candidates := make([]string, 0)

	for _, seed := range sc.seeds {
		for _, endpoint := range seed.Endpoints {
			sc.mu.RLock()
			isActive := sc.activeSessions[endpoint]
			isDialing := sc.dialInProgress[endpoint]
			nextDialTime := sc.backoffs[endpoint]
			sc.mu.RUnlock()

			if !isActive && !isDialing && time.Now().After(nextDialTime) {
				candidates = append(candidates, endpoint)
			}
		}
	}

	// Shuffle candidates
	rand.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})

	// Dial up to 'needed' candidates with concurrency limit
	dialCount := needed
	if dialCount > len(candidates) {
		dialCount = len(candidates)
	}

	semaphore := make(chan struct{}, DIAL_CONCURRENCY)
	var wg sync.WaitGroup

	for i := 0; i < dialCount; i++ {
		wg.Add(1)
		go func(endpoint string) {
			defer wg.Done()

			select {
			case <-sc.ctx.Done():
				return
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()

				sc.dialSeed(endpoint)
			}
		}(candidates[i])
	}

	wg.Wait()
}

// dialSeed attempts to dial a single seed endpoint
func (sc *SeedConnector) dialSeed(endpoint string) {
	// Mark as dialing
	sc.mu.Lock()
	if sc.dialInProgress[endpoint] {
		sc.mu.Unlock()
		return // Already dialing
	}
	sc.dialInProgress[endpoint] = true
	sc.mu.Unlock()

	defer func() {
		sc.mu.Lock()
		delete(sc.dialInProgress, endpoint)
		sc.mu.Unlock()
	}()

	sc.logger.Debug("Dialing seed", zap.String("endpoint", endpoint))

	// Create dial context with timeout
	dialCtx, cancel := context.WithTimeout(sc.ctx, DIAL_TIMEOUT)
	defer cancel()

	// Dial the seed
	conn, err := sc.node.transport.Dial(dialCtx, endpoint)
	if err != nil {
		sc.logger.Debug("Failed to dial seed",
			zap.String("endpoint", endpoint),
			zap.Error(err))

		// Schedule backoff
		sc.scheduleBackoff(endpoint, err)
		return
	}

	// Perform handshake
	sess, remoteNodeID, err := sc.node.PerformHandshake(conn)
	if err != nil {
		sc.logger.Debug("Seed handshake failed",
			zap.String("endpoint", endpoint),
			zap.Error(err))

		conn.CloseWithError(1, "handshake failed")
		sc.scheduleBackoff(endpoint, err)
		return
	}

	sc.logger.Info("Seed session established",
		zap.String("endpoint", endpoint),
		zap.String("remote_node", fmt.Sprintf("%x", remoteNodeID[:8])))

	// Mark as active
	sc.mu.Lock()
	sc.activeSessions[endpoint] = true
	delete(sc.backoffs, endpoint) // Clear backoff on success
	sc.mu.Unlock()

	// Register session with node
	sc.node.sessions.Store(remoteNodeID, sess)

	// Create dataplane adapter with bounded queue and default workers (4)
	baseAdapter := dataplane_adapter.NewQUICSessionIO(sess, sc.node.nodeID, remoteNodeID, 256, 0, sc.logger)

	// Wrap adapter with traffic normalizer if enabled
	var adapter dataplane_adapter.SessionIO = baseAdapter
	if sc.node.config.NormalizerEnabled {
		normCfg := sc.node.getNormalizerConfig()
		norm, err := normalizer.New(baseAdapter, remoteNodeID, normCfg, sc.logger)
		if err != nil {
			sc.logger.Error("Failed to create normalizer for seed session",
				zap.Error(err))
		} else {
			adapter = norm
			sc.logger.Debug("Enabled traffic normalizer for seed session",
				zap.String("remote", fmt.Sprintf("%x", remoteNodeID[:8])),
				zap.String("profile", sc.node.config.NormalizerProfile))
		}
	}

	sc.node.sessionAdapters.Store(remoteNodeID, adapter)

	// Register chunk handler
	baseAdapter.OnChunk(func(from gossip.NodeID, chunk *proto.Chunk) {
		sc.node.handleIncomingChunk(from, chunk)
	})

	// For relay nodes: register this session as a potential next-hop for forwarding
	if sc.node.config.Role == NodeRoleRelay && sc.node.relayForwarder != nil {
		var token [16]byte
		copy(token[:], remoteNodeID[:16])
		sc.node.relayForwarder.RegisterNextHop(token[:], adapter)
		sc.logger.Debug("Registered next-hop route for seed",
			zap.String("token", fmt.Sprintf("%x", token[:8])),
			zap.String("remote", fmt.Sprintf("%x", remoteNodeID[:8])))
	}

	// Start receive loop for this session
	sc.node.wg.Add(1)
	go func() {
		defer func() {
			// Mark as inactive when session ends
			sc.mu.Lock()
			delete(sc.activeSessions, endpoint)
			sc.mu.Unlock()

			sc.logger.Info("Seed session ended, will reconnect",
				zap.String("endpoint", endpoint))
		}()

		sc.node.receiveLoop(sess, remoteNodeID, baseAdapter)
	}()
}

// scheduleBackoff calculates and stores the next dial time for a failed seed
func (sc *SeedConnector) scheduleBackoff(endpoint string, err error) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	// Get current backoff count (how many times we've failed)
	backoffCount := 0
	if lastBackoff, exists := sc.backoffs[endpoint]; exists {
		// Approximate backoff count from last backoff time
		elapsed := time.Since(lastBackoff)
		if elapsed > 0 {
			backoffCount = int(math.Log2(float64(elapsed/DIAL_BASE_BACKOFF))) + 1
		}
	}

	// Calculate exponential backoff with cap
	backoffDuration := DIAL_BASE_BACKOFF * time.Duration(math.Pow(2, float64(backoffCount)))
	if backoffDuration > DIAL_MAX_BACKOFF {
		backoffDuration = DIAL_MAX_BACKOFF
	}

	// Add jitter (±25%)
	jitter := time.Duration(rand.Int63n(int64(backoffDuration / 2)))
	backoffDuration = backoffDuration - backoffDuration/4 + jitter

	nextDialTime := time.Now().Add(backoffDuration)
	sc.backoffs[endpoint] = nextDialTime

	sc.logger.Debug("Scheduled seed backoff",
		zap.String("endpoint", endpoint),
		zap.Duration("backoff", backoffDuration),
		zap.Time("next_dial", nextDialTime))
}

// GetStats returns seed connector statistics
func (sc *SeedConnector) GetStats() SeedConnectorStats {
	sc.mu.RLock()
	defer sc.mu.RUnlock()

	return SeedConnectorStats{
		ActiveSessions: len(sc.activeSessions),
		DialInProgress: len(sc.dialInProgress),
		Desired:        sc.desiredSessions,
	}
}

// SeedConnectorStats holds statistics for the seed connector
type SeedConnectorStats struct {
	ActiveSessions int
	DialInProgress int
	Desired        int
}

// HasSeedSession returns true if we have at least one active seed session
func (sc *SeedConnector) HasSeedSession() bool {
	sc.mu.RLock()
	defer sc.mu.RUnlock()
	return len(sc.activeSessions) > 0
}

// WaitForSeeds waits until at least one seed session is established or timeout
func (sc *SeedConnector) WaitForSeeds(ctx context.Context, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		if sc.HasSeedSession() {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for seed sessions")
		case <-ticker.C:
			// Continue checking
		}
	}
}
