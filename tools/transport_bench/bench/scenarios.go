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

// AvailableScenarios returns a list of all available scenario names.
func AvailableScenarios() []string {
	return []string{"S0", "S1"}
}
