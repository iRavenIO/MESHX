// Package transport implements Phase 1 roadmap: Happy Eyeballs++, Transport Racing, 0-RTT QUIC
package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

const (
	// Phase 1: Happy Eyeballs parameters
	HappyEyeballsStagger = 50 * time.Millisecond
	TCPFallbackDelay     = 200 * time.Millisecond
	DialTimeout          = 5 * time.Second

	// Phase 1: 0-RTT QUIC
	SessionTicketTTL    = 24 * time.Hour
	MaxSessionTickets   = 500
)

var (
	ErrNoValidCandidates = errors.New("no valid connection candidates")
	ErrAllDialsFailed    = errors.New("all dial attempts failed")
)

// DialCandidate represents a connection candidate
type DialCandidate struct {
	Endpoint    string
	Transport   TransportType
	Priority    int // Lower is better
	PathID      string
	ZeroRTT     bool // 0-RTT capable
}

// TransportType represents the transport protocol
type TransportType int

const (
	TransportQUIC TransportType = iota
	TransportTCP
)

func (tt TransportType) String() string {
	switch tt {
	case TransportQUIC:
		return "QUIC"
	case TransportTCP:
		return "TCP"
	default:
		return "Unknown"
	}
}

// dialResult represents the result of a dial attempt
type dialResult struct {
	conn      net.Conn
	candidate *DialCandidate
	err       error
	latency   time.Duration
}

// ParallelDialer implements Happy Eyeballs++ with transport racing
type ParallelDialer struct {
	logger *zap.Logger

	// 0-RTT session ticket cache
	sessionTickets    map[string]*SessionTicket
	sessionTicketsMu  sync.RWMutex

	// Metrics
	dialAttempts      map[string]int
	dialSuccesses     map[TransportType]int
	dialMetricsMu     sync.RWMutex
}

// SessionTicket stores QUIC session resumption data
type SessionTicket struct {
	Ticket     []byte
	ExitNodeID crypto.NodeID
	Endpoint   string
	IssuedAt   time.Time
	ExpiresAt  time.Time
}

// NewParallelDialer creates a new parallel dialer
func NewParallelDialer(logger *zap.Logger) *ParallelDialer {
	return &ParallelDialer{
		logger:         logger,
		sessionTickets: make(map[string]*SessionTicket),
		dialAttempts:   make(map[string]int),
		dialSuccesses:  make(map[TransportType]int),
	}
}

// DialParallel performs Happy Eyeballs++ parallel dialing
// Returns first successful connection, cancels losers
func (pd *ParallelDialer) DialParallel(ctx context.Context, candidates []*DialCandidate) (net.Conn, *DialCandidate, error) {
	if len(candidates) == 0 {
		return nil, nil, ErrNoValidCandidates
	}

	// Sort by priority
	pd.sortByPriority(candidates)

	pd.logger.Debug("starting parallel dial",
		zap.Int("candidates", len(candidates)),
	)

	// Result channels
	resultCh := make(chan *dialResult, len(candidates))
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup

	// Staggered dial attempts
	for i, candidate := range candidates {
		// Calculate stagger delay
		delay := time.Duration(i) * HappyEyeballsStagger

		wg.Add(1)
		go func(cand *DialCandidate, delay time.Duration) {
			defer wg.Done()

			// Wait for stagger delay
			if delay > 0 {
				select {
				case <-time.After(delay):
				case <-cancelCtx.Done():
					return
				}
			}

			// Attempt dial
			start := time.Now()
			conn, err := pd.dialSingle(cancelCtx, cand)
			latency := time.Since(start)

			// Send result
			select {
			case resultCh <- &dialResult{
				conn:      conn,
				candidate: cand,
				err:       err,
				latency:   latency,
			}:
			case <-cancelCtx.Done():
				if conn != nil {
					conn.Close()
				}
			}
		}(candidate, delay)
	}

	// Wait for first success or all failures
	go func() {
		wg.Wait()
		close(resultCh)
	}()

	var firstError error
	var bestResult *dialResult

	for result := range resultCh {
		pd.recordDialAttempt(result.candidate, result.err)

		if result.err != nil {
			if firstError == nil {
				firstError = result.err
			}
			pd.logger.Debug("dial attempt failed",
				zap.String("endpoint", result.candidate.Endpoint),
				zap.String("transport", result.candidate.Transport.String()),
				zap.Error(result.err),
			)
			continue
		}

		// Success! Cancel all other attempts
		pd.logger.Info("dial succeeded",
			zap.String("endpoint", result.candidate.Endpoint),
			zap.String("transport", result.candidate.Transport.String()),
			zap.Duration("latency", result.latency),
		)

		bestResult = result
		cancel() // Cancel remaining attempts
		break
	}

	if bestResult == nil {
		if firstError != nil {
			return nil, nil, fmt.Errorf("%w: %v", ErrAllDialsFailed, firstError)
		}
		return nil, nil, ErrAllDialsFailed
	}

	return bestResult.conn, bestResult.candidate, nil
}

// dialSingle attempts a single connection
func (pd *ParallelDialer) dialSingle(ctx context.Context, candidate *DialCandidate) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, DialTimeout)
	defer cancel()

	switch candidate.Transport {
	case TransportQUIC:
		return pd.dialQUIC(dialCtx, candidate)
	case TransportTCP:
		return pd.dialTCP(dialCtx, candidate)
	default:
		return nil, fmt.Errorf("unknown transport: %v", candidate.Transport)
	}
}

// dialQUIC attempts a QUIC connection (with 0-RTT if available)
func (pd *ParallelDialer) dialQUIC(ctx context.Context, candidate *DialCandidate) (net.Conn, error) {
	// Check for session ticket (0-RTT)
	if candidate.ZeroRTT {
		ticket := pd.getSessionTicket(candidate.Endpoint)
		if ticket != nil && time.Now().Before(ticket.ExpiresAt) {
			pd.logger.Debug("attempting 0-RTT QUIC connection",
				zap.String("endpoint", candidate.Endpoint),
			)
			// In real implementation: Use ticket for 0-RTT
		}
	}

	// Simplified: Use standard TCP dial as placeholder
	// Real implementation would use quic-go
	conn, err := net.DialTimeout("tcp", candidate.Endpoint, DialTimeout)
	if err != nil {
		return nil, fmt.Errorf("QUIC dial failed: %w", err)
	}

	return conn, nil
}

// dialTCP attempts a TCP connection
func (pd *ParallelDialer) dialTCP(ctx context.Context, candidate *DialCandidate) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", candidate.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("TCP dial failed: %w", err)
	}

	return conn, nil
}

// sortByPriority sorts candidates by priority (lower is better)
func (pd *ParallelDialer) sortByPriority(candidates []*DialCandidate) {
	// Simple bubble sort (good enough for small lists)
	for i := 0; i < len(candidates); i++ {
		for j := i + 1; j < len(candidates); j++ {
			if candidates[j].Priority < candidates[i].Priority {
				candidates[i], candidates[j] = candidates[j], candidates[i]
			}
		}
	}
}

// recordDialAttempt records dial metrics
func (pd *ParallelDialer) recordDialAttempt(candidate *DialCandidate, err error) {
	pd.dialMetricsMu.Lock()
	defer pd.dialMetricsMu.Unlock()

	pd.dialAttempts[candidate.PathID]++

	if err == nil {
		pd.dialSuccesses[candidate.Transport]++
	}
}

// Session Ticket Management (0-RTT QUIC)

// StoreSessionTicket stores a session ticket for 0-RTT
func (pd *ParallelDialer) StoreSessionTicket(exitNodeID crypto.NodeID, endpoint string, ticket []byte) {
	pd.sessionTicketsMu.Lock()
	defer pd.sessionTicketsMu.Unlock()

	key := pd.ticketKey(endpoint)

	// Evict LRU if full
	if len(pd.sessionTickets) >= MaxSessionTickets {
		pd.evictOldestTicketLocked()
	}

	pd.sessionTickets[key] = &SessionTicket{
		Ticket:     ticket,
		ExitNodeID: exitNodeID,
		Endpoint:   endpoint,
		IssuedAt:   time.Now(),
		ExpiresAt:  time.Now().Add(SessionTicketTTL),
	}

	pd.logger.Debug("stored session ticket",
		zap.String("endpoint", endpoint),
		zap.Duration("ttl", SessionTicketTTL),
	)
}

// getSessionTicket retrieves a session ticket
func (pd *ParallelDialer) getSessionTicket(endpoint string) *SessionTicket {
	pd.sessionTicketsMu.RLock()
	defer pd.sessionTicketsMu.RUnlock()

	key := pd.ticketKey(endpoint)
	return pd.sessionTickets[key]
}

// EvictExpiredTickets removes expired session tickets
func (pd *ParallelDialer) EvictExpiredTickets() int {
	pd.sessionTicketsMu.Lock()
	defer pd.sessionTicketsMu.Unlock()

	evicted := 0
	now := time.Now()

	for key, ticket := range pd.sessionTickets {
		if now.After(ticket.ExpiresAt) {
			delete(pd.sessionTickets, key)
			evicted++
		}
	}

	return evicted
}

// evictOldestTicketLocked evicts the oldest ticket (must be called with lock held)
func (pd *ParallelDialer) evictOldestTicketLocked() {
	var oldest string
	var oldestTime time.Time

	for key, ticket := range pd.sessionTickets {
		if oldestTime.IsZero() || ticket.IssuedAt.Before(oldestTime) {
			oldest = key
			oldestTime = ticket.IssuedAt
		}
	}

	if oldest != "" {
		delete(pd.sessionTickets, oldest)
	}
}

// ticketKey generates a cache key for session tickets
func (pd *ParallelDialer) ticketKey(endpoint string) string {
	return endpoint
}

// GetMetrics returns dial metrics
func (pd *ParallelDialer) GetMetrics() map[string]interface{} {
	pd.dialMetricsMu.RLock()
	pd.sessionTicketsMu.RLock()
	defer pd.dialMetricsMu.RUnlock()
	defer pd.sessionTicketsMu.RUnlock()

	totalAttempts := 0
	for _, count := range pd.dialAttempts {
		totalAttempts += count
	}

	return map[string]interface{}{
		"total_attempts":         totalAttempts,
		"quic_successes":         pd.dialSuccesses[TransportQUIC],
		"tcp_successes":          pd.dialSuccesses[TransportTCP],
		"session_tickets_cached": len(pd.sessionTickets),
	}
}
