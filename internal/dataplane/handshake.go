// Package dataplane implements Phase 0 Week 2: Fast Handshake Baseline
package dataplane

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
	"golang.org/x/crypto/hkdf"
	"golang.org/x/crypto/sha3"
)

const (
	// Phase 0 Week 2: Handshake timing targets
	TargetTTFB_Cold = 200 * time.Millisecond // Target TTFB for cold start
	TargetTTFB_Warm = 50 * time.Millisecond  // Target TTFB for warm start (0-RTT)

	// Session ticket cache
	SessionTicketTTL      = 24 * time.Hour
	MaxSessionTickets     = 1000
	SessionTicketVersion  = 1
)

var (
	ErrSessionTicketExpired  = errors.New("session ticket expired")
	ErrSessionTicketInvalid  = errors.New("session ticket invalid")
	ErrHandshakeTimeout      = errors.New("handshake timeout")
)

// HandshakeMetrics tracks handshake performance
type HandshakeMetrics struct {
	TTFB              time.Duration // Time to first byte
	HandshakeDuration time.Duration // Total handshake time
	ZeroRTT           bool          // Was 0-RTT used?
	Success           bool          // Handshake succeeded?
	Timestamp         time.Time
}

// SessionTicket stores resumption data for 0-RTT handshakes
type SessionTicket struct {
	Version        uint32
	ExitNodeID     crypto.NodeID
	MasterSecret   []byte // 32 bytes
	IssuedAt       time.Time
	ExpiresAt      time.Time
	ClientEphPub   []byte // Reusable ephemeral public key
	ClientEphPriv  []byte // Reusable ephemeral private key
}

// HandshakeManager manages flow handshakes with 0-RTT support
type HandshakeManager struct {
	mu sync.RWMutex

	flowManager   *FlowManager
	localNode     crypto.NodeID
	identityKey   *crypto.IdentityKey
	logger        *zap.Logger

	// Session ticket cache for 0-RTT
	sessionTickets map[crypto.NodeID]*SessionTicket
	ticketsMu      sync.RWMutex

	// Metrics
	handshakeMetrics []HandshakeMetrics
	metricsMu        sync.RWMutex
}

// NewHandshakeManager creates a new handshake manager
func NewHandshakeManager(
	flowManager *FlowManager,
	localNode crypto.NodeID,
	identityKey *crypto.IdentityKey,
	logger *zap.Logger,
) *HandshakeManager {
	return &HandshakeManager{
		flowManager:      flowManager,
		localNode:        localNode,
		identityKey:      identityKey,
		logger:           logger,
		sessionTickets:   make(map[crypto.NodeID]*SessionTicket),
		handshakeMetrics: make([]HandshakeMetrics, 0, 1000),
	}
}

// InitiateHandshake initiates a flow handshake (client side)
// Attempts 0-RTT if session ticket exists, falls back to full handshake
func (hm *HandshakeManager) InitiateHandshake(
	ctx context.Context,
	exitNode crypto.NodeID,
	dest string,
	mode FlowMode,
) (*Flow, *HandshakeMetrics, error) {
	start := time.Now()

	// Check for session ticket (0-RTT)
	ticket := hm.getSessionTicket(exitNode)
	if ticket != nil && time.Now().Before(ticket.ExpiresAt) {
		hm.logger.Debug("attempting 0-RTT handshake",
			zap.String("exit_node", exitNode.String()),
		)

		flow, metrics, err := hm.initiateZeroRTT(ctx, exitNode, dest, mode, ticket)
		if err == nil {
			metrics.TTFB = time.Since(start)
			metrics.ZeroRTT = true
			metrics.Success = true
			metrics.Timestamp = time.Now()
			hm.recordMetrics(*metrics)

			hm.logger.Info("0-RTT handshake succeeded",
				zap.Duration("ttfb", metrics.TTFB),
				zap.Duration("duration", metrics.HandshakeDuration),
			)

			return flow, metrics, nil
		}

		// 0-RTT failed, fall back to full handshake
		hm.logger.Warn("0-RTT handshake failed, falling back to full handshake",
			zap.Error(err),
		)
	}

	// Full handshake (1-RTT)
	flow, metrics, err := hm.initiateFullHandshake(ctx, exitNode, dest, mode)
	if err != nil {
		metrics.Success = false
		hm.recordMetrics(*metrics)
		return nil, metrics, err
	}

	metrics.TTFB = time.Since(start)
	metrics.ZeroRTT = false
	metrics.Success = true
	metrics.Timestamp = time.Now()
	hm.recordMetrics(*metrics)

	hm.logger.Info("full handshake succeeded",
		zap.Duration("ttfb", metrics.TTFB),
		zap.Duration("duration", metrics.HandshakeDuration),
	)

	return flow, metrics, nil
}

// initiateZeroRTT performs a 0-RTT handshake using cached session ticket
func (hm *HandshakeManager) initiateZeroRTT(
	ctx context.Context,
	exitNode crypto.NodeID,
	dest string,
	mode FlowMode,
	ticket *SessionTicket,
) (*Flow, *HandshakeMetrics, error) {
	start := time.Now()

	// Create flow
	flow, err := hm.flowManager.CreateFlow(exitNode, dest, mode)
	if err != nil {
		return nil, &HandshakeMetrics{HandshakeDuration: time.Since(start)}, err
	}

	// Use cached master secret (0-RTT)
	if err := flow.SetE2EKeys(ticket.MasterSecret); err != nil {
		return nil, &HandshakeMetrics{HandshakeDuration: time.Since(start)}, err
	}

	// Build FlowSetup with cached ephemeral key (0-RTT indicator)
	setup := &FlowSetup{
		Proto:        1,
		FlowID:       flow.FlowID,
		ExitNodeID:   exitNode,
		Dest:         dest,
		Mode:         mode,
		ClientEphPub: ticket.ClientEphPub, // Reuse cached key
		SigClient:    nil,                 // Simplified: no signature
	}

	// In real implementation: send FlowSetup and wait for FlowSetupAck
	// For now, simulate instant success
	_ = setup

	flow.SetState(FlowStateActive)

	return flow, &HandshakeMetrics{
		HandshakeDuration: time.Since(start),
	}, nil
}

// initiateFullHandshake performs a full 1-RTT handshake
func (hm *HandshakeManager) initiateFullHandshake(
	ctx context.Context,
	exitNode crypto.NodeID,
	dest string,
	mode FlowMode,
) (*Flow, *HandshakeMetrics, error) {
	start := time.Now()

	// Create flow
	flow, err := hm.flowManager.CreateFlow(exitNode, dest, mode)
	if err != nil {
		return nil, &HandshakeMetrics{HandshakeDuration: time.Since(start)}, err
	}

	// Generate ephemeral X25519 key pair
	ephKeyPair, err := GenerateX25519KeyPair()
	if err != nil {
		return nil, &HandshakeMetrics{HandshakeDuration: time.Since(start)}, err
	}

	// Build FlowSetup
	setup := &FlowSetup{
		Proto:        1,
		FlowID:       flow.FlowID,
		ExitNodeID:   exitNode,
		Dest:         dest,
		Mode:         mode,
		ClientEphPub: ephKeyPair.PublicKey,
		SigClient:    nil, // Simplified: no signature
	}

	// In real implementation: send FlowSetup and wait for FlowSetupAck
	// Simulate FlowSetupAck
	exitEphPub := make([]byte, 32)
	if _, err := rand.Read(exitEphPub); err != nil {
		return nil, &HandshakeMetrics{HandshakeDuration: time.Since(start)}, err
	}

	ack := &FlowSetupAck{
		Proto:            1,
		FlowID:           flow.FlowID,
		ExitEphPub:       exitEphPub,
		RecvWindowChunks: 256,
		SigExit:          nil,
	}

	// Derive shared secret: DH(client_eph_priv, exit_eph_pub)
	sharedSecret, err := DeriveSharedSecret(ephKeyPair.PrivateKey, ack.ExitEphPub)
	if err != nil {
		return nil, &HandshakeMetrics{HandshakeDuration: time.Since(start)}, err
	}

	// Derive master key: HKDF-Expand(sharedSecret, "meshx-e2e-master", 32)
	masterKey, err := deriveE2EMasterKey(sharedSecret, flow.FlowID[:])
	if err != nil {
		return nil, &HandshakeMetrics{HandshakeDuration: time.Since(start)}, err
	}

	// Set E2E keys
	if err := flow.SetE2EKeys(masterKey); err != nil {
		return nil, &HandshakeMetrics{HandshakeDuration: time.Since(start)}, err
	}

	// Store session ticket for future 0-RTT
	hm.storeSessionTicket(exitNode, masterKey, ephKeyPair)

	flow.SetState(FlowStateActive)

	// Record handshake success
	_ = setup

	return flow, &HandshakeMetrics{
		HandshakeDuration: time.Since(start),
	}, nil
}

// AcceptHandshake accepts a flow handshake (exit side)
func (hm *HandshakeManager) AcceptHandshake(
	ctx context.Context,
	setup *FlowSetup,
) (*Flow, *FlowSetupAck, error) {
	start := time.Now()

	// Validate FlowSetup
	if setup.ExitNodeID != hm.localNode {
		return nil, nil, errors.New("exit node ID mismatch")
	}

	// Create flow
	flow := NewFlow(setup.FlowID, FlowRoleExit, hm.localNode, setup.Dest, setup.Mode)
	if err := hm.flowManager.AddFlow(flow); err != nil {
		return nil, nil, err
	}

	// Generate ephemeral key pair
	ephKeyPair, err := GenerateX25519KeyPair()
	if err != nil {
		return nil, nil, err
	}

	// Derive shared secret
	sharedSecret, err := DeriveSharedSecret(ephKeyPair.PrivateKey, setup.ClientEphPub)
	if err != nil {
		return nil, nil, err
	}

	// Derive master key
	masterKey, err := deriveE2EMasterKey(sharedSecret, flow.FlowID[:])
	if err != nil {
		return nil, nil, err
	}

	// Set E2E keys
	if err := flow.SetE2EKeys(masterKey); err != nil {
		return nil, nil, err
	}

	// Build FlowSetupAck
	ack := &FlowSetupAck{
		Proto:            1,
		FlowID:           flow.FlowID,
		ExitEphPub:       ephKeyPair.PublicKey,
		RecvWindowChunks: 256,
		SigExit:          nil,
	}

	flow.SetState(FlowStateActive)

	hm.logger.Info("handshake accepted",
		zap.String("flow_id", flowIDToString(flow.FlowID)),
		zap.Duration("duration", time.Since(start)),
	)

	return flow, ack, nil
}

// Session Ticket Management

// storeSessionTicket stores a session ticket for 0-RTT
func (hm *HandshakeManager) storeSessionTicket(
	exitNode crypto.NodeID,
	masterSecret []byte,
	ephKeyPair *X25519KeyPair,
) {
	hm.ticketsMu.Lock()
	defer hm.ticketsMu.Unlock()

	// Evict if at capacity
	if len(hm.sessionTickets) >= MaxSessionTickets {
		hm.evictOldestTicketLocked()
	}

	now := time.Now()
	ticket := &SessionTicket{
		Version:       SessionTicketVersion,
		ExitNodeID:    exitNode,
		MasterSecret:  make([]byte, 32),
		IssuedAt:      now,
		ExpiresAt:     now.Add(SessionTicketTTL),
		ClientEphPub:  ephKeyPair.PublicKey,
		ClientEphPriv: ephKeyPair.PrivateKey,
	}
	copy(ticket.MasterSecret, masterSecret)

	hm.sessionTickets[exitNode] = ticket

	hm.logger.Debug("session ticket stored",
		zap.String("exit_node", exitNode.String()),
		zap.Duration("ttl", SessionTicketTTL),
	)
}

// getSessionTicket retrieves a session ticket
func (hm *HandshakeManager) getSessionTicket(exitNode crypto.NodeID) *SessionTicket {
	hm.ticketsMu.RLock()
	defer hm.ticketsMu.RUnlock()

	ticket, exists := hm.sessionTickets[exitNode]
	if !exists {
		return nil
	}

	// Check expiration
	if time.Now().After(ticket.ExpiresAt) {
		return nil
	}

	return ticket
}

// evictOldestTicketLocked evicts the oldest ticket (must be called with lock held)
func (hm *HandshakeManager) evictOldestTicketLocked() {
	var oldestNode crypto.NodeID
	var oldestTime time.Time

	for nodeID, ticket := range hm.sessionTickets {
		if oldestTime.IsZero() || ticket.IssuedAt.Before(oldestTime) {
			oldestNode = nodeID
			oldestTime = ticket.IssuedAt
		}
	}

	if !oldestTime.IsZero() {
		delete(hm.sessionTickets, oldestNode)
	}
}

// EvictExpiredTickets removes expired session tickets
func (hm *HandshakeManager) EvictExpiredTickets() int {
	hm.ticketsMu.Lock()
	defer hm.ticketsMu.Unlock()

	evicted := 0
	now := time.Now()

	for nodeID, ticket := range hm.sessionTickets {
		if now.After(ticket.ExpiresAt) {
			delete(hm.sessionTickets, nodeID)
			evicted++
		}
	}

	return evicted
}

// Metrics Collection

// recordMetrics records handshake metrics
func (hm *HandshakeManager) recordMetrics(metrics HandshakeMetrics) {
	hm.metricsMu.Lock()
	defer hm.metricsMu.Unlock()

	hm.handshakeMetrics = append(hm.handshakeMetrics, metrics)

	// Keep last 1000 entries
	if len(hm.handshakeMetrics) > 1000 {
		hm.handshakeMetrics = hm.handshakeMetrics[len(hm.handshakeMetrics)-1000:]
	}
}

// GetHandshakeStats returns handshake statistics
func (hm *HandshakeManager) GetHandshakeStats() map[string]interface{} {
	hm.metricsMu.RLock()
	hm.ticketsMu.RLock()
	defer hm.metricsMu.RUnlock()
	defer hm.ticketsMu.RUnlock()

	if len(hm.handshakeMetrics) == 0 {
		return map[string]interface{}{
			"total_handshakes":   0,
			"session_tickets":    len(hm.sessionTickets),
		}
	}

	// Calculate statistics
	totalHandshakes := len(hm.handshakeMetrics)
	successfulHandshakes := 0
	zeroRTTHandshakes := 0
	var totalTTFB time.Duration
	var totalDuration time.Duration
	var zeroRTT_TTFB time.Duration
	var fullRTT_TTFB time.Duration
	zeroRTTCount := 0
	fullRTTCount := 0

	for _, m := range hm.handshakeMetrics {
		if m.Success {
			successfulHandshakes++
			totalTTFB += m.TTFB
			totalDuration += m.HandshakeDuration

			if m.ZeroRTT {
				zeroRTTHandshakes++
				zeroRTT_TTFB += m.TTFB
				zeroRTTCount++
			} else {
				fullRTT_TTFB += m.TTFB
				fullRTTCount++
			}
		}
	}

	avgTTFB := time.Duration(0)
	if successfulHandshakes > 0 {
		avgTTFB = totalTTFB / time.Duration(successfulHandshakes)
	}

	avgDuration := time.Duration(0)
	if successfulHandshakes > 0 {
		avgDuration = totalDuration / time.Duration(successfulHandshakes)
	}

	avg0RTT_TTFB := time.Duration(0)
	if zeroRTTCount > 0 {
		avg0RTT_TTFB = zeroRTT_TTFB / time.Duration(zeroRTTCount)
	}

	avg1RTT_TTFB := time.Duration(0)
	if fullRTTCount > 0 {
		avg1RTT_TTFB = fullRTT_TTFB / time.Duration(fullRTTCount)
	}

	successRate := 0.0
	if totalHandshakes > 0 {
		successRate = float64(successfulHandshakes) / float64(totalHandshakes)
	}

	zeroRTTRate := 0.0
	if successfulHandshakes > 0 {
		zeroRTTRate = float64(zeroRTTHandshakes) / float64(successfulHandshakes)
	}

	return map[string]interface{}{
		"total_handshakes":      totalHandshakes,
		"successful_handshakes": successfulHandshakes,
		"zero_rtt_handshakes":   zeroRTTHandshakes,
		"success_rate":          successRate,
		"zero_rtt_rate":         zeroRTTRate,
		"avg_ttfb_ms":           avgTTFB.Milliseconds(),
		"avg_duration_ms":       avgDuration.Milliseconds(),
		"avg_0rtt_ttfb_ms":      avg0RTT_TTFB.Milliseconds(),
		"avg_1rtt_ttfb_ms":      avg1RTT_TTFB.Milliseconds(),
		"session_tickets":       len(hm.sessionTickets),
	}
}

// Helper functions

// deriveE2EMasterKey derives E2E master key from shared secret
func deriveE2EMasterKey(sharedSecret, flowID []byte) ([]byte, error) {
	// HKDF-Expand(sharedSecret, info="meshx-e2e-master"||flowID, len=32)
	info := append([]byte("meshx-e2e-master"), flowID...)

	kdf := hkdf.New(sha3.New256, sharedSecret, nil, info)
	masterKey := make([]byte, 32)
	if _, err := kdf.Read(masterKey); err != nil {
		return nil, err
	}

	return masterKey, nil
}

// flowIDToString converts FlowID to hex string
func flowIDToString(flowID FlowID) string {
	return string(flowID[:])
}

// Uint32ToBytes converts uint32 to bytes
func Uint32ToBytes(n uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, n)
	return b
}

// BytesToUint32 converts bytes to uint32
func BytesToUint32(b []byte) uint32 {
	return binary.BigEndian.Uint32(b)
}
