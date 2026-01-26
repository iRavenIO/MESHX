package bootstrap

import (
	"fmt"
	"math/rand"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// Eclipse resistance constants
const (
	// Minimum sticky neighbors to maintain
	MinStickyNeighbors = 2

	// Diversity constraints during dialing
	MaxCandidatesPerRegion = 2
	MaxCandidatesPerASN    = 2

	// Maximum candidates from same region/ASN in single cycle (50%)
	MaxSameRegionPercent = 50
	MaxSameASNPercent    = 50
)

// StickyNeighbor represents a long-lived neighbor
type StickyNeighbor struct {
	NodeID        gossip.NodeID
	ConnectedAt   time.Time
	ConnectedDuration time.Duration
	State         string // "Healthy", "Authenticated", etc.
}

// EclipseResistance manages eclipse attack resistance
type EclipseResistance struct {
	// Sticky neighbors (longest-lived)
	stickyNeighbors []StickyNeighbor

	// RNG for deterministic selection
	rng *rand.Rand
}

// NewEclipseResistance creates a new eclipse resistance manager
func NewEclipseResistance(localNodeID gossip.NodeID) *EclipseResistance {
	// Create deterministic RNG from NodeID
	seed := int64(0)
	for i := 0; i < 8 && i < len(localNodeID); i++ {
		seed = (seed << 8) | int64(localNodeID[i])
	}

	return &EclipseResistance{
		stickyNeighbors: make([]StickyNeighbor, 0, MinStickyNeighbors),
		rng:             rand.New(rand.NewSource(seed)),
	}
}

// UpdateStickyNeighbors updates the sticky neighbor list
func (er *EclipseResistance) UpdateStickyNeighbors(neighbors []StickyNeighbor) {
	// Sort by connected duration (longest first)
	sorted := make([]StickyNeighbor, len(neighbors))
	copy(sorted, neighbors)

	// Bubble sort by duration (simple, bounded size)
	for i := 0; i < len(sorted)-1; i++ {
		for j := i + 1; j < len(sorted); j++ {
			if sorted[i].ConnectedDuration < sorted[j].ConnectedDuration {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}

	// Keep top MinStickyNeighbors that are Healthy/Authenticated
	er.stickyNeighbors = make([]StickyNeighbor, 0, MinStickyNeighbors)
	for _, neighbor := range sorted {
		if neighbor.State == "Healthy" || neighbor.State == "Authenticated" {
			er.stickyNeighbors = append(er.stickyNeighbors, neighbor)
			if len(er.stickyNeighbors) >= MinStickyNeighbors {
				break
			}
		}
	}
}

// GetStickyNeighbors returns the current sticky neighbors
func (er *EclipseResistance) GetStickyNeighbors() []StickyNeighbor {
	return er.stickyNeighbors
}

// IsStickyNeighbor checks if a NodeID is a sticky neighbor
func (er *EclipseResistance) IsStickyNeighbor(nodeID gossip.NodeID) bool {
	for _, sticky := range er.stickyNeighbors {
		if sticky.NodeID == nodeID {
			return true
		}
	}
	return false
}

// CanEvictNeighbor checks if a neighbor can be evicted
func (er *EclipseResistance) CanEvictNeighbor(nodeID gossip.NodeID, state string) bool {
	// Sticky neighbors can only be evicted if:
	// - Failed/Suspect beyond grace
	// - Not authenticated
	if er.IsStickyNeighbor(nodeID) {
		if state == "Failed" || state == "Suspect" || state == "Candidate" {
			return true
		}
		return false
	}

	// Non-sticky neighbors can be evicted freely
	return true
}

// SelectDiverseCandidates selects candidates with diversity constraints
func (er *EclipseResistance) SelectDiverseCandidates(
	candidates []PeerCandidate,
	maxSelect int,
) ([]PeerCandidate, error) {
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no candidates available")
	}

	// Shuffle for fairness
	shuffled := make([]PeerCandidate, len(candidates))
	copy(shuffled, candidates)
	er.rng.Shuffle(len(shuffled), func(i, j int) {
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	})

	selected := make([]PeerCandidate, 0, maxSelect)
	regionCount := make(map[string]int)
	asnCount := make(map[string]int)

	// First pass: strict diversity constraints
	for _, candidate := range shuffled {
		if len(selected) >= maxSelect {
			break
		}

		// Check region constraint
		if candidate.Region != "" && regionCount[candidate.Region] >= MaxCandidatesPerRegion {
			continue
		}

		// Check ASN constraint
		if candidate.ASN != "" && asnCount[candidate.ASN] >= MaxCandidatesPerASN {
			continue
		}

		selected = append(selected, candidate)
		if candidate.Region != "" {
			regionCount[candidate.Region]++
		}
		if candidate.ASN != "" {
			asnCount[candidate.ASN]++
		}
	}

	// Second pass: relax constraints if not enough selected
	if len(selected) < maxSelect {
		for _, candidate := range shuffled {
			if len(selected) >= maxSelect {
				break
			}

			// Check if already selected
			alreadySelected := false
			for _, s := range selected {
				if s.NodeID == candidate.NodeID {
					alreadySelected = true
					break
				}
			}

			if alreadySelected {
				continue
			}

			// Enforce 50% limit per region
			if candidate.Region != "" {
				maxPerRegion := maxSelect * MaxSameRegionPercent / 100
				if regionCount[candidate.Region] >= maxPerRegion {
					continue
				}
			}

			// Enforce 50% limit per ASN
			if candidate.ASN != "" {
				maxPerASN := maxSelect * MaxSameASNPercent / 100
				if asnCount[candidate.ASN] >= maxPerASN {
					continue
				}
			}

			selected = append(selected, candidate)
			if candidate.Region != "" {
				regionCount[candidate.Region]++
			}
			if candidate.ASN != "" {
				asnCount[candidate.ASN]++
			}
		}
	}

	// Third pass: accept any remaining if still not enough (bounded)
	if len(selected) < maxSelect {
		for _, candidate := range shuffled {
			if len(selected) >= maxSelect {
				break
			}

			alreadySelected := false
			for _, s := range selected {
				if s.NodeID == candidate.NodeID {
					alreadySelected = true
					break
				}
			}

			if !alreadySelected {
				selected = append(selected, candidate)
			}
		}
	}

	return selected, nil
}

// ValidateReplacementPlan validates a neighbor replacement plan
func (er *EclipseResistance) ValidateReplacementPlan(
	toEvict []gossip.NodeID,
	toAdd []PeerCandidate,
	currentNeighbors []StickyNeighbor,
	maxReplacePercent int,
) error {
	// Check replacement percentage
	maxReplace := len(currentNeighbors) * maxReplacePercent / 100
	if len(toEvict) > maxReplace {
		return fmt.Errorf("replacement plan exceeds limit: %d > %d (%d%%)",
			len(toEvict), maxReplace, maxReplacePercent)
	}

	// Check that sticky neighbors are not being evicted (unless eligible)
	for _, evictID := range toEvict {
		for _, neighbor := range currentNeighbors {
			if neighbor.NodeID == evictID {
				if !er.CanEvictNeighbor(evictID, neighbor.State) {
					return fmt.Errorf("cannot evict sticky neighbor %x in state %s",
						evictID[:8], neighbor.State)
				}
			}
		}
	}

	// Check diversity in additions
	regionCount := make(map[string]int)
	asnCount := make(map[string]int)

	for _, candidate := range toAdd {
		if candidate.Region != "" {
			regionCount[candidate.Region]++
		}
		if candidate.ASN != "" {
			asnCount[candidate.ASN]++
		}
	}

	// Verify no region exceeds 50%
	maxPerRegion := len(toAdd) * MaxSameRegionPercent / 100
	for region, count := range regionCount {
		if count > maxPerRegion {
			return fmt.Errorf("region %s exceeds 50%% limit: %d/%d", region, count, len(toAdd))
		}
	}

	// Verify no ASN exceeds 50%
	maxPerASN := len(toAdd) * MaxSameASNPercent / 100
	for asn, count := range asnCount {
		if count > maxPerASN {
			return fmt.Errorf("ASN %s exceeds 50%% limit: %d/%d", asn, count, len(toAdd))
		}
	}

	return nil
}

// GetStats returns eclipse resistance statistics
func (er *EclipseResistance) GetStats() EclipseStats {
	return EclipseStats{
		StickyNeighborCount: len(er.stickyNeighbors),
		StickyNeighbors:     er.stickyNeighbors,
	}
}

// EclipseStats holds eclipse resistance statistics
type EclipseStats struct {
	StickyNeighborCount int
	StickyNeighbors     []StickyNeighbor
}

// String returns human-readable representation
func (s EclipseStats) String() string {
	return fmt.Sprintf("EclipseStats{StickyNeighbors: %d}", s.StickyNeighborCount)
}
