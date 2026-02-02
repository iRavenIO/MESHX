// Package exit provides exit node selection for the MESHX desktop client.
//
// Exit nodes are discovered via ContactHints from the gossip layer.
// Selection can be automatic (best latency) or based on user preferences.
//
// IMPORTANT: Exit selection is SOFT (fail-open). If the preferred exit is
// unavailable, any healthy exit will be selected. Traffic is NEVER blocked
// due to exit preference not being met.
package exit

import (
	"encoding/hex"
	"errors"
	"sort"
	"sync"
)

// Errors
var (
	ErrNoExitsAvailable   = errors.New("no exit nodes available")
	ErrExitNotFound       = errors.New("specified exit not found")
	ErrInvalidPreference  = errors.New("invalid exit preference")
)

// Mode represents the exit selection mode.
type Mode int

const (
	// ModeAuto selects the best exit based on latency/reliability.
	ModeAuto Mode = iota

	// ModeCountry selects an exit in a specific country.
	ModeCountry

	// ModeRegion selects an exit in a specific region.
	ModeRegion

	// ModeSpecific selects a specific exit node by ID.
	ModeSpecific
)

// EntryMode determines how the client connects to the mesh network.
type EntryMode int

const (
	// EntryModeAuto tries all available seeds (relays prioritized, then exits as fallback).
	EntryModeAuto EntryMode = iota

	// EntryModeRelayOnly only connects through relay nodes (more privacy).
	EntryModeRelayOnly

	// EntryModeDirectExit prefers direct exit connections (lower latency, less privacy).
	EntryModeDirectExit
)

// String returns the entry mode name.
func (m EntryMode) String() string {
	switch m {
	case EntryModeAuto:
		return "Auto"
	case EntryModeRelayOnly:
		return "RelayOnly"
	case EntryModeDirectExit:
		return "DirectExit"
	default:
		return "Unknown"
	}
}

// String returns the mode name.
func (m Mode) String() string {
	switch m {
	case ModeAuto:
		return "Auto"
	case ModeCountry:
		return "Country"
	case ModeRegion:
		return "Region"
	case ModeSpecific:
		return "Specific"
	default:
		return "Unknown"
	}
}

// Preferences holds exit selection preferences.
type Preferences struct {
	// Mode determines how exits are selected.
	Mode Mode

	// EntryMode determines how the client enters the mesh network.
	EntryMode EntryMode

	// PreferredCountry is the preferred country code (ISO 3166-1 alpha-2).
	PreferredCountry string

	// PreferredRegion is the preferred region code.
	PreferredRegion string

	// PreferredNodeID is the specific node ID to use (ModeSpecific only).
	PreferredNodeID []byte

	// AvoidedCountries are country codes to avoid.
	AvoidedCountries []string

	// AvoidedRegions are region codes to avoid.
	AvoidedRegions []string
}

// DefaultPreferences returns default exit preferences (auto mode).
func DefaultPreferences() Preferences {
	return Preferences{
		Mode:      ModeAuto,
		EntryMode: EntryModeAuto,
	}
}

// SelectionReason describes why a particular exit was selected.
type SelectionReason string

const (
	// ReasonPreferredAvailable means the preferred exit was available and selected.
	ReasonPreferredAvailable SelectionReason = "preferred+healthy"

	// ReasonFailOpen means the preferred exit was unavailable, fell back to any healthy exit.
	ReasonFailOpen SelectionReason = "preferred unavailable, fail-open"

	// ReasonAutoSelected means auto mode selected best available exit.
	ReasonAutoSelected SelectionReason = "auto-selected"

	// ReasonSpecificNode means a specific node was requested and found.
	ReasonSpecificNode SelectionReason = "specific node"
)

// SelectionResult contains the selected exit and metadata about the selection.
type SelectionResult struct {
	// Candidate is the selected exit node.
	Candidate *Candidate

	// Reason explains why this exit was selected.
	Reason SelectionReason

	// PreferredCountry is what was requested (if any).
	PreferredCountry string

	// ActualCountry is where the selected exit is located.
	ActualCountry string

	// FailedOver indicates if we failed over from the preferred exit.
	FailedOver bool
}

// Candidate represents a potential exit node.
type Candidate struct {
	// NodeID is the exit node's identity.
	NodeID []byte

	// Endpoints are the network addresses to reach this exit.
	Endpoints []string

	// Country is the ISO 3166-1 alpha-2 country code.
	Country string

	// Region is the region identifier (e.g., "EU", "US-EAST").
	Region string

	// ASN is the Autonomous System Number.
	ASN string

	// Score is the calculated quality score (higher is better).
	Score float64

	// LatencyMs is the measured latency in milliseconds (0 if not measured).
	LatencyMs int

	// Reliability is the historical success rate (0.0 - 1.0).
	Reliability float64

	// Load is the estimated load factor (0.0 - 1.0).
	Load float64
}

// Selector manages exit node selection.
type Selector struct {
	registry    *Registry
	preferences Preferences
	mu          sync.RWMutex
}

// NewSelector creates a new exit selector.
func NewSelector(registry *Registry) *Selector {
	return &Selector{
		registry:    registry,
		preferences: DefaultPreferences(),
	}
}

// SetPreferences updates the exit selection preferences.
func (s *Selector) SetPreferences(prefs Preferences) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Validate preferences
	switch prefs.Mode {
	case ModeCountry:
		if prefs.PreferredCountry == "" {
			return ErrInvalidPreference
		}
	case ModeRegion:
		if prefs.PreferredRegion == "" {
			return ErrInvalidPreference
		}
	case ModeSpecific:
		if len(prefs.PreferredNodeID) == 0 {
			return ErrInvalidPreference
		}
	}

	s.preferences = prefs
	return nil
}

// GetPreferences returns the current preferences.
func (s *Selector) GetPreferences() Preferences {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.preferences
}

// Select returns the best exit candidate based on current preferences.
// This is a convenience wrapper around SelectWithResult.
func (s *Selector) Select() (*Candidate, error) {
	result, err := s.SelectWithResult()
	if err != nil {
		return nil, err
	}
	return result.Candidate, nil
}

// SelectWithResult returns the best exit candidate with detailed selection metadata.
// Exit selection is SOFT (fail-open): if the preferred exit is unavailable,
// any healthy exit will be selected. This ensures traffic is NEVER blocked
// due to exit preference not being met.
func (s *Selector) SelectWithResult() (*SelectionResult, error) {
	s.mu.RLock()
	prefs := s.preferences
	s.mu.RUnlock()

	// Get all candidates from registry
	allCandidates := s.registry.GetAllCandidates()
	if len(allCandidates) == 0 {
		return nil, ErrNoExitsAvailable
	}

	// Filter by avoided countries/regions
	candidates := s.filterAvoided(allCandidates, prefs)
	if len(candidates) == 0 {
		return nil, ErrNoExitsAvailable
	}

	switch prefs.Mode {
	case ModeAuto:
		selected, err := s.selectAuto(candidates)
		if err != nil {
			return nil, err
		}
		return &SelectionResult{
			Candidate:     selected,
			Reason:        ReasonAutoSelected,
			ActualCountry: selected.Country,
			FailedOver:    false,
		}, nil

	case ModeCountry:
		filtered := s.filterByCountry(candidates, prefs.PreferredCountry)
		if len(filtered) > 0 {
			// Preferred country is available
			selected, err := s.selectAuto(filtered)
			if err != nil {
				return nil, err
			}
			return &SelectionResult{
				Candidate:        selected,
				Reason:           ReasonPreferredAvailable,
				PreferredCountry: prefs.PreferredCountry,
				ActualCountry:    selected.Country,
				FailedOver:       false,
			}, nil
		}

		// FAIL-OPEN: Preferred country unavailable, select any healthy exit
		selected, err := s.selectAuto(candidates)
		if err != nil {
			return nil, err
		}
		return &SelectionResult{
			Candidate:        selected,
			Reason:           ReasonFailOpen,
			PreferredCountry: prefs.PreferredCountry,
			ActualCountry:    selected.Country,
			FailedOver:       true,
		}, nil

	case ModeRegion:
		filtered := s.filterByRegion(candidates, prefs.PreferredRegion)
		if len(filtered) > 0 {
			// Preferred region is available
			selected, err := s.selectAuto(filtered)
			if err != nil {
				return nil, err
			}
			return &SelectionResult{
				Candidate:     selected,
				Reason:        ReasonPreferredAvailable,
				ActualCountry: selected.Country,
				FailedOver:    false,
			}, nil
		}

		// FAIL-OPEN: Preferred region unavailable, select any healthy exit
		selected, err := s.selectAuto(candidates)
		if err != nil {
			return nil, err
		}
		return &SelectionResult{
			Candidate:     selected,
			Reason:        ReasonFailOpen,
			ActualCountry: selected.Country,
			FailedOver:    true,
		}, nil

	case ModeSpecific:
		for _, c := range candidates {
			if bytesEqual(c.NodeID, prefs.PreferredNodeID) {
				return &SelectionResult{
					Candidate:     c,
					Reason:        ReasonSpecificNode,
					ActualCountry: c.Country,
					FailedOver:    false,
				}, nil
			}
		}
		// FAIL-OPEN: Specific node unavailable, select any healthy exit
		selected, err := s.selectAuto(candidates)
		if err != nil {
			return nil, err
		}
		return &SelectionResult{
			Candidate:     selected,
			Reason:        ReasonFailOpen,
			ActualCountry: selected.Country,
			FailedOver:    true,
		}, nil

	default:
		selected, err := s.selectAuto(candidates)
		if err != nil {
			return nil, err
		}
		return &SelectionResult{
			Candidate:     selected,
			Reason:        ReasonAutoSelected,
			ActualCountry: selected.Country,
			FailedOver:    false,
		}, nil
	}
}

// FormatSelectionLog returns a human-readable log message for the selection result.
func (r *SelectionResult) FormatSelectionLog() string {
	nodeIDHash := "unknown"
	if len(r.Candidate.NodeID) >= 8 {
		nodeIDHash = hex.EncodeToString(r.Candidate.NodeID[:8])
	}

	if r.FailedOver && r.PreferredCountry != "" {
		return "Selected exit: " + r.ActualCountry + " (reason: " + string(r.Reason) +
			", preferred " + r.PreferredCountry + " unavailable, node: " + nodeIDHash + ")"
	}
	return "Selected exit: " + r.ActualCountry + " (reason: " + string(r.Reason) +
		", node: " + nodeIDHash + ")"
}

// selectAuto selects the best candidate based on score.
func (s *Selector) selectAuto(candidates []*Candidate) (*Candidate, error) {
	if len(candidates) == 0 {
		return nil, ErrNoExitsAvailable
	}

	// Sort by score (descending)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Score > candidates[j].Score
	})

	return candidates[0], nil
}

// filterAvoided removes candidates in avoided countries/regions.
func (s *Selector) filterAvoided(candidates []*Candidate, prefs Preferences) []*Candidate {
	if len(prefs.AvoidedCountries) == 0 && len(prefs.AvoidedRegions) == 0 {
		return candidates
	}

	avoidedCountries := make(map[string]bool)
	for _, c := range prefs.AvoidedCountries {
		avoidedCountries[c] = true
	}

	avoidedRegions := make(map[string]bool)
	for _, r := range prefs.AvoidedRegions {
		avoidedRegions[r] = true
	}

	filtered := make([]*Candidate, 0, len(candidates))
	for _, c := range candidates {
		if avoidedCountries[c.Country] || avoidedRegions[c.Region] {
			continue
		}
		filtered = append(filtered, c)
	}

	return filtered
}

// filterByCountry returns candidates in the specified country.
func (s *Selector) filterByCountry(candidates []*Candidate, country string) []*Candidate {
	filtered := make([]*Candidate, 0)
	for _, c := range candidates {
		if c.Country == country {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

// filterByRegion returns candidates in the specified region.
func (s *Selector) filterByRegion(candidates []*Candidate, region string) []*Candidate {
	filtered := make([]*Candidate, 0)
	for _, c := range candidates {
		if c.Region == region {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

// ListByCountry returns available exits grouped by country.
func (s *Selector) ListByCountry() map[string][]*Candidate {
	candidates := s.registry.GetAllCandidates()

	byCountry := make(map[string][]*Candidate)
	for _, c := range candidates {
		country := c.Country
		if country == "" {
			country = "Unknown"
		}
		byCountry[country] = append(byCountry[country], c)
	}

	return byCountry
}

// ListByRegion returns available exits grouped by region.
func (s *Selector) ListByRegion() map[string][]*Candidate {
	candidates := s.registry.GetAllCandidates()

	byRegion := make(map[string][]*Candidate)
	for _, c := range candidates {
		region := c.Region
		if region == "" {
			region = "Unknown"
		}
		byRegion[region] = append(byRegion[region], c)
	}

	return byRegion
}

// GetCandidate returns a specific candidate by node ID.
func (s *Selector) GetCandidate(nodeID []byte) (*Candidate, error) {
	return s.registry.GetCandidate(nodeID)
}

// bytesEqual compares two byte slices for equality.
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
