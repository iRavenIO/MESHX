package bootstrap

import (
	"fmt"
	"math/rand"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// Seed configuration constants
const (
	// Default number of seeds in seed list
	DefaultSeedCount = 15

	// Number of seeds to actively connect to during bootstrap
	DefaultActiveSeedCount = 3

	// Maximum seeds with same region
	MaxSeedsPerRegion = 2

	// Maximum seeds with same ASN
	MaxSeedsPerASN = 2
)

// SeedDescriptor describes a bootstrap seed node
type SeedDescriptor struct {
	// Node identity
	NodeID gossip.NodeID

	// Network endpoints (e.g., "quic://10.0.0.1:8000")
	Endpoints []string

	// Tags for diversity
	Region string // e.g., "us-east", "eu-west"
	ASN    string // e.g., "AS15169"
	Role   string // e.g., "relay", "exit"

	// Last seen timestamp (optional, for seed quality tracking)
	LastSeen time.Time
}

// SeedSet manages a collection of bootstrap seeds
type SeedSet struct {
	seeds []SeedDescriptor
}

// NewSeedSet creates a new seed set
func NewSeedSet(seeds []SeedDescriptor) *SeedSet {
	return &SeedSet{
		seeds: seeds,
	}
}

// SelectDiverseSeeds selects K seeds with diversity constraints
func (ss *SeedSet) SelectDiverseSeeds(localNodeID gossip.NodeID, k int) ([]SeedDescriptor, error) {
	if len(ss.seeds) == 0 {
		return nil, fmt.Errorf("no seeds available")
	}

	if k <= 0 {
		k = DefaultActiveSeedCount
	}

	// Create deterministic RNG from localNodeID for reproducibility
	seed := int64(0)
	for i := 0; i < 8 && i < len(localNodeID); i++ {
		seed = (seed << 8) | int64(localNodeID[i])
	}
	rng := rand.New(rand.NewSource(seed))

	// Shuffle seeds deterministically
	shuffled := make([]SeedDescriptor, len(ss.seeds))
	copy(shuffled, ss.seeds)
	rng.Shuffle(len(shuffled), func(i, j int) {
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	})

	// Select with diversity constraints
	selected := make([]SeedDescriptor, 0, k)
	regionCount := make(map[string]int)
	asnCount := make(map[string]int)

	// First pass: strict diversity constraints
	for _, seed := range shuffled {
		if len(selected) >= k {
			break
		}

		// Check region constraint
		if seed.Region != "" && regionCount[seed.Region] >= MaxSeedsPerRegion {
			continue
		}

		// Check ASN constraint
		if seed.ASN != "" && asnCount[seed.ASN] >= MaxSeedsPerASN {
			continue
		}

		selected = append(selected, seed)
		if seed.Region != "" {
			regionCount[seed.Region]++
		}
		if seed.ASN != "" {
			asnCount[seed.ASN]++
		}
	}

	// Second pass: relax constraints if not enough seeds
	if len(selected) < k {
		for _, seed := range shuffled {
			if len(selected) >= k {
				break
			}

			// Check if already selected
			alreadySelected := false
			for _, s := range selected {
				if s.NodeID == seed.NodeID {
					alreadySelected = true
					break
				}
			}

			if !alreadySelected {
				selected = append(selected, seed)
			}
		}
	}

	if len(selected) == 0 {
		return nil, fmt.Errorf("could not select any seeds")
	}

	return selected, nil
}

// GetAll returns all seeds
func (ss *SeedSet) GetAll() []SeedDescriptor {
	return ss.seeds
}

// Size returns the number of seeds
func (ss *SeedSet) Size() int {
	return len(ss.seeds)
}

// ValidateSeed checks if a seed descriptor is valid
func ValidateSeed(seed *SeedDescriptor) error {
	// Check NodeID
	if seed.NodeID == (gossip.NodeID{}) {
		return fmt.Errorf("seed has zero NodeID")
	}

	// Check endpoints
	if len(seed.Endpoints) == 0 {
		return fmt.Errorf("seed has no endpoints")
	}

	// Validate endpoint format (basic check)
	for _, ep := range seed.Endpoints {
		if len(ep) == 0 {
			return fmt.Errorf("seed has empty endpoint")
		}
	}

	return nil
}

// ParseSeedList creates a SeedSet from descriptors with validation
func ParseSeedList(seeds []SeedDescriptor) (*SeedSet, error) {
	if len(seeds) == 0 {
		return nil, fmt.Errorf("empty seed list")
	}

	// Validate each seed
	for i, seed := range seeds {
		if err := ValidateSeed(&seed); err != nil {
			return nil, fmt.Errorf("invalid seed at index %d: %w", i, err)
		}
	}

	// Deduplicate by NodeID
	seen := make(map[gossip.NodeID]bool)
	unique := make([]SeedDescriptor, 0, len(seeds))

	for _, seed := range seeds {
		if !seen[seed.NodeID] {
			unique = append(unique, seed)
			seen[seed.NodeID] = true
		}
	}

	return NewSeedSet(unique), nil
}
