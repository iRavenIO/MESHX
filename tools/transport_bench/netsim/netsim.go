package netsim

import (
	"fmt"
	"sync"
	"time"
)

// NodeID identifies a node in the network simulation.
type NodeID string

// LinkConfig defines parameters for a network link.
type LinkConfig struct {
	From         NodeID
	To           NodeID
	OneWayDelay  time.Duration
	JitterPct    float64      // 0.0 = no jitter
	MaxQueueSize int
	LossModel    LossModel    // nil = no loss
	ReorderModel ReorderModel // nil = no reordering
}

// NetSim provides a deterministic in-process network simulator.
// It models network links between nodes with configurable delay, jitter, loss, etc.
type NetSim struct {
	seed  uint64
	rng   *DeterministicRNG
	links map[string]*Link // key: "from->to"
	mu    sync.RWMutex
}

// NewNetSim creates a new network simulator with the given seed.
func NewNetSim(seed uint64) *NetSim {
	return &NetSim{
		seed:  seed,
		rng:   NewRNG(seed),
		links: make(map[string]*Link),
	}
}

// AddLink adds a unidirectional link between two nodes.
func (ns *NetSim) AddLink(config LinkConfig) error {
	ns.mu.Lock()
	defer ns.mu.Unlock()

	linkKey := linkKey(config.From, config.To)
	if _, exists := ns.links[linkKey]; exists {
		return fmt.Errorf("link %s already exists", linkKey)
	}

	// Create a separate RNG for this link (derived from main RNG)
	linkSeed := ns.rng.Uint64()
	linkRNG := NewRNG(linkSeed)

	maxQueueSize := config.MaxQueueSize
	if maxQueueSize <= 0 {
		maxQueueSize = 1000 // Default
	}

	var link *Link
	if config.LossModel != nil || config.ReorderModel != nil {
		link = NewLinkWithImpairments(
			linkKey,
			config.OneWayDelay,
			config.JitterPct,
			maxQueueSize,
			config.LossModel,
			config.ReorderModel,
			linkRNG,
		)
	} else {
		link = NewLink(
			linkKey,
			config.OneWayDelay,
			config.JitterPct,
			maxQueueSize,
			linkRNG,
		)
	}

	link.Start()
	ns.links[linkKey] = link

	return nil
}

// Send sends data from one node to another through the simulated link.
func (ns *NetSim) Send(from, to NodeID, data []byte) error {
	ns.mu.RLock()
	link, exists := ns.links[linkKey(from, to)]
	ns.mu.RUnlock()

	if !exists {
		return fmt.Errorf("no link from %s to %s", from, to)
	}

	return link.Send(data)
}

// Recv returns the receive channel for a link.
func (ns *NetSim) Recv(from, to NodeID) (<-chan []byte, error) {
	ns.mu.RLock()
	link, exists := ns.links[linkKey(from, to)]
	ns.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("no link from %s to %s", from, to)
	}

	return link.Recv(), nil
}

// GetLinkStats returns statistics for a link.
func (ns *NetSim) GetLinkStats(from, to NodeID) (sent uint64, dropped uint64, err error) {
	ns.mu.RLock()
	link, exists := ns.links[linkKey(from, to)]
	ns.mu.RUnlock()

	if !exists {
		return 0, 0, fmt.Errorf("no link from %s to %s", from, to)
	}

	sent, dropped = link.Stats()
	return sent, dropped, nil
}

// GetDetailedLinkStats returns detailed statistics for a link.
func (ns *NetSim) GetDetailedLinkStats(from, to NodeID) (LinkStats, error) {
	ns.mu.RLock()
	link, exists := ns.links[linkKey(from, to)]
	ns.mu.RUnlock()

	if !exists {
		return LinkStats{}, fmt.Errorf("no link from %s to %s", from, to)
	}

	return link.GetDetailedStats(), nil
}

// Stop halts all links.
func (ns *NetSim) Stop() {
	ns.mu.Lock()
	defer ns.mu.Unlock()

	for _, link := range ns.links {
		link.Stop()
	}
}

// linkKey generates a unique key for a directed link.
func linkKey(from, to NodeID) string {
	return string(from) + "->" + string(to)
}

// Topology provides helper methods for common network topologies.
type Topology struct {
	ns *NetSim
}

// NewTopology creates a new topology builder.
func NewTopology(seed uint64) *Topology {
	return &Topology{
		ns: NewNetSim(seed),
	}
}

// AddChain creates a chain topology: node0 -> node1 -> ... -> nodeN.
// All links have the same one-way delay.
func (t *Topology) AddChain(nodes []NodeID, oneWayDelay time.Duration) error {
	for i := 0; i < len(nodes)-1; i++ {
		err := t.ns.AddLink(LinkConfig{
			From:        nodes[i],
			To:          nodes[i+1],
			OneWayDelay: oneWayDelay,
			JitterPct:   0.0,
		})
		if err != nil {
			return err
		}

		// Add reverse link
		err = t.ns.AddLink(LinkConfig{
			From:        nodes[i+1],
			To:          nodes[i],
			OneWayDelay: oneWayDelay,
			JitterPct:   0.0,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// AddParallelPaths creates multiple parallel paths between client and exit.
// pathConfigs specifies the chain of nodes and delay for each path.
func (t *Topology) AddParallelPaths(pathConfigs []PathConfig) error {
	for _, pc := range pathConfigs {
		if len(pc.Nodes) < 2 {
			return fmt.Errorf("path must have at least 2 nodes")
		}

		// Add forward links
		for i := 0; i < len(pc.Nodes)-1; i++ {
			err := t.ns.AddLink(LinkConfig{
				From:         pc.Nodes[i],
				To:           pc.Nodes[i+1],
				OneWayDelay:  pc.OneWayDelay,
				JitterPct:    pc.JitterPct,
				LossModel:    pc.LossModel,
				ReorderModel: pc.ReorderModel,
			})
			if err != nil {
				return err
			}

			// Add reverse link
			err = t.ns.AddLink(LinkConfig{
				From:         pc.Nodes[i+1],
				To:           pc.Nodes[i],
				OneWayDelay:  pc.OneWayDelay,
				JitterPct:    pc.JitterPct,
				LossModel:    pc.LossModel,
				ReorderModel: pc.ReorderModel,
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// NetSim returns the underlying network simulator.
func (t *Topology) NetSim() *NetSim {
	return t.ns
}

// PathConfig defines a path through the network.
type PathConfig struct {
	Nodes        []NodeID
	OneWayDelay  time.Duration
	JitterPct    float64
	LossModel    LossModel    // nil = no loss
	ReorderModel ReorderModel // nil = no reordering
}
