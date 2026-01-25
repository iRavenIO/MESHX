// Package dataplane implements Phase 1 Week 3: Happy Eyeballs++ Integration
package dataplane

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/multipath"
	"github.com/iRavenIO/MESHX/internal/transport"
	"go.uber.org/zap"
)

var (
	ErrNoCandidates      = errors.New("no connection candidates available")
	ErrConnectionTimeout = errors.New("connection timeout")
)

// ConnectionManager manages data-plane connections with transport racing
type ConnectionManager struct {
	mu sync.RWMutex

	handshakeManager *HandshakeManager
	pathCache        *multipath.EnhancedPathCache
	dialer           *transport.ParallelDialer
	logger           *zap.Logger

	// Connection tracking
	connections map[crypto.NodeID]net.Conn
	connMu      sync.RWMutex

	// Metrics
	connectAttempts   int
	connectSuccesses  int
	connectFailures   int
	avgConnectTime    time.Duration
	metricsMu         sync.RWMutex
}

// NewConnectionManager creates a new connection manager
func NewConnectionManager(
	handshakeManager *HandshakeManager,
	pathCache *multipath.EnhancedPathCache,
	logger *zap.Logger,
) *ConnectionManager {
	return &ConnectionManager{
		handshakeManager: handshakeManager,
		pathCache:        pathCache,
		dialer:           transport.NewParallelDialer(logger),
		logger:           logger,
		connections:      make(map[crypto.NodeID]net.Conn),
	}
}

// ConnectAndSetupFlow connects to exit node and sets up a flow
// Uses Happy Eyeballs++ with transport racing
func (cm *ConnectionManager) ConnectAndSetupFlow(
	ctx context.Context,
	exitNode crypto.NodeID,
	dest string,
	mode FlowMode,
) (*Flow, *ConnectionMetrics, error) {
	start := time.Now()

	// Generate connection candidates from path cache
	candidates := cm.generateCandidates(exitNode)
	if len(candidates) == 0 {
		return nil, nil, ErrNoCandidates
	}

	cm.logger.Debug("generated connection candidates",
		zap.Int("count", len(candidates)),
		zap.String("exit_node", exitNode.String()),
	)

	// Parallel dial with transport racing
	conn, winner, err := cm.dialer.DialParallel(ctx, candidates)
	if err != nil {
		cm.recordMetrics(false, time.Since(start))
		return nil, nil, fmt.Errorf("dial failed: %w", err)
	}

	cm.logger.Info("transport racing winner",
		zap.String("transport", winner.Transport.String()),
		zap.String("endpoint", winner.Endpoint),
		zap.Bool("zero_rtt", winner.ZeroRTT),
	)

	// Store connection
	cm.storeConnection(exitNode, conn)

	// Perform flow handshake
	flow, handshakeMetrics, err := cm.handshakeManager.InitiateHandshake(ctx, exitNode, dest, mode)
	if err != nil {
		conn.Close()
		cm.recordMetrics(false, time.Since(start))
		return nil, nil, fmt.Errorf("handshake failed: %w", err)
	}

	// Update path cache with RTT
	if handshakeMetrics.Success {
		// Find path ID from winner (simplified: use first path)
		paths := cm.pathCache.GetTopPathsEnhanced(exitNode, 1)
		if len(paths) > 0 {
			cm.pathCache.UpdateRTT(paths[0].Path.ID, handshakeMetrics.HandshakeDuration)
			cm.pathCache.RecordHandshakeResult(paths[0].Path.ID, true)
		}
	}

	connectTime := time.Since(start)
	cm.recordMetrics(true, connectTime)

	metrics := &ConnectionMetrics{
		ConnectTime:       connectTime,
		TransportUsed:     winner.Transport,
		Endpoint:          winner.Endpoint,
		ZeroRTT:           winner.ZeroRTT,
		HandshakeMetrics:  handshakeMetrics,
		CandidatesTriedCount: len(candidates),
	}

	return flow, metrics, nil
}

// generateCandidates generates connection candidates from path cache
// Implements Phase 1 Week 3: candidate generation strategy
func (cm *ConnectionManager) generateCandidates(exitNode crypto.NodeID) []*transport.DialCandidate {
	candidates := make([]*transport.DialCandidate, 0)

	// Get top paths from cache
	paths := cm.pathCache.GetTopPathsEnhanced(exitNode, 3) // Top 3 paths

	if len(paths) == 0 {
		// No cached paths, generate default candidate
		// In real implementation: use bootstrap info or discovery
		candidates = append(candidates, &transport.DialCandidate{
			Endpoint:  "127.0.0.1:8080", // Placeholder
			Transport: transport.TransportQUIC,
			Priority:  10,
			PathID:    "default",
			ZeroRTT:   true,
		})
		return candidates
	}

	// Generate candidates from cached paths
	for i, pathState := range paths {
		// Primary path: QUIC with 0-RTT
		if i == 0 {
			candidates = append(candidates, &transport.DialCandidate{
				Endpoint:  cm.pathToEndpoint(pathState.Path),
				Transport: transport.TransportQUIC,
				Priority:  1, // Highest priority
				PathID:    pathState.Path.ID.String(),
				ZeroRTT:   true,
			})
		} else {
			// Secondary paths: QUIC without 0-RTT (staggered)
			candidates = append(candidates, &transport.DialCandidate{
				Endpoint:  cm.pathToEndpoint(pathState.Path),
				Transport: transport.TransportQUIC,
				Priority:  i + 1,
				PathID:    pathState.Path.ID.String(),
				ZeroRTT:   false,
			})
		}

		// TCP fallback for each path (lower priority)
		candidates = append(candidates, &transport.DialCandidate{
			Endpoint:  cm.pathToEndpoint(pathState.Path),
			Transport: transport.TransportTCP,
			Priority:  10 + i, // Lower priority
			PathID:    pathState.Path.ID.String(),
			ZeroRTT:   false,
		})
	}

	return candidates
}

// pathToEndpoint converts a path to an endpoint string
// In real implementation: resolve exit node address
func (cm *ConnectionManager) pathToEndpoint(path *multipath.Path) string {
	// Placeholder: In real implementation, resolve exit node to IP:port
	// For now, use localhost with different ports
	return "127.0.0.1:8080"
}

// storeConnection stores a connection for an exit node
func (cm *ConnectionManager) storeConnection(exitNode crypto.NodeID, conn net.Conn) {
	cm.connMu.Lock()
	defer cm.connMu.Unlock()

	// Close old connection if exists
	if oldConn, exists := cm.connections[exitNode]; exists {
		oldConn.Close()
	}

	cm.connections[exitNode] = conn
}

// GetConnection retrieves a connection for an exit node
func (cm *ConnectionManager) GetConnection(exitNode crypto.NodeID) (net.Conn, bool) {
	cm.connMu.RLock()
	defer cm.connMu.RUnlock()

	conn, exists := cm.connections[exitNode]
	return conn, exists
}

// CloseConnection closes a connection to an exit node
func (cm *ConnectionManager) CloseConnection(exitNode crypto.NodeID) {
	cm.connMu.Lock()
	defer cm.connMu.Unlock()

	if conn, exists := cm.connections[exitNode]; exists {
		conn.Close()
		delete(cm.connections, exitNode)
	}
}

// CloseAll closes all connections
func (cm *ConnectionManager) CloseAll() {
	cm.connMu.Lock()
	defer cm.connMu.Unlock()

	for exitNode, conn := range cm.connections {
		conn.Close()
		delete(cm.connections, exitNode)
	}
}

// Metrics

// recordMetrics records connection metrics
func (cm *ConnectionManager) recordMetrics(success bool, duration time.Duration) {
	cm.metricsMu.Lock()
	defer cm.metricsMu.Unlock()

	cm.connectAttempts++
	if success {
		cm.connectSuccesses++

		// Update average connect time
		if cm.connectSuccesses == 1 {
			cm.avgConnectTime = duration
		} else {
			// EWMA: α=0.125
			alpha := 0.125
			cm.avgConnectTime = time.Duration(float64(cm.avgConnectTime)*(1-alpha) + float64(duration)*alpha)
		}
	} else {
		cm.connectFailures++
	}
}

// GetConnectionStats returns connection statistics
func (cm *ConnectionManager) GetConnectionStats() map[string]interface{} {
	cm.metricsMu.RLock()
	cm.connMu.RLock()
	defer cm.metricsMu.RUnlock()
	defer cm.connMu.RUnlock()

	successRate := 0.0
	if cm.connectAttempts > 0 {
		successRate = float64(cm.connectSuccesses) / float64(cm.connectAttempts)
	}

	return map[string]interface{}{
		"connect_attempts":      cm.connectAttempts,
		"connect_successes":     cm.connectSuccesses,
		"connect_failures":      cm.connectFailures,
		"success_rate":          successRate,
		"avg_connect_time_ms":   cm.avgConnectTime.Milliseconds(),
		"active_connections":    len(cm.connections),
	}
}

// ConnectionMetrics contains metrics for a connection attempt
type ConnectionMetrics struct {
	ConnectTime          time.Duration
	TransportUsed        transport.TransportType
	Endpoint             string
	ZeroRTT              bool
	HandshakeMetrics     *HandshakeMetrics
	CandidatesTriedCount int
}

// TransportPreference defines transport preference policy
type TransportPreference int

const (
	// PreferQUIC prefers QUIC, falls back to TCP after delay
	PreferQUIC TransportPreference = iota
	// PreferTCP prefers TCP (for degraded scenarios)
	PreferTCP
	// OnlyQUIC only attempts QUIC
	OnlyQUIC
	// OnlyTCP only attempts TCP
	OnlyTCP
)

// SetTransportPreference sets the transport preference policy
// Phase 1 Week 3: Dynamic transport selection based on conditions
func (cm *ConnectionManager) SetTransportPreference(pref TransportPreference) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	cm.logger.Info("transport preference changed",
		zap.Int("preference", int(pref)),
	)

	// In real implementation: adjust candidate generation based on preference
	// For now, this is a placeholder
}

// AdaptTransportPreference adapts transport preference based on failure patterns
// Phase 1 Week 3: Trigger 3 - QUIC fails 3 times → TCP-only for 2 minutes
func (cm *ConnectionManager) AdaptTransportPreference(recentFailures []transport.TransportType) {
	quicFailures := 0
	for _, t := range recentFailures {
		if t == transport.TransportQUIC {
			quicFailures++
		}
	}

	if quicFailures >= 3 {
		cm.logger.Warn("QUIC failing repeatedly, switching to TCP-only for 2 minutes",
			zap.Int("quic_failures", quicFailures),
		)
		cm.SetTransportPreference(OnlyTCP)

		// In real implementation: schedule timer to revert after 2 minutes
	}
}
