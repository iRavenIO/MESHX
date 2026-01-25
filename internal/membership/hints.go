package membership

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

const (
	// ContactHint cache TTL
	HintCacheTTL = 5 * time.Minute

	// Diversity scoring weights
	RegionDiversityWeight = 0.5
	ASNDiversityWeight    = 0.3
	RoleDiversityWeight   = 0.2
)

// HintEntry wraps a ContactHint with metadata
type HintEntry struct {
	Hint        *controlplane.ContactHint
	AddedAt     time.Time
	LastUpdated time.Time
	Source      crypto.NodeID // Node that provided this hint
}

// IsExpired checks if the hint has expired
func (he *HintEntry) IsExpired() bool {
	return time.Since(he.LastUpdated) > HintCacheTTL
}

// ContactHintCache manages a cache of contact hints
type ContactHintCache struct {
	mu sync.RWMutex

	hints  map[crypto.NodeID]*HintEntry // keyed by NodeID
	logger *zap.Logger
}

// NewContactHintCache creates a new contact hint cache
func NewContactHintCache(logger *zap.Logger) *ContactHintCache {
	return &ContactHintCache{
		hints:  make(map[crypto.NodeID]*HintEntry),
		logger: logger,
	}
}

// AddHint adds or updates a contact hint
func (chc *ContactHintCache) AddHint(hint *controlplane.ContactHint, source crypto.NodeID) {
	chc.mu.Lock()
	defer chc.mu.Unlock()

	nodeID := crypto.NodeID(hint.NodeID)

	if entry, exists := chc.hints[nodeID]; exists {
		// Update existing hint
		entry.Hint = hint
		entry.LastUpdated = time.Now()
		entry.Source = source
	} else {
		// Add new hint
		chc.hints[nodeID] = &HintEntry{
			Hint:        hint,
			AddedAt:     time.Now(),
			LastUpdated: time.Now(),
			Source:      source,
		}
	}

	chc.logger.Debug("contact hint added/updated",
		zap.String("node_id", nodeID.String()),
		zap.String("endpoint", hint.Endpoint),
		zap.String("role", string(hint.Role)),
	)
}

// GetHint retrieves a contact hint by NodeID
func (chc *ContactHintCache) GetHint(nodeID crypto.NodeID) (*controlplane.ContactHint, bool) {
	chc.mu.RLock()
	defer chc.mu.RUnlock()

	if entry, exists := chc.hints[nodeID]; exists && !entry.IsExpired() {
		return entry.Hint, true
	}

	return nil, false
}

// GetAllHints returns all non-expired hints
func (chc *ContactHintCache) GetAllHints() []*controlplane.ContactHint {
	chc.mu.RLock()
	defer chc.mu.RUnlock()

	hints := make([]*controlplane.ContactHint, 0, len(chc.hints))
	for _, entry := range chc.hints {
		if !entry.IsExpired() {
			hints = append(hints, entry.Hint)
		}
	}

	return hints
}

// RemoveExpired removes expired hints
func (chc *ContactHintCache) RemoveExpired() int {
	chc.mu.Lock()
	defer chc.mu.Unlock()

	removed := 0
	for nodeID, entry := range chc.hints {
		if entry.IsExpired() {
			delete(chc.hints, nodeID)
			removed++
		}
	}

	if removed > 0 {
		chc.logger.Info("removed expired contact hints",
			zap.Int("count", removed),
		)
	}

	return removed
}

// Count returns the number of active hints
func (chc *ContactHintCache) Count() int {
	chc.mu.RLock()
	defer chc.mu.RUnlock()

	count := 0
	for _, entry := range chc.hints {
		if !entry.IsExpired() {
			count++
		}
	}

	return count
}

// DiversityScore calculates a diversity score for a candidate node
// Higher score means more diverse (better)
type DiversityScore struct {
	NodeID        crypto.NodeID
	Hint          *controlplane.ContactHint
	RegionScore   float64
	ASNScore      float64
	RoleScore     float64
	OverallScore  float64
}

// ComputeDiversity calculates diversity scores for candidate hints
// against existing neighbors
func ComputeDiversity(
	candidates []*controlplane.ContactHint,
	existingNeighbors []*Neighbor,
) []DiversityScore {
	scores := make([]DiversityScore, 0, len(candidates))

	// Extract existing regions, ASNs, roles
	existingRegions := make(map[string]int)
	existingASNs := make(map[string]int)
	existingRoles := make(map[string]int)

	for _, neighbor := range existingNeighbors {
		// Note: We'd need to store region/ASN tags in Neighbor struct
		// For now, simplified - assume we can query from somewhere
		existingRoles[neighbor.Role]++
	}

	for _, hint := range candidates {
		nodeID := crypto.NodeID(hint.NodeID)

		// Extract region and ASN from tags
		region := extractTag(hint.Tags, "region")
		asn := extractTag(hint.Tags, "asn")

		// Calculate diversity scores
		regionScore := calculateDiversityScore(region, existingRegions)
		asnScore := calculateDiversityScore(asn, existingASNs)
		roleScore := calculateDiversityScore(string(hint.Role), existingRoles)

		overallScore := (regionScore * RegionDiversityWeight) +
			(asnScore * ASNDiversityWeight) +
			(roleScore * RoleDiversityWeight)

		scores = append(scores, DiversityScore{
			NodeID:       nodeID,
			Hint:         hint,
			RegionScore:  regionScore,
			ASNScore:     asnScore,
			RoleScore:    roleScore,
			OverallScore: overallScore,
		})
	}

	// Sort by overall score (descending)
	sort.Slice(scores, func(i, j int) bool {
		return scores[i].OverallScore > scores[j].OverallScore
	})

	return scores
}

// extractTag extracts a tag value from tags list
// Tags format: ["region=us-east", "asn=12345"]
func extractTag(tags []string, key string) string {
	prefix := key + "="
	for _, tag := range tags {
		if strings.HasPrefix(tag, prefix) {
			return strings.TrimPrefix(tag, prefix)
		}
	}
	return ""
}

// calculateDiversityScore calculates diversity score for a value
// Returns 1.0 if value is unique, decreases as count increases
func calculateDiversityScore(value string, existing map[string]int) float64 {
	if value == "" {
		return 0.5 // Unknown = neutral
	}

	count := existing[value]
	if count == 0 {
		return 1.0 // Unique = best diversity
	}

	// Diminishing returns: 1 existing = 0.5, 2 = 0.33, 3 = 0.25, etc.
	return 1.0 / float64(count+1)
}

// SelectDiverseCandidates selects top N most diverse candidates
func SelectDiverseCandidates(
	hints []*controlplane.ContactHint,
	existingNeighbors []*Neighbor,
	n int,
) []*controlplane.ContactHint {
	scores := ComputeDiversity(hints, existingNeighbors)

	// Return top N
	result := make([]*controlplane.ContactHint, 0, n)
	for i := 0; i < n && i < len(scores); i++ {
		result = append(result, scores[i].Hint)
	}

	return result
}

// ValidateContactHint validates a contact hint
func ValidateContactHint(hint *controlplane.ContactHint) bool {
	if hint == nil {
		return false
	}

	// NodeID must not be empty
	if hint.NodeID == [32]byte{} {
		return false
	}

	// Endpoint must not be empty
	if hint.Endpoint == "" {
		return false
	}

	// Role must be valid
	validRoles := map[controlplane.NodeRole]bool{
		controlplane.NodeRoleClient: true,
		controlplane.NodeRoleRelay:  true,
		controlplane.NodeRoleExit:   true,
	}

	if !validRoles[hint.Role] {
		return false
	}

	return true
}
