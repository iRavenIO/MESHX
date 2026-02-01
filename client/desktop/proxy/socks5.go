// Package proxy provides a SOCKS5 proxy server that routes traffic through the MESHX mesh.
//
// Each incoming SOCKS5 connection maps to a MESHX flow via pkg/client.OpenFlow().
// This enables full mesh routing: Client → Entry Relay → Exit Node → Internet.
package proxy

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iRavenIO/MESHX/pkg/client"
	"go.uber.org/zap"
)

// SOCKS5 protocol constants
const (
	socks5Version = 0x05

	// Authentication methods
	authNone         = 0x00
	authNoAcceptable = 0xFF

	// Commands
	cmdConnect = 0x01

	// Address types
	addrIPv4   = 0x01
	addrDomain = 0x03
	addrIPv6   = 0x04

	// Reply codes
	replySuccess          = 0x00
	replyGeneralFailure   = 0x01
	replyConnectionRefused = 0x05
	replyTTLExpired       = 0x06
	replyCommandNotSupported = 0x07
	replyAddrTypeNotSupported = 0x08
)

// SOCKS5Server is a SOCKS5 proxy server that routes connections through the MESHX mesh.
type SOCKS5Server struct {
	// MESHX client for creating flows
	meshClient *client.Client

	// Exit node selection
	exitNodeID []byte

	// Server state
	listener   net.Listener
	addr       string
	running    atomic.Bool
	activeConn sync.WaitGroup

	// Fail-closed state: when true, new connections are rejected
	meshConnected atomic.Bool

	// Statistics
	connCount     atomic.Uint64
	bytesUp       atomic.Uint64
	bytesDown     atomic.Uint64
	flowsFailed   atomic.Uint64
	activeFlows   atomic.Int64
	rejectedConns atomic.Uint64

	// Lifecycle
	ctx    context.Context
	cancel context.CancelFunc

	logger *zap.Logger
}

// Config holds SOCKS5 server configuration.
type Config struct {
	// ListenAddr is the address to listen on (e.g., "127.0.0.1:1080")
	ListenAddr string

	// ExitNodeID is the target exit node (nil for auto-select)
	ExitNodeID []byte

	// Logger for logging
	Logger *zap.Logger
}

// Stats holds server statistics.
type Stats struct {
	ConnectionCount   uint64
	BytesUp           uint64
	BytesDown         uint64
	FlowsFailed       uint64
	ActiveFlows       int64
	RejectedConns     uint64
	MeshConnected     bool
}

// NewSOCKS5Server creates a new SOCKS5 server.
func NewSOCKS5Server(meshClient *client.Client, cfg Config) *SOCKS5Server {
	if cfg.Logger == nil {
		cfg.Logger, _ = zap.NewProduction()
	}

	ctx, cancel := context.WithCancel(context.Background())

	s := &SOCKS5Server{
		meshClient: meshClient,
		exitNodeID: cfg.ExitNodeID,
		addr:       cfg.ListenAddr,
		ctx:        ctx,
		cancel:     cancel,
		logger:     cfg.Logger,
	}

	// Default to connected state - daemon will update this
	s.meshConnected.Store(true)

	return s
}

// Start starts the SOCKS5 server.
func (s *SOCKS5Server) Start() error {
	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.addr, err)
	}

	s.listener = listener
	s.running.Store(true)

	s.logger.Info("SOCKS5 server started",
		zap.String("addr", s.addr))

	go s.acceptLoop()

	return nil
}

// Stop stops the SOCKS5 server.
func (s *SOCKS5Server) Stop() error {
	if !s.running.Load() {
		return nil
	}

	s.running.Store(false)
	s.cancel()

	if s.listener != nil {
		s.listener.Close()
	}

	// Wait for active connections to finish
	done := make(chan struct{})
	go func() {
		s.activeConn.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		s.logger.Warn("Timed out waiting for connections to close")
	}

	s.logger.Info("SOCKS5 server stopped")
	return nil
}

// Addr returns the listening address.
func (s *SOCKS5Server) Addr() string {
	if s.listener != nil {
		return s.listener.Addr().String()
	}
	return s.addr
}

// Stats returns current server statistics.
func (s *SOCKS5Server) Stats() Stats {
	return Stats{
		ConnectionCount:   s.connCount.Load(),
		BytesUp:           s.bytesUp.Load(),
		BytesDown:         s.bytesDown.Load(),
		FlowsFailed:       s.flowsFailed.Load(),
		ActiveFlows:       s.activeFlows.Load(),
		RejectedConns:     s.rejectedConns.Load(),
		MeshConnected:     s.meshConnected.Load(),
	}
}

// SetMeshConnected sets the mesh connection state.
// When false (disconnected), new connections will be rejected with SOCKS5 general failure.
// This implements fail-closed behavior - no traffic leaks to direct internet.
func (s *SOCKS5Server) SetMeshConnected(connected bool) {
	s.meshConnected.Store(connected)
	if connected {
		s.logger.Info("SOCKS5 proxy: mesh connected, accepting connections")
	} else {
		s.logger.Warn("SOCKS5 proxy: mesh disconnected, rejecting new connections (fail-closed)")
	}
}

// IsMeshConnected returns whether the mesh is currently connected.
func (s *SOCKS5Server) IsMeshConnected() bool {
	return s.meshConnected.Load()
}

// SetExitNodeID sets the exit node ID for new connections.
func (s *SOCKS5Server) SetExitNodeID(exitNodeID []byte) {
	s.exitNodeID = exitNodeID
}

// acceptLoop accepts incoming connections.
func (s *SOCKS5Server) acceptLoop() {
	for s.running.Load() {
		conn, err := s.listener.Accept()
		if err != nil {
			if s.running.Load() {
				s.logger.Debug("Failed to accept connection", zap.Error(err))
			}
			continue
		}

		s.activeConn.Add(1)
		s.connCount.Add(1)
		go s.handleConnection(conn)
	}
}

// handleConnection handles a single SOCKS5 connection.
func (s *SOCKS5Server) handleConnection(conn net.Conn) {
	defer s.activeConn.Done()
	defer conn.Close()

	// FAIL-CLOSED CHECK: Reject connection if mesh is not connected
	// This is a critical security property - we never allow traffic to leak
	if !s.meshConnected.Load() {
		s.rejectedConns.Add(1)
		s.logger.Debug("Rejecting connection: mesh not connected (fail-closed)")
		// Complete the SOCKS5 handshake minimally then send failure
		s.rejectConnectionFailClosed(conn)
		return
	}

	// Set read timeout for handshake (10s as per spec)
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	// 1. Handshake: Read version and methods
	version, methods, err := s.readMethods(conn)
	if err != nil {
		s.logger.Debug("Failed to read SOCKS5 methods", zap.Error(err))
		return
	}

	if version != socks5Version {
		s.logger.Debug("Invalid SOCKS version", zap.Uint8("version", version))
		return
	}

	// 2. Select auth method (we only support no auth)
	selectedMethod := byte(authNoAcceptable)
	for _, m := range methods {
		if m == authNone {
			selectedMethod = authNone
			break
		}
	}

	// Send method selection
	if _, err := conn.Write([]byte{socks5Version, selectedMethod}); err != nil {
		s.logger.Debug("Failed to write method selection", zap.Error(err))
		return
	}

	if selectedMethod == authNoAcceptable {
		s.logger.Debug("No acceptable auth method")
		return
	}

	// 3. Read connect request (10s timeout)
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	cmd, addrType, destAddr, destPort, err := s.readRequest(conn)
	if err != nil {
		s.logger.Debug("Failed to read SOCKS5 request", zap.Error(err))
		return
	}

	// Only support CONNECT command
	if cmd != cmdConnect {
		s.sendReply(conn, replyCommandNotSupported, nil, 0)
		return
	}

	// Format destination as "host:port"
	dest := net.JoinHostPort(destAddr, strconv.Itoa(int(destPort)))

	s.logger.Debug("SOCKS5 CONNECT request",
		zap.String("dest", dest),
		zap.Uint8("addr_type", addrType))

	// FAIL-CLOSED CHECK again before opening flow (mesh could disconnect during handshake)
	if !s.meshConnected.Load() {
		s.rejectedConns.Add(1)
		s.logger.Debug("Rejecting connection mid-handshake: mesh disconnected (fail-closed)",
			zap.String("dest", dest))
		s.sendReply(conn, replyGeneralFailure, nil, 0)
		return
	}

	// Clear deadline for data transfer
	conn.SetReadDeadline(time.Time{})

	// 4. Open MESHX flow to destination (10s timeout for connect)
	flowCtx, flowCancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer flowCancel()

	flowConn, err := s.meshClient.OpenFlow(flowCtx, s.exitNodeID, dest)
	if err != nil {
		s.logger.Debug("Failed to open MESHX flow",
			zap.String("dest", dest),
			zap.Error(err))
		s.flowsFailed.Add(1)
		s.sendReply(conn, replyGeneralFailure, nil, 0)
		return
	}
	defer flowConn.Close()

	// Track active flows
	s.activeFlows.Add(1)
	defer s.activeFlows.Add(-1)

	// 5. Send success reply
	// Use 0.0.0.0:0 as bound address since we don't have a direct IP
	boundAddr := net.IPv4(0, 0, 0, 0)
	if err := s.sendReply(conn, replySuccess, boundAddr, 0); err != nil {
		s.logger.Debug("Failed to send success reply", zap.Error(err))
		return
	}

	// 6. Relay data between client and MESHX flow
	s.relay(conn, flowConn, dest)
}

// rejectConnectionFailClosed handles rejecting a connection when mesh is disconnected.
// Completes minimal SOCKS5 handshake then sends general failure.
func (s *SOCKS5Server) rejectConnectionFailClosed(conn net.Conn) {
	// Set short timeout for this rejection flow
	conn.SetDeadline(time.Now().Add(5 * time.Second))

	// Read version and methods
	version, methods, err := s.readMethods(conn)
	if err != nil {
		return
	}
	if version != socks5Version {
		return
	}

	// Accept no-auth method to complete handshake
	selectedMethod := byte(authNoAcceptable)
	for _, m := range methods {
		if m == authNone {
			selectedMethod = authNone
			break
		}
	}

	// Send method selection
	conn.Write([]byte{socks5Version, selectedMethod})
	if selectedMethod == authNoAcceptable {
		return
	}

	// Read connect request
	_, _, _, _, err = s.readRequest(conn)
	if err != nil {
		return
	}

	// Send general failure with explicit message in log
	s.logger.Info("SOCKS5 connection rejected: mesh not connected (fail-closed policy)")
	s.sendReply(conn, replyGeneralFailure, nil, 0)
}

// readMethods reads the SOCKS5 authentication methods.
func (s *SOCKS5Server) readMethods(conn net.Conn) (version byte, methods []byte, err error) {
	// Read version and number of methods
	header := make([]byte, 2)
	if _, err := io.ReadFull(conn, header); err != nil {
		return 0, nil, err
	}

	version = header[0]
	numMethods := int(header[1])

	if numMethods == 0 {
		return version, nil, nil
	}

	methods = make([]byte, numMethods)
	if _, err := io.ReadFull(conn, methods); err != nil {
		return 0, nil, err
	}

	return version, methods, nil
}

// readRequest reads the SOCKS5 connect request.
func (s *SOCKS5Server) readRequest(conn net.Conn) (cmd, addrType byte, addr string, port uint16, err error) {
	// Read VER, CMD, RSV, ATYP
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return 0, 0, "", 0, err
	}

	if header[0] != socks5Version {
		return 0, 0, "", 0, fmt.Errorf("invalid version: %d", header[0])
	}

	cmd = header[1]
	addrType = header[3]

	// Read address based on type
	switch addrType {
	case addrIPv4:
		// 4 bytes IPv4
		ipBytes := make([]byte, 4)
		if _, err := io.ReadFull(conn, ipBytes); err != nil {
			return 0, 0, "", 0, err
		}
		addr = net.IP(ipBytes).String()

	case addrIPv6:
		// 16 bytes IPv6
		ipBytes := make([]byte, 16)
		if _, err := io.ReadFull(conn, ipBytes); err != nil {
			return 0, 0, "", 0, err
		}
		addr = net.IP(ipBytes).String()

	case addrDomain:
		// 1 byte length + domain
		lenBuf := make([]byte, 1)
		if _, err := io.ReadFull(conn, lenBuf); err != nil {
			return 0, 0, "", 0, err
		}
		domainLen := int(lenBuf[0])
		domain := make([]byte, domainLen)
		if _, err := io.ReadFull(conn, domain); err != nil {
			return 0, 0, "", 0, err
		}
		addr = string(domain)

	default:
		return 0, 0, "", 0, fmt.Errorf("unsupported address type: %d", addrType)
	}

	// Read port (2 bytes, big endian)
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(conn, portBuf); err != nil {
		return 0, 0, "", 0, err
	}
	port = binary.BigEndian.Uint16(portBuf)

	return cmd, addrType, addr, port, nil
}

// sendReply sends a SOCKS5 reply.
func (s *SOCKS5Server) sendReply(conn net.Conn, reply byte, boundAddr net.IP, boundPort uint16) error {
	// Default to IPv4 zeros
	if boundAddr == nil {
		boundAddr = net.IPv4(0, 0, 0, 0)
	}

	// Determine address type
	var addrType byte
	var addrBytes []byte
	if ip4 := boundAddr.To4(); ip4 != nil {
		addrType = addrIPv4
		addrBytes = ip4
	} else {
		addrType = addrIPv6
		addrBytes = boundAddr.To16()
	}

	// Build reply: VER, REP, RSV, ATYP, BND.ADDR, BND.PORT
	buf := make([]byte, 4+len(addrBytes)+2)
	buf[0] = socks5Version
	buf[1] = reply
	buf[2] = 0x00 // Reserved
	buf[3] = addrType
	copy(buf[4:], addrBytes)
	binary.BigEndian.PutUint16(buf[4+len(addrBytes):], boundPort)

	_, err := conn.Write(buf)
	return err
}

// relay copies data bidirectionally between client and MESHX flow.
func (s *SOCKS5Server) relay(clientConn net.Conn, flowConn *client.FlowConn, dest string) {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(2)

	// Client -> MESHX (upstream)
	go func() {
		defer wg.Done()
		defer cancel()
		s.logger.Debug("Starting upstream relay", zap.String("dest", dest))
		n, err := io.Copy(flowConn, clientConn)
		s.bytesUp.Add(uint64(n))
		s.logger.Debug("Upstream relay finished",
			zap.String("dest", dest),
			zap.Int64("bytes", n),
			zap.Error(err))
		if err != nil && ctx.Err() == nil {
			s.logger.Debug("Upstream copy error",
				zap.String("dest", dest),
				zap.Error(err))
		}
	}()

	// MESHX -> Client (downstream)
	go func() {
		defer wg.Done()
		defer cancel()
		n, err := io.Copy(clientConn, flowConn)
		s.bytesDown.Add(uint64(n))
		if err != nil && ctx.Err() == nil {
			s.logger.Debug("Downstream copy error",
				zap.String("dest", dest),
				zap.Error(err))
		}
	}()

	// Wait for either direction to complete
	wg.Wait()

	s.logger.Debug("Connection closed",
		zap.String("dest", dest))
}
