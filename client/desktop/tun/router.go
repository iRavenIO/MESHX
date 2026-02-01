// Package tun provides packet routing logic for the MESHX desktop client.
package tun

import (
	"encoding/binary"
	"net"
	"sync"
)

// RoutingTable manages packet routing decisions.
type RoutingTable struct {
	// excludedNets are CIDRs that bypass the tunnel
	excludedNets []*net.IPNet

	// includedNets are CIDRs that go through the tunnel (nil = full tunnel)
	includedNets []*net.IPNet

	// exitEndpoint is the current exit node's real endpoint (excluded from tunnel)
	exitEndpoint net.IP

	mu sync.RWMutex
}

// NewRoutingTable creates a new routing table.
func NewRoutingTable() *RoutingTable {
	return &RoutingTable{}
}

// SetExcludedRoutes sets the CIDR ranges that bypass the tunnel.
func (rt *RoutingTable) SetExcludedRoutes(nets []*net.IPNet) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.excludedNets = nets
}

// SetIncludedRoutes sets the CIDR ranges that go through the tunnel.
// Pass nil for full tunnel mode.
func (rt *RoutingTable) SetIncludedRoutes(nets []*net.IPNet) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.includedNets = nets
}

// SetExitEndpoint sets the exit node's real IP (excluded from tunnel).
func (rt *RoutingTable) SetExitEndpoint(ip net.IP) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.exitEndpoint = ip
}

// RouteDecision represents the routing decision for a packet.
type RouteDecision int

const (
	// RouteTunnel means the packet should go through the MESHX tunnel.
	RouteTunnel RouteDecision = iota

	// RouteBypass means the packet should bypass the tunnel (go direct).
	RouteBypass

	// RouteDrop means the packet should be dropped.
	RouteDrop
)

// Decide determines how to route a packet based on its destination.
func (rt *RoutingTable) Decide(packet []byte) RouteDecision {
	if len(packet) < 20 {
		return RouteDrop
	}

	// Extract destination IP from IP header
	version := packet[0] >> 4
	var destIP net.IP

	switch version {
	case 4:
		if len(packet) < 20 {
			return RouteDrop
		}
		destIP = net.IP(packet[16:20])
	case 6:
		if len(packet) < 40 {
			return RouteDrop
		}
		destIP = net.IP(packet[24:40])
	default:
		return RouteDrop
	}

	rt.mu.RLock()
	defer rt.mu.RUnlock()

	// Check if destination is the exit endpoint (always bypass)
	if rt.exitEndpoint != nil && rt.exitEndpoint.Equal(destIP) {
		return RouteBypass
	}

	// Check excluded routes (bypass)
	for _, net := range rt.excludedNets {
		if net.Contains(destIP) {
			return RouteBypass
		}
	}

	// If we have included routes, only tunnel those
	if len(rt.includedNets) > 0 {
		for _, net := range rt.includedNets {
			if net.Contains(destIP) {
				return RouteTunnel
			}
		}
		return RouteBypass
	}

	// Full tunnel mode: everything goes through
	return RouteTunnel
}

// Router handles packet routing between TUN and MESHX flows.
type Router struct {
	tun          Adapter
	routingTable *RoutingTable

	// Callbacks
	onTunnelPacket func(packet []byte) error
	onBypassPacket func(packet []byte) error

	running bool
	stopCh  chan struct{}
	wg      sync.WaitGroup
	mu      sync.Mutex
}

// NewRouter creates a new packet router.
func NewRouter(tun Adapter) *Router {
	return &Router{
		tun:          tun,
		routingTable: NewRoutingTable(),
		stopCh:       make(chan struct{}),
	}
}

// RoutingTable returns the router's routing table for configuration.
func (r *Router) RoutingTable() *RoutingTable {
	return r.routingTable
}

// OnTunnelPacket sets the callback for packets that should go through the tunnel.
func (r *Router) OnTunnelPacket(fn func(packet []byte) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onTunnelPacket = fn
}

// OnBypassPacket sets the callback for packets that should bypass the tunnel.
func (r *Router) OnBypassPacket(fn func(packet []byte) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onBypassPacket = fn
}

// Start begins routing packets from the TUN interface.
func (r *Router) Start() error {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return ErrTUNAlreadyRunning
	}
	r.running = true
	r.stopCh = make(chan struct{})
	r.mu.Unlock()

	r.wg.Add(1)
	go r.routeLoop()

	return nil
}

// Stop halts packet routing.
func (r *Router) Stop() error {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return ErrTUNNotRunning
	}
	r.running = false
	close(r.stopCh)
	r.mu.Unlock()

	r.wg.Wait()
	return nil
}

// routeLoop reads packets from TUN and routes them.
func (r *Router) routeLoop() {
	defer r.wg.Done()

	for {
		select {
		case <-r.stopCh:
			return
		default:
		}

		packet, err := r.tun.Read()
		if err != nil {
			// Check if we're stopping
			select {
			case <-r.stopCh:
				return
			default:
				continue
			}
		}

		decision := r.routingTable.Decide(packet)

		r.mu.Lock()
		tunnelCb := r.onTunnelPacket
		bypassCb := r.onBypassPacket
		r.mu.Unlock()

		switch decision {
		case RouteTunnel:
			if tunnelCb != nil {
				_ = tunnelCb(packet)
			}
		case RouteBypass:
			if bypassCb != nil {
				_ = bypassCb(packet)
			}
		case RouteDrop:
			// Silently drop
		}
	}
}

// InjectPacket sends a packet to the TUN interface (from MESHX to local).
func (r *Router) InjectPacket(packet []byte) error {
	_, err := r.tun.Write(packet)
	return err
}

// ParseIPHeader extracts basic information from an IP packet header.
type IPHeader struct {
	Version  int
	Protocol int
	SrcIP    net.IP
	DstIP    net.IP
	Length   int
}

// ParseIPHeader extracts header information from a raw IP packet.
func ParseIPHeader(packet []byte) (*IPHeader, error) {
	if len(packet) < 1 {
		return nil, ErrTUNNotAvailable
	}

	version := int(packet[0] >> 4)

	switch version {
	case 4:
		if len(packet) < 20 {
			return nil, ErrTUNNotAvailable
		}
		return &IPHeader{
			Version:  4,
			Protocol: int(packet[9]),
			SrcIP:    net.IP(packet[12:16]),
			DstIP:    net.IP(packet[16:20]),
			Length:   int(binary.BigEndian.Uint16(packet[2:4])),
		}, nil

	case 6:
		if len(packet) < 40 {
			return nil, ErrTUNNotAvailable
		}
		return &IPHeader{
			Version:  6,
			Protocol: int(packet[6]), // Next Header
			SrcIP:    net.IP(packet[8:24]),
			DstIP:    net.IP(packet[24:40]),
			Length:   int(binary.BigEndian.Uint16(packet[4:6])) + 40,
		}, nil

	default:
		return nil, ErrTUNNotAvailable
	}
}
