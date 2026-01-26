package bench

import (
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/tools/transport_bench/netsim"
)

// ScenarioConfig defines the parameters for a benchmark scenario.
type ScenarioConfig struct {
	Name         string
	Description  string
	Seed         uint64
	PayloadMB    int
	DurationS    int
	TopologyFunc func(seed uint64) (*netsim.Topology, error)
}

// GetScenario returns the configuration for a named scenario.
func GetScenario(name string, seed uint64, payloadMB, durationS int) (*ScenarioConfig, error) {
	switch name {
	case "S0":
		return &ScenarioConfig{
			Name:         "S0",
			Description:  "Baseline: single path, 0 loss, stable 20ms RTT",
			Seed:         seed,
			PayloadMB:    payloadMB,
			DurationS:    durationS,
			TopologyFunc: createS0Topology,
		}, nil

	case "S1":
		return &ScenarioConfig{
			Name:         "S1",
			Description:  "Heterogeneous RTT: two paths (10ms fast, 80ms slow)",
			Seed:         seed,
			PayloadMB:    payloadMB,
			DurationS:    durationS,
			TopologyFunc: createS1Topology,
		}, nil

	case "S2":
		return &ScenarioConfig{
			Name:         "S2",
			Description:  "Random loss: 3% packet loss, stable RTT",
			Seed:         seed,
			PayloadMB:    payloadMB,
			DurationS:    durationS,
			TopologyFunc: createS2Topology,
		}, nil

	case "S3":
		return &ScenarioConfig{
			Name:         "S3",
			Description:  "Burst loss: 10% loss for 2s every 30s",
			Seed:         seed,
			PayloadMB:    payloadMB,
			DurationS:    durationS,
			TopologyFunc: createS3Topology,
		}, nil

	case "S4":
		return &ScenarioConfig{
			Name:         "S4",
			Description:  "Failover: relay kill mid-flow, measure disruption",
			Seed:         seed,
			PayloadMB:    payloadMB,
			DurationS:    durationS,
			TopologyFunc: createS4Topology,
		}, nil

	case "S5":
		return &ScenarioConfig{
			Name:         "S5",
			Description:  "Controlled reordering: multipath with packet reordering",
			Seed:         seed,
			PayloadMB:    payloadMB,
			DurationS:    durationS,
			TopologyFunc: createS5Topology,
		}, nil

	case "S6":
		return &ScenarioConfig{
			Name:         "S6",
			Description:  "Soak test: 30-minute sustained load with resource stability validation (INV-7)",
			Seed:         seed,
			PayloadMB:    payloadMB,
			DurationS:    durationS,
			TopologyFunc: createS6Topology,
		}, nil

	case "S6-short":
		return &ScenarioConfig{
			Name:         "S6-short",
			Description:  "Soak test (CI variant): 90-second sustained load with resource stability validation",
			Seed:         seed,
			PayloadMB:    payloadMB,
			DurationS:    durationS,
			TopologyFunc: createS6Topology,
		}, nil

	default:
		return nil, fmt.Errorf("unknown scenario: %s", name)
	}
}

// createS0Topology creates the topology for S0 (baseline).
// Topology: Client -> Relay1 -> Exit
// Each hop: 10ms one-way delay (20ms RTT end-to-end)
func createS0Topology(seed uint64) (*netsim.Topology, error) {
	topo := netsim.NewTopology(seed)

	nodes := []netsim.NodeID{"client", "relay1", "exit"}
	oneWayDelay := 10 * time.Millisecond

	err := topo.AddChain(nodes, oneWayDelay)
	if err != nil {
		return nil, fmt.Errorf("add chain: %w", err)
	}

	return topo, nil
}

// createS1Topology creates the topology for S1 (heterogeneous RTT).
// Topology:
//   Path A (fast): Client -> Relay1 -> Exit with 5ms one-way delay per hop
//   Path B (slow): Client -> Relay2 -> Exit with 40ms one-way delay per hop
func createS1Topology(seed uint64) (*netsim.Topology, error) {
	topo := netsim.NewTopology(seed)

	paths := []netsim.PathConfig{
		{
			Nodes:       []netsim.NodeID{"client", "relay1", "exit"},
			OneWayDelay: 5 * time.Millisecond,
			JitterPct:   0.0,
		},
		{
			Nodes:       []netsim.NodeID{"client", "relay2", "exit"},
			OneWayDelay: 40 * time.Millisecond,
			JitterPct:   0.0,
		},
	}

	err := topo.AddParallelPaths(paths)
	if err != nil {
		return nil, fmt.Errorf("add parallel paths: %w", err)
	}

	return topo, nil
}

// createS2Topology creates the topology for S2 (random loss).
// Topology: Client -> Relay1 -> Exit
// Each hop: 10ms one-way delay
// Loss: 3% random loss on each link
func createS2Topology(seed uint64) (*netsim.Topology, error) {
	topo := netsim.NewTopology(seed)

	// Create loss model (3% random loss)
	lossModel := netsim.NewRandomLoss(0.03)

	// Create path with loss
	nodes := []netsim.NodeID{"client", "relay1", "exit"}
	for i := 0; i < len(nodes)-1; i++ {
		// Forward link with loss
		err := topo.NetSim().AddLink(netsim.LinkConfig{
			From:        nodes[i],
			To:          nodes[i+1],
			OneWayDelay: 10 * time.Millisecond,
			JitterPct:   0.0,
			LossModel:   lossModel,
		})
		if err != nil {
			return nil, fmt.Errorf("add forward link: %w", err)
		}

		// Reverse link with loss
		err = topo.NetSim().AddLink(netsim.LinkConfig{
			From:        nodes[i+1],
			To:          nodes[i],
			OneWayDelay: 10 * time.Millisecond,
			JitterPct:   0.0,
			LossModel:   lossModel,
		})
		if err != nil {
			return nil, fmt.Errorf("add reverse link: %w", err)
		}
	}

	return topo, nil
}

// createS3Topology creates the topology for S3 (burst loss).
// Topology: Client -> Relay1 -> Exit
// Each hop: 10ms one-way delay
// Loss: 10% loss for 2s every 30s (burst pattern)
func createS3Topology(seed uint64) (*netsim.Topology, error) {
	topo := netsim.NewTopology(seed)

	// Create burst loss model
	// Period: 30s, Burst duration: 2s, Burst drop: 10%, Base drop: 0%
	startTime := time.Now()
	lossModel := netsim.NewBurstLoss(
		30*time.Second,  // period
		2*time.Second,   // burst duration
		0.10,            // burst drop probability
		0.0,             // base drop probability
		startTime,
	)

	// Create path with burst loss
	nodes := []netsim.NodeID{"client", "relay1", "exit"}
	for i := 0; i < len(nodes)-1; i++ {
		// Forward link with burst loss
		err := topo.NetSim().AddLink(netsim.LinkConfig{
			From:        nodes[i],
			To:          nodes[i+1],
			OneWayDelay: 10 * time.Millisecond,
			JitterPct:   0.0,
			LossModel:   lossModel,
		})
		if err != nil {
			return nil, fmt.Errorf("add forward link: %w", err)
		}

		// Reverse link with burst loss
		err = topo.NetSim().AddLink(netsim.LinkConfig{
			From:        nodes[i+1],
			To:          nodes[i],
			OneWayDelay: 10 * time.Millisecond,
			JitterPct:   0.0,
			LossModel:   lossModel,
		})
		if err != nil {
			return nil, fmt.Errorf("add reverse link: %w", err)
		}
	}

	return topo, nil
}

// createS4Topology creates the topology for S4 (failover).
// Topology:
//   Path A (fast): Client -> Relay1 -> Exit with 5ms one-way delay per hop
//   Path B (slow): Client -> Relay2 -> Exit with 40ms one-way delay per hop
// Failover: Blackhole Path A starting at 1 second for 5 seconds
func createS4Topology(seed uint64) (*netsim.Topology, error) {
	topo := netsim.NewTopology(seed)

	// Path A (fast) - will be blackholed mid-flow
	// Blackhole starts at 1 second into the scenario for 5 seconds
	startTime := time.Now().Add(1 * time.Second)
	blackholeDuration := 5 * time.Second
	blackholeModel := netsim.NewBlackholeLoss(startTime, blackholeDuration, nil)

	pathA := netsim.PathConfig{
		Nodes:       []netsim.NodeID{"client", "relay1", "exit"},
		OneWayDelay: 5 * time.Millisecond,
		JitterPct:   0.0,
		LossModel:   blackholeModel,
	}

	// Path B (slow) - remains available during blackhole
	pathB := netsim.PathConfig{
		Nodes:       []netsim.NodeID{"client", "relay2", "exit"},
		OneWayDelay: 40 * time.Millisecond,
		JitterPct:   0.0,
		LossModel:   nil, // No loss on backup path
	}

	err := topo.AddParallelPaths([]netsim.PathConfig{pathA, pathB})
	if err != nil {
		return nil, fmt.Errorf("add parallel paths: %w", err)
	}

	return topo, nil
}

// createS5Topology creates the topology for S5 (controlled reordering).
// Topology:
//   Path A (fast): Client -> Relay1 -> Exit with 5ms one-way delay per hop
//   Path B (slow): Client -> Relay2 -> Exit with 40ms one-way delay per hop
// Both paths have reordering enabled (5-10% target)
// No loss, no blackhole
func createS5Topology(seed uint64) (*netsim.Topology, error) {
	topo := netsim.NewTopology(seed)

	// Create reorder model (8% reorder probability, 20-50ms delay)
	// This will cause packets to arrive out-of-order within a bounded window
	reorderModel := netsim.NewProbabilisticReorder(
		0.08,                    // 8% reorder probability
		20*time.Millisecond,     // Min additional delay
		50*time.Millisecond,     // Max additional delay
	)

	// Path A (fast) with reordering
	pathA := netsim.PathConfig{
		Nodes:        []netsim.NodeID{"client", "relay1", "exit"},
		OneWayDelay:  5 * time.Millisecond,
		JitterPct:    0.0,
		LossModel:    nil, // No loss
		ReorderModel: reorderModel,
	}

	// Path B (slow) with reordering
	pathB := netsim.PathConfig{
		Nodes:        []netsim.NodeID{"client", "relay2", "exit"},
		OneWayDelay:  40 * time.Millisecond,
		JitterPct:    0.0,
		LossModel:    nil, // No loss
		ReorderModel: reorderModel,
	}

	err := topo.AddParallelPaths([]netsim.PathConfig{pathA, pathB})
	if err != nil {
		return nil, fmt.Errorf("add parallel paths: %w", err)
	}

	return topo, nil
}

// createS6Topology creates the topology for S6 (soak test).
// Topology: Client -> Relay1 -> Exit (single path, baseline conditions)
// Each hop: 10ms one-way delay (20ms RTT end-to-end)
// Optional mild jitter: 5% of base delay (deterministic)
// Purpose: Validate resource stability (INV-7) under sustained load
func createS6Topology(seed uint64) (*netsim.Topology, error) {
	topo := netsim.NewTopology(seed)

	nodes := []netsim.NodeID{"client", "relay1", "exit"}
	oneWayDelay := 10 * time.Millisecond
	jitterPct := 0.05 // 5% jitter for realism

	// Add chain with mild jitter
	for i := 0; i < len(nodes)-1; i++ {
		// Forward link
		err := topo.NetSim().AddLink(netsim.LinkConfig{
			From:        nodes[i],
			To:          nodes[i+1],
			OneWayDelay: oneWayDelay,
			JitterPct:   jitterPct,
			LossModel:   nil,
		})
		if err != nil {
			return nil, fmt.Errorf("add forward link: %w", err)
		}

		// Reverse link
		err = topo.NetSim().AddLink(netsim.LinkConfig{
			From:        nodes[i+1],
			To:          nodes[i],
			OneWayDelay: oneWayDelay,
			JitterPct:   jitterPct,
			LossModel:   nil,
		})
		if err != nil {
			return nil, fmt.Errorf("add reverse link: %w", err)
		}
	}

	return topo, nil
}

// AvailableScenarios returns a list of all available scenario names.
func AvailableScenarios() []string {
	return []string{"S0", "S1", "S2", "S3", "S4", "S5", "S6", "S6-short"}
}
