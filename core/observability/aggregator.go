package observability

import (
	"sort"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

// MergedNode represents a node's presence merged from multiple Exit reports
type MergedNode struct {
	NodeID      [32]byte
	Role        proto.NodeRole
	FirstSeen   time.Time // Min across all reports
	LastSeen    time.Time // Max across all reports
	SeenByExits [][32]byte // List of Exit IDs that reported this node

	// Location (most common value across reports)
	RegionOrASN string

	// Metrics (average across reports)
	AvgSRTT uint32
	AvgLoss float64
}

// NetworkSummary provides aggregated network statistics
type NetworkSummary struct {
	// Counts
	ActiveClients int
	ActiveRelays  int
	ActiveExits   int
	TotalNodes    int

	// Distributions
	RegionHistogram map[string]int // region -> count
	ASNHistogram    map[string]int // ASN -> count

	// Exit health
	ExitHealth map[[32]byte]ExitHealthStatus

	// Metadata
	LastUpdated       time.Time
	PartialVisibility bool // True if some Exits unreachable
	TotalExits        int
	ReachableExits    int
}

// Aggregator merges multiple Exit reports into a unified view
type Aggregator struct {
	// Merged nodes (in-memory only, no disk storage)
	nodes   map[[32]byte]*MergedNode
	nodesMu sync.RWMutex

	// Latest summary
	summary   *NetworkSummary
	summaryMu sync.RWMutex
}

// NewAggregator creates a new aggregator
func NewAggregator() *Aggregator {
	return &Aggregator{
		nodes: make(map[[32]byte]*MergedNode),
		summary: &NetworkSummary{
			RegionHistogram: make(map[string]int),
			ASNHistogram:    make(map[string]int),
			ExitHealth:      make(map[[32]byte]ExitHealthStatus),
		},
	}
}

// MergeReports merges reports from multiple Exits
func (a *Aggregator) MergeReports(reports []*proto.PresenceReport, exitHealth map[[32]byte]ExitHealthStatus) {
	a.nodesMu.Lock()
	defer a.nodesMu.Unlock()

	// Clear existing nodes (fresh merge each time)
	a.nodes = make(map[[32]byte]*MergedNode)

	// Merge all reports
	for _, report := range reports {
		if report == nil {
			continue
		}

		var exitID [32]byte
		if len(report.ExitId) == 32 {
			copy(exitID[:], report.ExitId)
		}

		for _, node := range report.Nodes {
			if len(node.NodeId) != 32 {
				continue // Invalid node ID
			}

			var nodeID [32]byte
			copy(nodeID[:], node.NodeId)

			// Get or create merged node
			merged, exists := a.nodes[nodeID]
			if !exists {
				merged = &MergedNode{
					NodeID:      nodeID,
					Role:        node.Role,
					FirstSeen:   time.Unix(node.FirstSeen, 0),
					LastSeen:    time.Unix(node.LastSeen, 0),
					SeenByExits: [][32]byte{exitID},
					RegionOrASN: node.RegionOrAsn,
					AvgSRTT:     node.SrttMsBucket,
					AvgLoss:     convertLossBucketToFloat(node.LossBucket),
				}
				a.nodes[nodeID] = merged
			} else {
				// Update merged node
				if time.Unix(node.FirstSeen, 0).Before(merged.FirstSeen) {
					merged.FirstSeen = time.Unix(node.FirstSeen, 0)
				}
				if time.Unix(node.LastSeen, 0).After(merged.LastSeen) {
					merged.LastSeen = time.Unix(node.LastSeen, 0)
				}

				// Add to seen-by list
				alreadySeen := false
				for _, seenExitID := range merged.SeenByExits {
					if seenExitID == exitID {
						alreadySeen = true
						break
					}
				}
				if !alreadySeen {
					merged.SeenByExits = append(merged.SeenByExits, exitID)
				}

				// Update region (most common or keep first)
				if node.RegionOrAsn != "" {
					merged.RegionOrASN = node.RegionOrAsn
				}

				// Update metrics (simple average for now)
				merged.AvgSRTT = (merged.AvgSRTT + node.SrttMsBucket) / 2
				merged.AvgLoss = (merged.AvgLoss + convertLossBucketToFloat(node.LossBucket)) / 2
			}
		}
	}

	// Compute summary
	a.computeSummary(exitHealth)
}

// computeSummary generates network summary statistics
func (a *Aggregator) computeSummary(exitHealth map[[32]byte]ExitHealthStatus) {
	a.summaryMu.Lock()
	defer a.summaryMu.Unlock()

	summary := &NetworkSummary{
		RegionHistogram: make(map[string]int),
		ASNHistogram:    make(map[string]int),
		ExitHealth:      exitHealth,
		LastUpdated:     time.Now(),
	}

	// Count nodes by role
	for _, node := range a.nodes {
		switch node.Role {
		case proto.NodeRole_NODE_ROLE_CLIENT:
			summary.ActiveClients++
		case proto.NodeRole_NODE_ROLE_RELAY:
			summary.ActiveRelays++
		case proto.NodeRole_NODE_ROLE_EXIT:
			summary.ActiveExits++
		}

		summary.TotalNodes++

		// Build histograms
		if node.RegionOrASN != "" {
			// Determine if it's a region or ASN
			if len(node.RegionOrASN) > 2 && node.RegionOrASN[:2] == "AS" {
				summary.ASNHistogram[node.RegionOrASN]++
			} else {
				summary.RegionHistogram[node.RegionOrASN]++
			}
		}
	}

	// Compute Exit reachability
	summary.TotalExits = len(exitHealth)
	for _, health := range exitHealth {
		if health.Success {
			summary.ReachableExits++
		}
	}

	summary.PartialVisibility = summary.ReachableExits > 0 && summary.ReachableExits < summary.TotalExits

	a.summary = summary
}

// GetSummary returns the latest network summary
func (a *Aggregator) GetSummary() *NetworkSummary {
	a.summaryMu.RLock()
	defer a.summaryMu.RUnlock()

	if a.summary == nil {
		return &NetworkSummary{
			RegionHistogram: make(map[string]int),
			ASNHistogram:    make(map[string]int),
			ExitHealth:      make(map[[32]byte]ExitHealthStatus),
		}
	}

	// Return a copy to prevent external modification
	summaryCopy := *a.summary
	summaryCopy.RegionHistogram = make(map[string]int, len(a.summary.RegionHistogram))
	summaryCopy.ASNHistogram = make(map[string]int, len(a.summary.ASNHistogram))
	summaryCopy.ExitHealth = make(map[[32]byte]ExitHealthStatus, len(a.summary.ExitHealth))

	for k, v := range a.summary.RegionHistogram {
		summaryCopy.RegionHistogram[k] = v
	}
	for k, v := range a.summary.ASNHistogram {
		summaryCopy.ASNHistogram[k] = v
	}
	for k, v := range a.summary.ExitHealth {
		summaryCopy.ExitHealth[k] = v
	}

	return &summaryCopy
}

// GetNodes returns all merged nodes
func (a *Aggregator) GetNodes() []*MergedNode {
	a.nodesMu.RLock()
	defer a.nodesMu.RUnlock()

	nodes := make([]*MergedNode, 0, len(a.nodes))
	for _, node := range a.nodes {
		nodeCopy := *node
		nodes = append(nodes, &nodeCopy)
	}

	return nodes
}

// GetTopRegions returns the top N regions by node count
func (a *Aggregator) GetTopRegions(n int) []RegionCount {
	a.summaryMu.RLock()
	defer a.summaryMu.RUnlock()

	if a.summary == nil {
		return nil
	}

	// Convert map to slice
	regions := make([]RegionCount, 0, len(a.summary.RegionHistogram))
	for region, count := range a.summary.RegionHistogram {
		regions = append(regions, RegionCount{Region: region, Count: count})
	}

	// Sort by count (descending)
	sort.Slice(regions, func(i, j int) bool {
		return regions[i].Count > regions[j].Count
	})

	// Return top N
	if n > len(regions) {
		n = len(regions)
	}

	return regions[:n]
}

// GetTopASNs returns the top N ASNs by node count
func (a *Aggregator) GetTopASNs(n int) []ASNCount {
	a.summaryMu.RLock()
	defer a.summaryMu.RUnlock()

	if a.summary == nil {
		return nil
	}

	// Convert map to slice
	asns := make([]ASNCount, 0, len(a.summary.ASNHistogram))
	for asn, count := range a.summary.ASNHistogram {
		asns = append(asns, ASNCount{ASN: asn, Count: count})
	}

	// Sort by count (descending)
	sort.Slice(asns, func(i, j int) bool {
		return asns[i].Count > asns[j].Count
	})

	// Return top N
	if n > len(asns) {
		n = len(asns)
	}

	return asns[:n]
}

// RegionCount represents a region with its node count
type RegionCount struct {
	Region string
	Count  int
}

// ASNCount represents an ASN with its node count
type ASNCount struct {
	ASN   string
	Count int
}

// convertLossBucketToFloat converts protobuf LossBucket to float percentage
func convertLossBucketToFloat(bucket proto.LossBucket) float64 {
	switch bucket {
	case proto.LossBucket_LOSS_BUCKET_0_1:
		return 0.5 // Midpoint of 0-1%
	case proto.LossBucket_LOSS_BUCKET_1_5:
		return 3.0 // Midpoint of 1-5%
	case proto.LossBucket_LOSS_BUCKET_GT_5:
		return 7.5 // Representative value for >5%
	default:
		return 0.0
	}
}
