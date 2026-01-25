package chaos

import (
	"fmt"
	"os/exec"
	"sync"
	"time"

	"go.uber.org/zap"
)

// NetworkController manages network fault injection using Linux tc/netem
type NetworkController struct {
	logger *zap.Logger
	mu     sync.Mutex

	// Active rules (for cleanup)
	activeRules []NetworkRule
}

// NetworkRule represents an active network fault injection rule
type NetworkRule struct {
	SourceNode int
	TargetNode int
	RuleType   string
	Params     map[string]interface{}
}

// NewNetworkController creates a new network controller
func NewNetworkController(logger *zap.Logger) *NetworkController {
	return &NetworkController{
		logger:      logger,
		activeRules: make([]NetworkRule, 0),
	}
}

// AddDelay adds latency between two nodes using tc netem
// delay: base latency (e.g., 100ms)
// jitter: variance (e.g., ±20ms)
func (nc *NetworkController) AddDelay(sourceIdx, targetIdx int, delay, jitter time.Duration) error {
	nc.mu.Lock()
	defer nc.mu.Unlock()

	nc.logger.Info("adding network delay",
		zap.Int("source", sourceIdx),
		zap.Int("target", targetIdx),
		zap.Duration("delay", delay),
		zap.Duration("jitter", jitter),
	)

	// tc qdisc add dev <iface> root netem delay <delay>ms <jitter>ms
	cmd := fmt.Sprintf("tc qdisc add dev veth%d-%d root netem delay %dms %dms",
		sourceIdx, targetIdx,
		delay.Milliseconds(),
		jitter.Milliseconds(),
	)

	if err := nc.execTC(cmd); err != nil {
		return fmt.Errorf("failed to add delay: %w", err)
	}

	nc.activeRules = append(nc.activeRules, NetworkRule{
		SourceNode: sourceIdx,
		TargetNode: targetIdx,
		RuleType:   "delay",
		Params: map[string]interface{}{
			"delay":  delay,
			"jitter": jitter,
		},
	})

	return nil
}

// AddLoss adds packet loss between two nodes
// lossPercent: 0-100 (e.g., 10 for 10% loss)
func (nc *NetworkController) AddLoss(sourceIdx, targetIdx int, lossPercent int) error {
	nc.mu.Lock()
	defer nc.mu.Unlock()

	nc.logger.Info("adding packet loss",
		zap.Int("source", sourceIdx),
		zap.Int("target", targetIdx),
		zap.Int("loss_percent", lossPercent),
	)

	// tc qdisc add dev <iface> root netem loss <percent>%
	cmd := fmt.Sprintf("tc qdisc add dev veth%d-%d root netem loss %d%%",
		sourceIdx, targetIdx, lossPercent)

	if err := nc.execTC(cmd); err != nil {
		return fmt.Errorf("failed to add loss: %w", err)
	}

	nc.activeRules = append(nc.activeRules, NetworkRule{
		SourceNode: sourceIdx,
		TargetNode: targetIdx,
		RuleType:   "loss",
		Params: map[string]interface{}{
			"loss_percent": lossPercent,
		},
	})

	return nil
}

// AddReorder adds packet reordering between two nodes
// reorderPercent: 0-100 (e.g., 25 for 25% reorder)
// correlation: 0-100 (e.g., 50 for 50% correlation)
func (nc *NetworkController) AddReorder(sourceIdx, targetIdx int, reorderPercent, correlation int) error {
	nc.mu.Lock()
	defer nc.mu.Unlock()

	nc.logger.Info("adding packet reordering",
		zap.Int("source", sourceIdx),
		zap.Int("target", targetIdx),
		zap.Int("reorder_percent", reorderPercent),
		zap.Int("correlation", correlation),
	)

	// tc qdisc add dev <iface> root netem delay 10ms reorder <percent>% <correlation>%
	cmd := fmt.Sprintf("tc qdisc add dev veth%d-%d root netem delay 10ms reorder %d%% %d%%",
		sourceIdx, targetIdx, reorderPercent, correlation)

	if err := nc.execTC(cmd); err != nil {
		return fmt.Errorf("failed to add reorder: %w", err)
	}

	nc.activeRules = append(nc.activeRules, NetworkRule{
		SourceNode: sourceIdx,
		TargetNode: targetIdx,
		RuleType:   "reorder",
		Params: map[string]interface{}{
			"reorder_percent": reorderPercent,
			"correlation":     correlation,
		},
	})

	return nil
}

// Partition creates a full network partition (100% loss) between two nodes
func (nc *NetworkController) Partition(sourceIdx, targetIdx int) error {
	nc.logger.Warn("creating network partition",
		zap.Int("source", sourceIdx),
		zap.Int("target", targetIdx),
	)

	return nc.AddLoss(sourceIdx, targetIdx, 100)
}

// PartitionNodes creates a partition between two groups of nodes
// groupA and groupB cannot communicate with each other
func (nc *NetworkController) PartitionNodes(groupA, groupB []int, duration time.Duration) error {
	nc.logger.Warn("creating group partition",
		zap.Ints("group_a", groupA),
		zap.Ints("group_b", groupB),
		zap.Duration("duration", duration),
	)

	// Create partition between all pairs
	for _, a := range groupA {
		for _, b := range groupB {
			if err := nc.Partition(a, b); err != nil {
				return err
			}
			if err := nc.Partition(b, a); err != nil {
				return err
			}
		}
	}

	// Auto-heal after duration
	if duration > 0 {
		go func() {
			time.Sleep(duration)
			nc.logger.Info("healing partition automatically")
			for _, a := range groupA {
				for _, b := range groupB {
					nc.ClearFaults(a, b)
					nc.ClearFaults(b, a)
				}
			}
		}()
	}

	return nil
}

// AddJitter adds variable latency (heavy jitter)
// baseDelay: minimum latency
// maxJitter: maximum additional jitter
func (nc *NetworkController) AddJitter(sourceIdx, targetIdx int, baseDelay, maxJitter time.Duration) error {
	nc.logger.Info("adding heavy jitter",
		zap.Int("source", sourceIdx),
		zap.Int("target", targetIdx),
		zap.Duration("base_delay", baseDelay),
		zap.Duration("max_jitter", maxJitter),
	)

	// Use uniform distribution for jitter
	cmd := fmt.Sprintf("tc qdisc add dev veth%d-%d root netem delay %dms %dms distribution uniform",
		sourceIdx, targetIdx,
		baseDelay.Milliseconds(),
		maxJitter.Milliseconds(),
	)

	if err := nc.execTC(cmd); err != nil {
		return fmt.Errorf("failed to add jitter: %w", err)
	}

	nc.activeRules = append(nc.activeRules, NetworkRule{
		SourceNode: sourceIdx,
		TargetNode: targetIdx,
		RuleType:   "jitter",
		Params: map[string]interface{}{
			"base_delay": baseDelay,
			"max_jitter": maxJitter,
		},
	})

	return nil
}

// ClearFaults removes all network faults between two nodes
func (nc *NetworkController) ClearFaults(sourceIdx, targetIdx int) error {
	nc.mu.Lock()
	defer nc.mu.Unlock()

	nc.logger.Info("clearing network faults",
		zap.Int("source", sourceIdx),
		zap.Int("target", targetIdx),
	)

	// tc qdisc del dev <iface> root
	cmd := fmt.Sprintf("tc qdisc del dev veth%d-%d root", sourceIdx, targetIdx)

	// Ignore errors - rule might not exist
	_ = nc.execTC(cmd)

	// Remove from active rules
	newRules := make([]NetworkRule, 0)
	for _, rule := range nc.activeRules {
		if rule.SourceNode != sourceIdx || rule.TargetNode != targetIdx {
			newRules = append(newRules, rule)
		}
	}
	nc.activeRules = newRules

	return nil
}

// Cleanup removes all active network faults
func (nc *NetworkController) Cleanup() {
	nc.mu.Lock()
	defer nc.mu.Unlock()

	nc.logger.Info("cleaning up all network faults", zap.Int("rule_count", len(nc.activeRules)))

	for _, rule := range nc.activeRules {
		cmd := fmt.Sprintf("tc qdisc del dev veth%d-%d root", rule.SourceNode, rule.TargetNode)
		_ = nc.execTC(cmd) // Ignore errors during cleanup
	}

	nc.activeRules = make([]NetworkRule, 0)
}

// execTC executes a tc command
// In real implementation with network namespaces:
//   - Would use `ip netns exec <namespace> tc ...`
//   - Would validate interface exists
//   - Would check for CAP_NET_ADMIN capability
//
// For now, this is a placeholder that logs the command
func (nc *NetworkController) execTC(cmd string) error {
	nc.logger.Debug("tc command (dry-run)", zap.String("cmd", cmd))

	// In CI/test environment without root, just log
	// In real deployment, would execute:
	// output, err := exec.Command("sh", "-c", cmd).CombinedOutput()

	// Placeholder: simulate success
	// Real implementation would run the actual tc command
	_ = exec.Command("sh", "-c", "# "+cmd)

	return nil
}

// NetworkStats holds network statistics for a node pair
type NetworkStats struct {
	PacketsSent     uint64
	PacketsReceived uint64
	PacketsDropped  uint64
	BytesSent       uint64
	BytesReceived   uint64
	AvgLatency      time.Duration
	LossRate        float64
}

// GetStats returns network statistics between two nodes
// Placeholder - real implementation would query tc/netstat
func (nc *NetworkController) GetStats(sourceIdx, targetIdx int) *NetworkStats {
	return &NetworkStats{
		PacketsSent:     0,
		PacketsReceived: 0,
		PacketsDropped:  0,
		BytesSent:       0,
		BytesReceived:   0,
		AvgLatency:      0,
		LossRate:        0.0,
	}
}
