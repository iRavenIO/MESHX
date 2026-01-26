package transport

import (
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane"
)

// FlowSimulator simulates a simplified flow for harness testing.
// This is NOT production code - it's harness-only for measuring transport metrics.
type FlowSimulator struct {
	flowID        [16]byte
	client        *Endpoint
	exit          *Endpoint
	relays        []string
	chunkSize     int
	metrics       *dataplane.FlowMetrics
	mu            sync.Mutex

	// Flow state
	established   bool
	nextSeq       uint64
	lastDelivered uint64
	deliveryTimes map[uint64]time.Time // seq -> delivery time

	// Failover tracking
	lastGoodDelivery   time.Time
	failoverStarted    time.Time
	failoverRecovered  time.Time
	currentPath        string
	pathSwitches       uint64
	perPathBytes       map[string]uint64
}

// NewFlowSimulator creates a new flow simulator.
func NewFlowSimulator(client, exit *Endpoint, relays []string) *FlowSimulator {
	return &FlowSimulator{
		client:        client,
		exit:          exit,
		relays:        relays,
		chunkSize:     16384, // 16 KB chunks
		metrics:       dataplane.NewFlowMetrics(),
		deliveryTimes: make(map[uint64]time.Time),
		perPathBytes:  make(map[string]uint64),
		currentPath:   relays[0], // Start with first relay
	}
}

// Setup performs the flow setup handshake.
func (fs *FlowSimulator) Setup() error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	// Record flow initiation
	fs.metrics.RecordFlowEstablished()

	// Simulate handshake (simplified - just a control message exchange)
	setupMsg := []byte("FLOW_SETUP")
	err := fs.client.Send(fs.exit.NodeID(), setupMsg, KindControl)
	if err != nil {
		return fmt.Errorf("send setup: %w", err)
	}

	// Wait for setup ack (simplified - just timing)
	time.Sleep(20 * time.Millisecond) // Simulate RTT

	fs.established = true
	fs.metrics.RecordFirstByteReceived()

	return nil
}

// SendChunk sends a single chunk through the current path.
func (fs *FlowSimulator) SendChunk(payload []byte) error {
	fs.mu.Lock()
	fs.nextSeq++
	path := fs.currentPath
	fs.mu.Unlock()

	// Record chunk sent
	fs.metrics.RecordChunkSent(len(payload))

	// Track per-path bytes
	fs.mu.Lock()
	fs.perPathBytes[path] += uint64(len(payload))
	fs.mu.Unlock()

	// Send through endpoint (which routes through NetSim)
	err := fs.client.Send(fs.exit.NodeID(), payload, KindData)
	if err != nil {
		// Packet may be dropped by NetSim (loss/blackhole)
		// This is expected behavior, not an error we propagate
		return nil
	}

	return nil
}

// ProcessDelivery simulates delivery of a chunk at the receiver.
// In a real implementation, this would be called by the exit node's receive loop.
func (fs *FlowSimulator) ProcessDelivery(seq uint64, deliveredAt time.Time) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	// Track delivery time
	fs.deliveryTimes[seq] = deliveredAt

	// Check for out-of-order delivery
	outOfOrder := seq != fs.lastDelivered+1

	// Record chunk delivered
	fs.metrics.RecordChunkDelivered(fs.chunkSize, outOfOrder)

	if !outOfOrder {
		fs.lastDelivered = seq
		fs.lastGoodDelivery = deliveredAt
	}

	// Check if we're recovering from failover
	if !fs.failoverStarted.IsZero() && fs.failoverRecovered.IsZero() {
		// First contiguous delivery after failover started
		if !outOfOrder {
			fs.failoverRecovered = deliveredAt
			fs.metrics.RecordFailoverRecovered()
		}
	}
}

// SwitchPath switches to a different relay path.
func (fs *FlowSimulator) SwitchPath(newPath string) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.currentPath != newPath {
		fs.currentPath = newPath
		fs.pathSwitches++
		fs.metrics.RecordPathSwitch()

		// If this is the first path switch, mark failover start
		if fs.failoverStarted.IsZero() {
			fs.failoverStarted = time.Now()
			fs.metrics.RecordFailoverStart()
		}
	}
}

// Close closes the flow.
func (fs *FlowSimulator) Close() {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	fs.metrics.RecordFlowClosed()
}

// GetMetrics returns the flow metrics.
func (fs *FlowSimulator) GetMetrics() *dataplane.FlowMetrics {
	return fs.metrics
}

// GetPerPathBytes returns bytes sent per path.
func (fs *FlowSimulator) GetPerPathBytes() map[string]uint64 {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	result := make(map[string]uint64)
	for k, v := range fs.perPathBytes {
		result[k] = v
	}
	return result
}

// GetPathSwitches returns the number of path switches.
func (fs *FlowSimulator) GetPathSwitches() uint64 {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.pathSwitches
}

// ComputeFailoverDisruption computes failover disruption time.
func (fs *FlowSimulator) ComputeFailoverDisruption() time.Duration {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.failoverStarted.IsZero() || fs.failoverRecovered.IsZero() {
		return 0
	}

	return fs.failoverRecovered.Sub(fs.failoverStarted)
}
