package node

import (
	"crypto/rand"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"go.uber.org/zap"
)

// RecoveryProtocol handles peer suggestion messages (Approach A).
//
// Security: ALL message handlers enforce:
// - Active session required (SessionGuard.CheckSession)
// - Rate limiting (per peer)
// - Bounded responses (max 10 suggestions)
// - Timestamp validation (reject stale messages)
type RecoveryProtocol struct {
	node              *Node
	suggestionCache   *SuggestionCache
	logger            *zap.Logger
}

// NewRecoveryProtocol creates a new recovery protocol handler.
func NewRecoveryProtocol(node *Node, suggestionCache *SuggestionCache, logger *zap.Logger) *RecoveryProtocol {
	return &RecoveryProtocol{
		node:            node,
		suggestionCache: suggestionCache,
		logger:          logger,
	}
}

// HandleRequestPeerSuggestions processes a peer suggestion request.
//
// Enforcement:
// 1. Session validity (SessionGuard.CheckSession)
// 2. Rate limiting (5 requests per minute per peer)
// 3. Timestamp validation (reject if >5 minutes old)
// 4. Response size capping (max 10 suggestions)
//
// CRITICAL: This handler MUST reject requests from unauthenticated peers.
func (rp *RecoveryProtocol) HandleRequestPeerSuggestions(senderID gossip.NodeID, requestData []byte) error {
	// ENFORCEMENT POINT 1: Check session validity
	if !rp.node.EnforcementEnabled() {
		rp.logger.Warn("Recovery protocol requires session enforcement")
		return fmt.Errorf("session enforcement not enabled")
	}

	decision := rp.node.sessionGuard.CheckSession(senderID)
	if decision != AdmitSession {
		rp.logger.Debug("Rejected suggestion request from unauthenticated peer",
			zap.String("sender", formatNodeID(senderID)),
			zap.String("reason", decision.String()))
		return fmt.Errorf("session check failed: %s", decision)
	}

	// ENFORCEMENT POINT 2: Rate limiting
	if !rp.suggestionCache.CanRequest(senderID) {
		rp.logger.Debug("Rejected suggestion request: rate limit exceeded",
			zap.String("sender", formatNodeID(senderID)))
		return fmt.Errorf("rate limit exceeded")
	}

	// Deserialize request
	request, err := DeserializeRequestPeerSuggestions(requestData)
	if err != nil {
		return fmt.Errorf("failed to deserialize request: %w", err)
	}

	// ENFORCEMENT POINT 3: Timestamp validation
	now := time.Now()
	if now.Sub(request.Timestamp) > 5*time.Minute {
		rp.logger.Debug("Rejected stale suggestion request",
			zap.String("sender", formatNodeID(senderID)),
			zap.Duration("age", now.Sub(request.Timestamp)))
		return fmt.Errorf("stale request (>5 minutes old)")
	}

	// Build response
	suggestions := rp.buildSuggestionResponse(senderID, request.MaxResults)

	response := &ProvidePeerSuggestions{
		RequestID:   request.RequestID,
		Suggestions: suggestions,
		Timestamp:   now,
	}

	responseData, err := response.Serialize()
	if err != nil {
		return fmt.Errorf("failed to serialize response: %w", err)
	}

	// Send encrypted response
	if err := rp.sendEncryptedMessage(senderID, responseData); err != nil {
		return fmt.Errorf("failed to send response: %w", err)
	}

	rp.logger.Debug("Provided peer suggestions",
		zap.String("recipient", formatNodeID(senderID)),
		zap.Int("count", len(suggestions)))

	return nil
}

// HandleProvidePeerSuggestions processes a peer suggestion response.
//
// Enforcement:
// 1. Session validity (SessionGuard.CheckSession)
// 2. Timestamp validation (reject if >5 minutes old)
// 3. Count validation (reject if >10 suggestions)
// 4. Suggestion validation (TTL, expiry)
func (rp *RecoveryProtocol) HandleProvidePeerSuggestions(senderID gossip.NodeID, responseData []byte) error {
	// ENFORCEMENT POINT 1: Check session validity
	if !rp.node.EnforcementEnabled() {
		return fmt.Errorf("session enforcement not enabled")
	}

	decision := rp.node.sessionGuard.CheckSession(senderID)
	if decision != AdmitSession {
		rp.logger.Debug("Rejected suggestion response from unauthenticated peer",
			zap.String("sender", formatNodeID(senderID)),
			zap.String("reason", decision.String()))
		return fmt.Errorf("session check failed: %s", decision)
	}

	// Deserialize response
	response, err := DeserializeProvidePeerSuggestions(responseData)
	if err != nil {
		return fmt.Errorf("failed to deserialize response: %w", err)
	}

	// ENFORCEMENT POINT 2: Timestamp validation
	now := time.Now()
	if now.Sub(response.Timestamp) > 5*time.Minute {
		rp.logger.Debug("Rejected stale suggestion response",
			zap.String("sender", formatNodeID(senderID)),
			zap.Duration("age", now.Sub(response.Timestamp)))
		return fmt.Errorf("stale response (>5 minutes old)")
	}

	// ENFORCEMENT POINT 3: Count validation
	if len(response.Suggestions) > 10 {
		rp.logger.Warn("Rejected oversized suggestion response",
			zap.String("sender", formatNodeID(senderID)),
			zap.Int("count", len(response.Suggestions)))
		return fmt.Errorf("too many suggestions: %d (max 10)", len(response.Suggestions))
	}

	// Add suggestions to cache
	accepted := 0
	for _, suggestion := range response.Suggestions {
		// Validate suggestion
		if !suggestion.IsValid(now) {
			rp.logger.Debug("Rejected invalid suggestion",
				zap.String("peer_id", formatNodeID(suggestion.PeerID)))
			continue
		}

		// Skip self
		if suggestion.PeerID == rp.node.GetNodeID() {
			continue
		}

		// Skip already connected peers
		if rp.node.HasPeer(suggestion.PeerID) {
			continue
		}

		// Add to cache
		if err := rp.suggestionCache.Add(suggestion); err != nil {
			rp.logger.Debug("Failed to add suggestion to cache",
				zap.String("peer_id", formatNodeID(suggestion.PeerID)),
				zap.Error(err))
			continue
		}

		accepted++
	}

	rp.logger.Debug("Received peer suggestions",
		zap.String("sender", formatNodeID(senderID)),
		zap.Int("total", len(response.Suggestions)),
		zap.Int("accepted", accepted))

	return nil
}

// buildSuggestionResponse builds a suggestion response from known peers.
//
// Selection criteria:
// - Active in last 10 minutes (recent activity)
// - Has valid session
// - Exclude requester
// - Bounded to maxResults (capped at 10)
func (rp *RecoveryProtocol) buildSuggestionResponse(requesterID gossip.NodeID, maxResults int) []*PeerSuggestion {
	// Cap maxResults
	if maxResults <= 0 || maxResults > 10 {
		maxResults = 10
	}

	now := time.Now()
	suggestions := make([]*PeerSuggestion, 0, maxResults)

	// Get active peers
	activePeers := rp.node.GetActivePeers()

	for _, peerID := range activePeers {
		// Skip requester
		if peerID == requesterID {
			continue
		}

		// Check if we have identity for this peer
		identity := rp.node.identityCache.Get(peerID)
		if identity == nil {
			continue
		}

		// Check recent activity (last 10 minutes)
		session := rp.node.sessionGuard.GetSession(peerID)
		if session == nil {
			continue
		}

		if now.Sub(session.LastActivity) > 10*time.Minute {
			continue
		}

		// Get endpoint
		endpoint := rp.node.GetPeerEndpoint(peerID)
		if endpoint == "" {
			continue
		}

		// Create suggestion
		suggestion := NewPeerSuggestion(
			identity,
			endpoint,
			rp.node.GetNodeID(),
			1*time.Hour, // Suggestion TTL
		)

		suggestions = append(suggestions, suggestion)

		// Stop when we have enough
		if len(suggestions) >= maxResults {
			break
		}
	}

	return suggestions
}

// SendRequestPeerSuggestions sends a suggestion request to a peer.
//
// Returns request ID for matching response, or error if send fails.
func (rp *RecoveryProtocol) SendRequestPeerSuggestions(peerID gossip.NodeID, maxResults int) ([16]byte, error) {
	// Generate request ID
	var requestID [16]byte
	if _, err := rand.Read(requestID[:]); err != nil {
		return requestID, fmt.Errorf("failed to generate request ID: %w", err)
	}

	// Build request
	request := &RequestPeerSuggestions{
		RequestID:  requestID,
		MaxResults: maxResults,
		Timestamp:  time.Now(),
	}

	requestData := request.Serialize()

	// Send encrypted request
	if err := rp.sendEncryptedMessage(peerID, requestData); err != nil {
		return requestID, fmt.Errorf("failed to send request: %w", err)
	}

	rp.logger.Debug("Sent peer suggestion request",
		zap.String("recipient", formatNodeID(peerID)),
		zap.Int("max_results", maxResults))

	return requestID, nil
}

// sendEncryptedMessage sends an encrypted message to a peer.
// This is a helper that wraps the enforcement guards.
func (rp *RecoveryProtocol) sendEncryptedMessage(peerID gossip.NodeID, plaintext []byte) error {
	// Use GossipEnforcementGuard for encryption
	gossipGuard := NewGossipEnforcementGuard(rp.node.sessionGuard, rp.logger)

	encrypted, err := gossipGuard.EncryptGossipMessage(peerID, plaintext)
	if err != nil {
		return fmt.Errorf("encryption failed: %w", err)
	}

	// Send via transport (this would integrate with actual transport layer)
	// For now, we assume Node has a SendMessage method
	return rp.node.SendMessage(peerID, encrypted)
}

// Recovery message type constants (for message routing).
const (
	MessageTypeRequestPeerSuggestions  = 0x30
	MessageTypeProvidePeerSuggestions = 0x31
)
