// Package exit provides exit node registry for the MESHX desktop client.
//
// The registry maintains a list of available exit nodes, populated from
// ContactHints received via the gossip layer.
package exit

import (
	"encoding/hex"
	"sync"
	"time"
)

// Registry maintains a list of available exit nodes.
type Registry struct {
	candidates map[string]*Candidate // key is hex-encoded NodeID
	ranker     *Ranker
	mu         sync.RWMutex
}

// NewRegistry creates a new exit registry.
func NewRegistry() *Registry {
	return &Registry{
		candidates: make(map[string]*Candidate),
		ranker:     NewRanker(),
	}
}

// AddCandidate adds or updates an exit candidate.
func (r *Registry) AddCandidate(c *Candidate) {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := hex.EncodeToString(c.NodeID)

	// Update score
	c.Score = r.ranker.Score(c)

	r.candidates[key] = c
}

// RemoveCandidate removes an exit candidate.
func (r *Registry) RemoveCandidate(nodeID []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := hex.EncodeToString(nodeID)
	delete(r.candidates, key)
}

// GetCandidate returns a specific candidate.
func (r *Registry) GetCandidate(nodeID []byte) (*Candidate, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	key := hex.EncodeToString(nodeID)
	c, ok := r.candidates[key]
	if !ok {
		return nil, ErrExitNotFound
	}

	return c, nil
}

// GetAllCandidates returns all registered candidates.
func (r *Registry) GetAllCandidates() []*Candidate {
	r.mu.RLock()
	defer r.mu.RUnlock()

	candidates := make([]*Candidate, 0, len(r.candidates))
	for _, c := range r.candidates {
		candidates = append(candidates, c)
	}

	return candidates
}

// UpdateLatency updates the measured latency for a candidate.
func (r *Registry) UpdateLatency(nodeID []byte, latencyMs int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := hex.EncodeToString(nodeID)
	c, ok := r.candidates[key]
	if !ok {
		return
	}

	c.LatencyMs = latencyMs
	c.Score = r.ranker.Score(c)
}

// UpdateReliability updates the reliability score for a candidate.
func (r *Registry) UpdateReliability(nodeID []byte, reliability float64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := hex.EncodeToString(nodeID)
	c, ok := r.candidates[key]
	if !ok {
		return
	}

	c.Reliability = reliability
	c.Score = r.ranker.Score(c)
}

// UpdateLoad updates the load estimate for a candidate.
func (r *Registry) UpdateLoad(nodeID []byte, load float64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := hex.EncodeToString(nodeID)
	c, ok := r.candidates[key]
	if !ok {
		return
	}

	c.Load = load
	c.Score = r.ranker.Score(c)
}

// Size returns the number of registered candidates.
func (r *Registry) Size() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.candidates)
}

// Clear removes all candidates.
func (r *Registry) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.candidates = make(map[string]*Candidate)
}

// ContactHintAdapter converts ContactHints to exit Candidates.
type ContactHintAdapter struct {
	registry *Registry
}

// NewContactHintAdapter creates a new adapter.
func NewContactHintAdapter(registry *Registry) *ContactHintAdapter {
	return &ContactHintAdapter{registry: registry}
}

// ContactHint represents a gossip ContactHint (matches core/gossip/bootstrap).
type ContactHint struct {
	NodeID    []byte
	Endpoints []string
	Role      string
	Region    string
	ASN       string
	Timestamp time.Time
	TTL       time.Duration
}

// OnContactHint processes a received ContactHint.
// Only exit-capable nodes are added to the registry.
func (a *ContactHintAdapter) OnContactHint(hint *ContactHint) {
	// Only process exit nodes
	if hint.Role != "exit" && hint.Role != "relay_exit" {
		return
	}

	// Parse region into country code if possible
	country := parseCountryFromRegion(hint.Region)

	candidate := &Candidate{
		NodeID:      hint.NodeID,
		Endpoints:   hint.Endpoints,
		Country:     country,
		Region:      hint.Region,
		ASN:         hint.ASN,
		Reliability: 0.8, // Default until measured
		Load:        0.5, // Default until reported
	}

	a.registry.AddCandidate(candidate)
}

// parseCountryFromRegion extracts ISO country code from region string.
// Region format: "COUNTRY" or "COUNTRY-SUBREGION" (e.g., "DE", "US-EAST").
func parseCountryFromRegion(region string) string {
	if len(region) < 2 {
		return ""
	}

	// Extract first 2 characters as country code
	country := region
	if len(region) > 2 && region[2] == '-' {
		country = region[:2]
	}

	// Validate it looks like an ISO code (2 uppercase letters)
	if len(country) == 2 &&
		country[0] >= 'A' && country[0] <= 'Z' &&
		country[1] >= 'A' && country[1] <= 'Z' {
		return country
	}

	return region
}
