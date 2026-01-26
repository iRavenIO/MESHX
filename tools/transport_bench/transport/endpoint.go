package transport

import (
	"fmt"
	"sync"

	"github.com/iRavenIO/MESHX/tools/transport_bench/netsim"
)

// Endpoint represents a transport endpoint for a node in the harness.
// It provides Send/Recv interfaces and routes through NetSim.
type Endpoint struct {
	nodeID   string
	ns       *netsim.NetSim
	recvCh   chan *Envelope
	stopCh   chan struct{}
	wg       sync.WaitGroup
	mu       sync.Mutex
	stopped  bool

	// Statistics
	sentPkts     uint64
	receivedPkts uint64
	sentBytes    uint64
	receivedBytes uint64
}

// NewEndpoint creates a new transport endpoint.
func NewEndpoint(nodeID string, ns *netsim.NetSim) *Endpoint {
	return &Endpoint{
		nodeID: nodeID,
		ns:     ns,
		recvCh: make(chan *Envelope, 1000), // Buffered to avoid blocking
		stopCh: make(chan struct{}),
	}
}

// Start begins processing received messages for this endpoint.
func (ep *Endpoint) Start(neighbors []string) error {
	// Start receiver goroutines for each neighbor
	for _, neighbor := range neighbors {
		recvChan, err := ep.ns.Recv(netsim.NodeID(neighbor), netsim.NodeID(ep.nodeID))
		if err != nil {
			return fmt.Errorf("start recv from %s: %w", neighbor, err)
		}

		ep.wg.Add(1)
		go ep.recvLoop(neighbor, recvChan)
	}

	return nil
}

// Stop halts the endpoint.
func (ep *Endpoint) Stop() {
	ep.mu.Lock()
	if ep.stopped {
		ep.mu.Unlock()
		return
	}
	ep.stopped = true
	ep.mu.Unlock()

	close(ep.stopCh)
	ep.wg.Wait()
	close(ep.recvCh)
}

// Send sends a message to another node through NetSim.
func (ep *Endpoint) Send(toNode string, payload []byte, kind MessageKind) error {
	ep.mu.Lock()
	if ep.stopped {
		ep.mu.Unlock()
		return fmt.Errorf("endpoint stopped")
	}
	ep.mu.Unlock()

	err := ep.ns.Send(netsim.NodeID(ep.nodeID), netsim.NodeID(toNode), payload)
	if err != nil {
		return fmt.Errorf("send to %s: %w", toNode, err)
	}

	ep.mu.Lock()
	ep.sentPkts++
	ep.sentBytes += uint64(len(payload))
	ep.mu.Unlock()

	return nil
}

// Recv returns the receive channel for incoming messages.
func (ep *Endpoint) Recv() <-chan *Envelope {
	return ep.recvCh
}

// recvLoop processes incoming messages from a neighbor.
func (ep *Endpoint) recvLoop(neighbor string, recvChan <-chan []byte) {
	defer ep.wg.Done()

	for {
		select {
		case <-ep.stopCh:
			return
		case data, ok := <-recvChan:
			if !ok {
				return
			}

			envelope := &Envelope{
				FromNode: neighbor,
				ToNode:   ep.nodeID,
				Payload:  data,
				Size:     len(data),
			}

			// Update statistics
			ep.mu.Lock()
			ep.receivedPkts++
			ep.receivedBytes += uint64(len(data))
			ep.mu.Unlock()

			// Forward to application
			select {
			case ep.recvCh <- envelope:
			case <-ep.stopCh:
				return
			default:
				// Receive buffer full, drop (should not happen with proper sizing)
			}
		}
	}
}

// Stats returns endpoint statistics.
type EndpointStats struct {
	SentPkts      uint64
	ReceivedPkts  uint64
	SentBytes     uint64
	ReceivedBytes uint64
}

// GetStats returns endpoint statistics.
func (ep *Endpoint) GetStats() EndpointStats {
	ep.mu.Lock()
	defer ep.mu.Unlock()

	return EndpointStats{
		SentPkts:      ep.sentPkts,
		ReceivedPkts:  ep.receivedPkts,
		SentBytes:     ep.sentBytes,
		ReceivedBytes: ep.receivedBytes,
	}
}

// NodeID returns the node ID for this endpoint.
func (ep *Endpoint) NodeID() string {
	return ep.nodeID
}
