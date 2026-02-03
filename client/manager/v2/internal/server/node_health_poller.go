// Package server provides the node health polling service for MESHX Manager.
package server

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/network"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/quic-go/quic-go"
)

// NodeHealthPollerConfig contains configuration for the health poller.
type NodeHealthPollerConfig struct {
	Interval    time.Duration // Polling interval (default: 15s)
	Timeout     time.Duration // Per-probe timeout (default: 5s)
	MaxParallel int           // Max concurrent probes (default: 10)
}

// HealthProbeResult contains the result of a single node probe.
type HealthProbeResult struct {
	NodeID    string
	NodeName  string
	Success   bool
	LatencyMs int64
	Error     string
}

// NodeHealthPoller periodically probes all active nodes and updates their status.
type NodeHealthPoller struct {
	nodes      *store.NodeStore
	networkObs *network.ObservabilityService

	interval    time.Duration
	timeout     time.Duration
	maxParallel int

	stopCh chan struct{}
	wg     sync.WaitGroup
}

// NewNodeHealthPoller creates a new health poller.
func NewNodeHealthPoller(
	nodes *store.NodeStore,
	networkObs *network.ObservabilityService,
	config NodeHealthPollerConfig,
) *NodeHealthPoller {
	// Set defaults
	if config.Interval == 0 {
		config.Interval = 15 * time.Second
	}
	if config.Timeout == 0 {
		config.Timeout = 5 * time.Second
	}
	if config.MaxParallel == 0 {
		config.MaxParallel = 10
	}

	return &NodeHealthPoller{
		nodes:       nodes,
		networkObs:  networkObs,
		interval:    config.Interval,
		timeout:     config.Timeout,
		maxParallel: config.MaxParallel,
		stopCh:      make(chan struct{}),
	}
}

// Start begins the background polling loop.
func (p *NodeHealthPoller) Start() {
	log.Printf("[HealthPoller] Starting background health polling (interval=%s, maxParallel=%d)",
		p.interval, p.maxParallel)

	p.wg.Add(1)
	go func() {
		defer p.wg.Done()

		ticker := time.NewTicker(p.interval)
		defer ticker.Stop()

		// Initial poll on startup (after short delay to let server fully start)
		time.Sleep(2 * time.Second)
		p.pollAllNodes(context.Background())

		for {
			select {
			case <-p.stopCh:
				log.Printf("[HealthPoller] Stopping background health polling")
				return
			case <-ticker.C:
				p.pollAllNodes(context.Background())
			}
		}
	}()
}

// Stop gracefully stops the poller.
func (p *NodeHealthPoller) Stop() {
	close(p.stopCh)
	p.wg.Wait()
	log.Printf("[HealthPoller] Stopped")
}

// probeNode performs a single QUIC probe to a node.
func (p *NodeHealthPoller) probeNode(ctx context.Context, node *store.Node) HealthProbeResult {
	port := node.Port
	if port == 0 {
		port = 4433
	}
	addr := fmt.Sprintf("%s:%d", node.IPAddress, port)

	probeCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	tlsConf := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{"meshx"},
	}

	quicConf := &quic.Config{
		HandshakeIdleTimeout: 3 * time.Second,
		MaxIdleTimeout:       5 * time.Second,
	}

	start := time.Now()
	quicConn, err := quic.DialAddr(probeCtx, addr, tlsConf, quicConf)
	latency := time.Since(start)

	if err != nil {
		errMsg := err.Error()
		if probeCtx.Err() == context.DeadlineExceeded {
			errMsg = fmt.Sprintf("connection timeout - port %d not responding", port)
		}
		return HealthProbeResult{
			NodeID:   node.ID,
			NodeName: node.Name,
			Success:  false,
			Error:    errMsg,
		}
	}
	quicConn.CloseWithError(0, "probe")

	return HealthProbeResult{
		NodeID:    node.ID,
		NodeName:  node.Name,
		Success:   true,
		LatencyMs: latency.Milliseconds(),
	}
}

// pollAllNodes probes all active nodes concurrently.
func (p *NodeHealthPoller) pollAllNodes(ctx context.Context) {
	// Get all nodes that should be polled
	nodes, err := p.nodes.List(store.NodeFilter{})
	if err != nil {
		log.Printf("[HealthPoller] Failed to list nodes: %v", err)
		return
	}

	// Filter to active nodes with IP addresses (relay/exit that are activated or connected)
	var activeNodes []*store.Node
	for i := range nodes {
		node := &nodes[i]
		// Only poll nodes that have IP addresses and are relay/exit
		if node.IPAddress == "" {
			continue
		}
		// Only poll activated or connected nodes (relay/exit)
		if node.Role != store.NodeRoleRelay && node.Role != store.NodeRoleExit {
			continue
		}
		if node.Status == store.NodeStatusActivated || node.Status == store.NodeStatusConnected {
			activeNodes = append(activeNodes, node)
		}
	}

	if len(activeNodes) == 0 {
		return
	}

	log.Printf("[HealthPoller] Polling %d active nodes...", len(activeNodes))

	// Probe nodes concurrently with semaphore
	sem := make(chan struct{}, p.maxParallel)
	var wg sync.WaitGroup
	results := make(chan HealthProbeResult, len(activeNodes))

	for _, node := range activeNodes {
		wg.Add(1)
		go func(n *store.Node) {
			defer wg.Done()
			sem <- struct{}{}        // Acquire
			defer func() { <-sem }() // Release

			result := p.probeNode(ctx, n)
			results <- result
		}(node)
	}

	// Wait and close results channel
	go func() {
		wg.Wait()
		close(results)
	}()

	// Process results
	connectedCount := 0
	offlineCount := 0
	for result := range results {
		if result.Success {
			connectedCount++
		} else {
			offlineCount++
		}
		p.handleHealthProbeResult(result)
	}

	log.Printf("[HealthPoller] Poll complete: %d connected, %d offline", connectedCount, offlineCount)
}

// handleHealthProbeResult processes a single probe result and updates the database.
func (p *NodeHealthPoller) handleHealthProbeResult(result HealthProbeResult) {
	node, err := p.nodes.Get(result.NodeID)
	if err != nil {
		return
	}

	if result.Success {
		// Update LastSeenAt
		now := time.Now()
		if err := p.nodes.UpdateLastSeen(result.NodeID, now); err != nil {
			log.Printf("[HealthPoller] Failed to update LastSeenAt for %s: %v", result.NodeName, err)
		}

		// Transition to connected if was activated
		if node.Status == store.NodeStatusActivated {
			if err := p.nodes.TransitionStatus(result.NodeID, store.NodeStatusConnected); err != nil {
				log.Printf("[HealthPoller] Failed to transition %s to connected: %v", result.NodeName, err)
			} else {
				log.Printf("[HealthPoller] Node %s is now CONNECTED (latency: %dms)",
					result.NodeName, result.LatencyMs)
			}
		}
	} else {
		// Node probe failed
		if node.Status == store.NodeStatusConnected {
			// Was connected, now appears offline - transition back to activated
			if err := p.nodes.TransitionStatus(result.NodeID, store.NodeStatusActivated); err != nil {
				log.Printf("[HealthPoller] Failed to transition %s to activated: %v", result.NodeName, err)
			} else {
				log.Printf("[HealthPoller] Node %s is now OFFLINE: %s", result.NodeName, result.Error)
			}
		}
	}
}
