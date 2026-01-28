package node

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/metrics"
	"go.uber.org/zap"
)

// RecoveryManager orchestrates network recovery using Approach A + B.
//
// Approach B (Primary): Probe cached peers from persistent storage
// Approach A (Secondary): Request suggestions from authenticated neighbors
//
// Recovery activates when: peer_count < min_threshold AND seeds unreachable
// Recovery deactivates when: peer_count >= min_threshold
//
// Budget enforcement:
// - Max 10 connection attempts per cycle
// - Max 5 consecutive recovery cycles
// - Exponential backoff between cycles (2^n seconds, max 5 minutes)
type RecoveryManager struct {
	node              *Node
	peerCache         *PeerCache
	suggestionCache   *SuggestionCache
	protocol          *RecoveryProtocol
	logger            *zap.Logger

	// Configuration
	minPeerThreshold  int           // Trigger recovery below this
	checkInterval     time.Duration // How often to check if recovery needed
	maxCyclesPerRound int           // Max consecutive recovery cycles
	maxAttemptsPerCycle int         // Max connection attempts per cycle
	attemptTimeout    time.Duration // Timeout per connection attempt

	// State
	ctx               context.Context
	cancel            context.CancelFunc
	wg                sync.WaitGroup
	recoveryActive    atomic.Bool
	currentCycle      int
	consecutiveFails  int
	lastRecoveryTime  time.Time

	// Metrics
	totalAttempts     atomic.Int64
	successfulAttempts atomic.Int64
	failedAttempts    atomic.Int64
	recoveryRounds    atomic.Int64
}

// NewRecoveryManager creates a new recovery manager.
func NewRecoveryManager(
	node *Node,
	peerCache *PeerCache,
	suggestionCache *SuggestionCache,
	logger *zap.Logger,
) *RecoveryManager {
	ctx, cancel := context.WithCancel(context.Background())

	rm := &RecoveryManager{
		node:            node,
		peerCache:       peerCache,
		suggestionCache: suggestionCache,
		logger:          logger,
		ctx:             ctx,
		cancel:          cancel,

		// Defaults (overridable via config)
		minPeerThreshold:    3,
		checkInterval:       30 * time.Second,
		maxCyclesPerRound:   5,
		maxAttemptsPerCycle: 10,
		attemptTimeout:      10 * time.Second,
	}

	rm.protocol = NewRecoveryProtocol(node, suggestionCache, logger)

	return rm
}

// Run starts the recovery manager loop.
// This should be called in a goroutine from Node.Run().
func (rm *RecoveryManager) Run() {
	rm.wg.Add(1)
	defer rm.wg.Done()

	ticker := time.NewTicker(rm.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-rm.ctx.Done():
			rm.logger.Info("Recovery manager stopped")
			return

		case <-ticker.C:
			if rm.needsRecovery() {
				if !rm.recoveryActive.Load() {
					// Start new recovery round
					rm.startRecoveryRound()
				}
			} else {
				// Recovery not needed
				if rm.recoveryActive.Load() {
					rm.logger.Info("Recovery complete (sufficient peers)",
						zap.Int("peer_count", rm.node.GetPeerCount()))
					rm.recoveryActive.Store(false)
					rm.currentCycle = 0
					rm.consecutiveFails = 0
				}

				// Update peer cache with current connections
				rm.updatePeerCache()
			}
		}
	}
}

// Stop stops the recovery manager.
func (rm *RecoveryManager) Stop() {
	rm.cancel()
	rm.wg.Wait()
}

// needsRecovery checks if recovery should be activated.
func (rm *RecoveryManager) needsRecovery() bool {
	peerCount := rm.node.GetPeerCount()
	seedsReachable := rm.node.AnySeedReachable()

	// Trigger recovery if:
	// - Peer count below threshold
	// - No seeds reachable
	return peerCount < rm.minPeerThreshold && !seedsReachable
}

// startRecoveryRound starts a new recovery round.
func (rm *RecoveryManager) startRecoveryRound() {
	rm.recoveryActive.Store(true)
	rm.currentCycle = 0
	rm.lastRecoveryTime = time.Now()

	// METRIC: Recovery activated
	metrics.SetRecoveryActive(true)

	rm.logger.Info("Recovery round started",
		zap.Int("peer_count", rm.node.GetPeerCount()),
		zap.Int("threshold", rm.minPeerThreshold))

	rm.recoveryRounds.Add(1)

	// Start recovery goroutine
	rm.wg.Add(1)
	go rm.executeRecoveryRound()
}

// executeRecoveryRound executes a full recovery round (multiple cycles).
func (rm *RecoveryManager) executeRecoveryRound() {
	defer rm.wg.Done()

	for rm.currentCycle < rm.maxCyclesPerRound {
		// Check if recovery still needed
		if !rm.needsRecovery() {
			rm.logger.Info("Recovery no longer needed (mid-round)",
				zap.Int("peer_count", rm.node.GetPeerCount()))

			// METRIC: Recovery succeeded
			metrics.RecoveryAttempt("success")

			// METRIC: Recovery deactivated
			metrics.SetRecoveryActive(false)

			rm.recoveryActive.Store(false)
			return
		}

		// Execute recovery cycle
		success := rm.executeRecoveryCycle()

		rm.currentCycle++

		if success {
			rm.logger.Info("Recovery cycle succeeded",
				zap.Int("cycle", rm.currentCycle),
				zap.Int("peer_count", rm.node.GetPeerCount()))
			rm.consecutiveFails = 0

			// METRIC: Recovery succeeded
			metrics.RecoveryAttempt("success")

			// METRIC: Recovery deactivated
			metrics.SetRecoveryActive(false)

			rm.recoveryActive.Store(false)
			return
		}

		// Cycle failed
		rm.consecutiveFails++
		rm.logger.Warn("Recovery cycle failed",
			zap.Int("cycle", rm.currentCycle),
			zap.Int("consecutive_failures", rm.consecutiveFails))

		// Check if max cycles reached
		if rm.currentCycle >= rm.maxCyclesPerRound {
			rm.logger.Error("Recovery round exhausted (max cycles reached)",
				zap.Int("max_cycles", rm.maxCyclesPerRound),
				zap.Int("peer_count", rm.node.GetPeerCount()))

			// METRIC: Recovery failed
			metrics.RecoveryAttempt("failure")

			// METRIC: Recovery deactivated
			metrics.SetRecoveryActive(false)

			rm.recoveryActive.Store(false)
			return
		}

		// Exponential backoff before next cycle
		backoff := rm.calculateBackoff(rm.currentCycle)
		rm.logger.Info("Recovery cycle backoff",
			zap.Duration("wait", backoff),
			zap.Int("next_cycle", rm.currentCycle+1))

		select {
		case <-rm.ctx.Done():
			return
		case <-time.After(backoff):
			// Continue to next cycle
		}
	}

	// METRIC: Recovery failed (timeout)
	metrics.RecoveryAttempt("timeout")

	// METRIC: Recovery deactivated
	metrics.SetRecoveryActive(false)

	rm.recoveryActive.Store(false)
}

// executeRecoveryCycle executes a single recovery cycle (Approach B + A).
// Returns true if recovery succeeded (peer_count >= threshold).
func (rm *RecoveryManager) executeRecoveryCycle() bool {
	rm.logger.Info("Starting recovery cycle",
		zap.Int("cycle", rm.currentCycle+1),
		zap.Int("peer_count", rm.node.GetPeerCount()))

	// APPROACH B: Probe cached peers
	cachedSuccess := rm.approachB_ProbeCachedPeers()

	if cachedSuccess {
		// METRIC: Used cache approach
		metrics.RecoveryCycle("cache")
	}

	// Check if recovery complete
	if rm.node.GetPeerCount() >= rm.minPeerThreshold {
		rm.logger.Info("Recovery complete (Approach B succeeded)")
		return true
	}

	// APPROACH A: Request suggestions from neighbors
	suggestionSuccess := rm.approachA_RequestSuggestions()

	if suggestionSuccess {
		// METRIC: Used suggestion approach
		metrics.RecoveryCycle("suggestion")
	}

	// Check if recovery complete
	if rm.node.GetPeerCount() >= rm.minPeerThreshold {
		rm.logger.Info("Recovery complete (Approach A succeeded)")
		return true
	}

	// If both approaches were attempted, track as hybrid
	if cachedSuccess && suggestionSuccess {
		// METRIC: Used hybrid approach
		metrics.RecoveryCycle("hybrid")
	}

	return cachedSuccess || suggestionSuccess
}

// approachB_ProbeCachedPeers probes cached peers from persistent storage.
// Returns true if at least one connection succeeded.
func (rm *RecoveryManager) approachB_ProbeCachedPeers() bool {
	cachedPeers := rm.peerCache.GetAll()

	rm.logger.Debug("Approach B: Probing cached peers",
		zap.Int("cached_peer_count", len(cachedPeers)))

	if len(cachedPeers) == 0 {
		return false
	}

	successCount := 0
	attemptCount := 0

	for _, peer := range cachedPeers {
		// Check budget
		if attemptCount >= rm.maxAttemptsPerCycle {
			rm.logger.Debug("Approach B: Budget exhausted",
				zap.Int("attempts", attemptCount))
			break
		}

		// Skip if already connected
		if rm.node.HasPeer(peer.PeerID) {
			continue
		}

		// Attempt connection
		rm.logger.Debug("Approach B: Attempting connection to cached peer",
			zap.String("peer_id", formatNodeID(peer.PeerID)),
			zap.String("endpoint", peer.Endpoint))

		success := rm.attemptConnection(peer.PeerID, peer.Endpoint)
		attemptCount++

		if success {
			successCount++
			rm.successfulAttempts.Add(1)
			rm.suggestionCache.RecordSuccess(peer.PeerID)
		} else {
			rm.failedAttempts.Add(1)
		}

		// Check if recovery complete
		if rm.node.GetPeerCount() >= rm.minPeerThreshold {
			break
		}
	}

	rm.logger.Info("Approach B results",
		zap.Int("attempts", attemptCount),
		zap.Int("successes", successCount))

	return successCount > 0
}

// approachA_RequestSuggestions requests peer suggestions from neighbors.
// Returns true if suggestions were received and at least one connection succeeded.
func (rm *RecoveryManager) approachA_RequestSuggestions() bool {
	activePeers := rm.node.GetActivePeers()

	rm.logger.Debug("Approach A: Requesting suggestions from neighbors",
		zap.Int("neighbor_count", len(activePeers)))

	if len(activePeers) == 0 {
		return false
	}

	// Request suggestions from each neighbor
	for _, peerID := range activePeers {
		_, err := rm.protocol.SendRequestPeerSuggestions(peerID, 10)
		if err != nil {
			rm.logger.Debug("Failed to request suggestions",
				zap.String("peer_id", formatNodeID(peerID)),
				zap.Error(err))
			continue
		}
	}

	// Wait briefly for responses (5 seconds)
	time.Sleep(5 * time.Second)

	// Attempt connections to suggested peers
	suggestions := rm.suggestionCache.GetAll()

	rm.logger.Debug("Approach A: Attempting connections to suggested peers",
		zap.Int("suggestion_count", len(suggestions)))

	successCount := 0
	attemptCount := 0

	for _, suggestion := range suggestions {
		// Check budget
		if attemptCount >= rm.maxAttemptsPerCycle {
			rm.logger.Debug("Approach A: Budget exhausted",
				zap.Int("attempts", attemptCount))
			break
		}

		// Skip if already connected
		if rm.node.HasPeer(suggestion.PeerID) {
			continue
		}

		// Attempt connection
		rm.logger.Debug("Approach A: Attempting connection to suggested peer",
			zap.String("peer_id", formatNodeID(suggestion.PeerID)),
			zap.String("endpoint", suggestion.Endpoint),
			zap.String("suggested_by", formatNodeID(suggestion.SuggestedBy)))

		success := rm.attemptConnection(suggestion.PeerID, suggestion.Endpoint)
		attemptCount++

		if success {
			successCount++
			rm.successfulAttempts.Add(1)
			rm.suggestionCache.RecordSuccess(suggestion.PeerID)
		} else {
			rm.failedAttempts.Add(1)
			rm.suggestionCache.RecordFailure(suggestion.PeerID)
		}

		// Check if recovery complete
		if rm.node.GetPeerCount() >= rm.minPeerThreshold {
			break
		}
	}

	rm.logger.Info("Approach A results",
		zap.Int("attempts", attemptCount),
		zap.Int("successes", successCount))

	return successCount > 0
}

// attemptConnection attempts to connect to a peer.
//
// CRITICAL: This function MUST call PerformIdentityHandshake.
// No shortcuts or bypass paths allowed.
//
// Returns true if connection and handshake succeeded.
func (rm *RecoveryManager) attemptConnection(peerID gossip.NodeID, endpoint string) bool {
	rm.totalAttempts.Add(1)

	// METRIC: Budget consumed (attempts)
	metrics.RecoveryBudgetConsumed("attempts")

	// Create connection with timeout
	ctx, cancel := context.WithTimeout(rm.ctx, rm.attemptTimeout)
	defer cancel()

	// Connect to endpoint
	conn, err := rm.node.DialQUIC(ctx, endpoint)
	if err != nil {
		rm.logger.Debug("Connection failed",
			zap.String("peer_id", formatNodeID(peerID)),
			zap.String("endpoint", endpoint),
			zap.Error(err))

		// METRIC: Connection failed (timeout)
		metrics.RecoveryConnectionAttempt("failed_timeout")

		return false
	}

	// CRITICAL ENFORCEMENT POINT: PerformIdentityHandshake
	// This verifies certificate, derives session key, admits session
	session, verifiedPeerID, err := rm.node.PerformIdentityHandshake(conn)
	if err != nil {
		rm.logger.Debug("Handshake failed",
			zap.String("peer_id", formatNodeID(peerID)),
			zap.String("endpoint", endpoint),
			zap.Error(err))
		conn.CloseWithError(0, "handshake failed")

		// METRIC: Connection failed (handshake or cert issue)
		if strings.Contains(err.Error(), "certificate") {
			metrics.RecoveryConnectionAttempt("failed_cert")
		} else {
			metrics.RecoveryConnectionAttempt("failed_handshake")
		}

		return false
	}

	// Verify peer ID matches expected
	if verifiedPeerID != peerID {
		rm.logger.Warn("Peer ID mismatch",
			zap.String("expected", formatNodeID(peerID)),
			zap.String("actual", formatNodeID(verifiedPeerID)))
		session.Close()

		// METRIC: Connection failed (cert)
		metrics.RecoveryConnectionAttempt("failed_cert")

		return false
	}

	rm.logger.Info("Recovery connection succeeded",
		zap.String("peer_id", formatNodeID(peerID)),
		zap.String("endpoint", endpoint))

	// METRIC: Connection succeeded
	metrics.RecoveryConnectionAttempt("success")

	return true
}

// updatePeerCache updates the persistent peer cache with current connections.
// This is called during normal operation (not recovery) to keep cache fresh.
func (rm *RecoveryManager) updatePeerCache() {
	activePeers := rm.node.GetActivePeers()

	for _, peerID := range activePeers {
		// Get identity
		identity := rm.node.identityCache.Get(peerID)
		if identity == nil {
			continue
		}

		// Get endpoint
		endpoint := rm.node.GetPeerEndpoint(peerID)
		if endpoint == "" {
			continue
		}

		// Add to cache
		if err := rm.peerCache.Add(peerID, endpoint, identity.PublicKey); err != nil {
			rm.logger.Debug("Failed to update peer cache",
				zap.String("peer_id", formatNodeID(peerID)),
				zap.Error(err))
		}
	}

	// METRIC: Update cache size
	metrics.SetCacheSize("peer", rm.peerCache.Size())

	// Periodically save cache to disk (every 5 minutes)
	if time.Since(rm.lastRecoveryTime) > 5*time.Minute {
		if err := rm.peerCache.Save(); err != nil {
			rm.logger.Warn("Failed to save peer cache",
				zap.Error(err))
		}
	}
}

// calculateBackoff calculates exponential backoff duration.
// Formula: 2^cycle seconds, capped at 5 minutes.
func (rm *RecoveryManager) calculateBackoff(cycle int) time.Duration {
	// Exponential backoff: 2, 4, 8, 16, 32, 64, ... seconds
	seconds := 1 << uint(cycle) // 2^cycle

	// Cap at 5 minutes (300 seconds)
	if seconds > 300 {
		seconds = 300
	}

	return time.Duration(seconds) * time.Second
}

// GetMetrics returns recovery metrics.
func (rm *RecoveryManager) GetMetrics() RecoveryMetrics {
	return RecoveryMetrics{
		TotalAttempts:     rm.totalAttempts.Load(),
		SuccessfulAttempts: rm.successfulAttempts.Load(),
		FailedAttempts:    rm.failedAttempts.Load(),
		RecoveryRounds:    rm.recoveryRounds.Load(),
		RecoveryActive:    rm.recoveryActive.Load(),
		CurrentCycle:      rm.currentCycle,
	}
}

// RecoveryMetrics contains recovery statistics.
type RecoveryMetrics struct {
	TotalAttempts      int64
	SuccessfulAttempts int64
	FailedAttempts     int64
	RecoveryRounds     int64
	RecoveryActive     bool
	CurrentCycle       int
}
