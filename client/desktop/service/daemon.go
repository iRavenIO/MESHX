// Package service provides the background daemon for the MESHX desktop client.
//
// The daemon orchestrates:
// - MESHX client connection via pkg/client
// - SOCKS5 proxy for application traffic (MVP mode)
// - TUN interface management (advanced mode)
// - Exit node selection
// - Connection state machine
package service

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/desktop/connection"
	"github.com/iRavenIO/MESHX/client/desktop/exit"
	"github.com/iRavenIO/MESHX/client/desktop/identity"
	"github.com/iRavenIO/MESHX/client/desktop/proxy"
	"github.com/iRavenIO/MESHX/client/desktop/tun"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/pkg/client"
	"go.uber.org/zap"
)

// TransportMode determines how traffic enters the mesh.
type TransportMode string

const (
	// ModeSocks5 routes traffic via a local SOCKS5 proxy (MVP mode).
	// Requires applications to be configured to use the proxy.
	ModeSocks5 TransportMode = "socks5"

	// ModeTUN routes all system traffic via TUN interface (advanced mode).
	// Requires elevated privileges and platform-specific drivers.
	ModeTUN TransportMode = "tun"
)

// DaemonConfig holds daemon configuration.
type DaemonConfig struct {
	// DataDir is the directory for persistent data.
	DataDir string

	// TransportMode determines how traffic enters the mesh.
	TransportMode TransportMode

	// Socks5Addr is the listen address for SOCKS5 mode (e.g., "127.0.0.1:1080").
	Socks5Addr string

	// ExitPreferences for exit node selection.
	ExitPreferences exit.Preferences

	// TUNConfig holds TUN interface configuration (for ModeTUN).
	TUNConfig tun.Config

	// ConnectionConfig holds connection manager configuration.
	ConnectionConfig connection.Config

	// Logger for logging.
	Logger *zap.Logger
}

// DefaultDaemonConfig returns sensible defaults.
func DefaultDaemonConfig() DaemonConfig {
	logger, _ := zap.NewProduction()
	return DaemonConfig{
		TransportMode:    ModeSocks5,
		Socks5Addr:       "127.0.0.1:1080",
		TUNConfig:        tun.DefaultConfig(),
		ConnectionConfig: connection.DefaultConfig(),
		Logger:           logger,
	}
}

// Daemon is the main background service.
type Daemon struct {
	config DaemonConfig

	// Components
	identityMgr   *identity.Manager
	connectionMgr *connection.Manager
	exitRegistry  *exit.Registry
	exitSelector  *exit.Selector
	ipcServer     *IPCServer

	// Transport layer (one or the other based on mode)
	socks5Server *proxy.SOCKS5Server
	tunAdapter   tun.Adapter
	router       *tun.Router

	// MESHX client (created on connect)
	meshClient *client.Client

	// Current connection info
	currentEntryRelay string
	currentExitNodeID []byte

	// Lifecycle
	running bool
	mu      sync.RWMutex
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup

	logger *zap.Logger
}

// NewDaemon creates a new daemon.
func NewDaemon(cfg DaemonConfig) (*Daemon, error) {
	ctx, cancel := context.WithCancel(context.Background())

	if cfg.Logger == nil {
		cfg.Logger, _ = zap.NewProduction()
	}

	// Initialize components
	identityMgr := identity.NewManager(cfg.DataDir)
	connectionMgr := connection.NewManager(cfg.ConnectionConfig)
	exitRegistry := exit.NewRegistry()
	exitSelector := exit.NewSelector(exitRegistry)

	// Apply exit preferences if provided
	if cfg.ExitPreferences.Mode != 0 || cfg.ExitPreferences.PreferredCountry != "" {
		exitSelector.SetPreferences(cfg.ExitPreferences)
	}

	d := &Daemon{
		config:        cfg,
		identityMgr:   identityMgr,
		connectionMgr: connectionMgr,
		exitRegistry:  exitRegistry,
		exitSelector:  exitSelector,
		ctx:           ctx,
		cancel:        cancel,
		logger:        cfg.Logger,
	}

	// Initialize transport layer based on mode
	if cfg.TransportMode == ModeTUN {
		d.tunAdapter = tun.NewAdapter()
		d.router = tun.NewRouter(d.tunAdapter)
		d.router.OnTunnelPacket(d.handleTunnelPacket)
	}

	// Create IPC server
	d.ipcServer = NewIPCServer(d, identityMgr, connectionMgr, exitSelector, exitRegistry)

	// Bootstrap exit candidates from identity seeds (Phase 5.8)
	d.bootstrapExitNodesFromSeeds()

	return d, nil
}

// bootstrapExitNodesFromSeeds pre-populates the exit registry with nodes from identity seeds.
// This ensures exit nodes are available even before gossip discovery completes.
func (d *Daemon) bootstrapExitNodesFromSeeds() {
	ident, err := d.identityMgr.GetIdentity()
	if err != nil || ident == nil {
		return
	}
	d.bootstrapExitNodesFromSeedsWithIdent(ident)
}

// bootstrapExitNodesFromSeedsWithIdent pre-populates the exit registry using a loaded identity.
func (d *Daemon) bootstrapExitNodesFromSeedsWithIdent(ident *identity.Identity) {
	if ident == nil || len(ident.Seeds) < 2 {
		return
	}

	// The first seed is typically the relay, subsequent seeds are exit nodes
	for i, seed := range ident.Seeds {
		if i == 0 {
			continue // Skip first seed (relay)
		}

		// Create a simple exit candidate from the seed
		// Use host part as a pseudo-node-id (will be replaced when gossip discovers real node ID)
		host, _, err := net.SplitHostPort(seed)
		if err != nil {
			continue
		}

		// Create a deterministic node ID from the seed address
		nodeID := make([]byte, 32)
		copy(nodeID, []byte(host))

		candidate := &exit.Candidate{
			NodeID:      nodeID,
			Endpoints:   []string{seed},
			Country:     "Unknown",
			Region:      "Bootstrap",
			Reliability: 0.8,
			Load:        0.5,
		}

		d.exitRegistry.AddCandidate(candidate)
		d.logger.Info("Bootstrapped exit candidate from seed",
			zap.String("seed", seed))
	}
}

// Start starts the daemon.
func (d *Daemon) Start() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.running {
		return fmt.Errorf("daemon already running")
	}

	// Start IPC server
	if err := d.ipcServer.Start(d.config.DataDir); err != nil {
		return fmt.Errorf("failed to start IPC server: %w", err)
	}

	d.running = true

	d.logger.Info("Daemon started",
		zap.String("mode", string(d.config.TransportMode)),
		zap.String("data_dir", d.config.DataDir))

	return nil
}

// Stop stops the daemon.
func (d *Daemon) Stop() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.running {
		return nil
	}

	d.cancel()

	// Disconnect if connected
	if d.connectionMgr.State() != connection.StateDisconnected {
		d.disconnectInternal(context.Background())
	}

	// Stop IPC server
	d.ipcServer.Stop()

	// Wait for goroutines
	d.wg.Wait()

	d.running = false

	d.logger.Info("Daemon stopped")
	return nil
}

// Connect initiates a connection to the MESHX network.
func (d *Daemon) Connect(ctx context.Context, exitNodeID []byte, entryRelay string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Check identity
	ident, err := d.identityMgr.GetIdentity()
	if err != nil {
		return identity.ErrNoIdentity
	}

	// Bootstrap exit candidates from seeds if registry is empty
	if d.exitRegistry.Size() == 0 {
		d.bootstrapExitNodesFromSeedsWithIdent(ident)
	}

	// Determine entry relay
	if entryRelay == "" {
		if len(ident.Seeds) > 0 {
			entryRelay = ident.Seeds[0]
		} else {
			return fmt.Errorf("no entry relay available")
		}
	}

	// Select exit if not specified
	if len(exitNodeID) == 0 {
		result, err := d.exitSelector.SelectWithResult()
		if err != nil {
			// Last resort: try first available
			d.logger.Warn("Exit selection failed, using first available", zap.Error(err))
			candidates := d.exitRegistry.GetAllCandidates()
			if len(candidates) > 0 {
				exitNodeID = candidates[0].NodeID
				d.logger.Info("Selected exit: fallback to first available",
					zap.String("country", candidates[0].Country))
			}
		} else {
			exitNodeID = result.Candidate.NodeID
			// Log the selection with reason
			d.logger.Info(result.FormatSelectionLog(),
				zap.String("country", result.ActualCountry),
				zap.String("reason", string(result.Reason)),
				zap.Bool("failed_over", result.FailedOver))
		}
	}

	// Store for reconnection
	d.currentEntryRelay = entryRelay
	d.currentExitNodeID = exitNodeID

	// Initiate connection state machine
	if err := d.connectionMgr.Connect(ctx, exitNodeID, entryRelay); err != nil {
		return err
	}

	// Start connection in background
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		d.connectAsync(ctx, ident, exitNodeID, entryRelay)
	}()

	return nil
}

// connectAsync performs the actual connection asynchronously.
func (d *Daemon) connectAsync(ctx context.Context, ident *identity.Identity, exitNodeID []byte, entryRelay string) {
	// Get exit candidate info for status
	candidate, err := d.exitRegistry.GetCandidate(exitNodeID)
	if err != nil {
		candidate = &exit.Candidate{
			NodeID:  exitNodeID,
			Country: "Unknown",
			Region:  "Unknown",
		}
	}

	d.logger.Info("Connecting to MESHX network",
		zap.String("entry_relay", entryRelay),
		zap.String("exit_country", candidate.Country))

	// Create crypto.IdentityKey from identity
	identityKey := &crypto.IdentityKey{
		PrivateKey: ident.PrivateKey,
		PublicKey:  ident.PublicKey,
	}

	// Create MESHX client using pkg/client
	meshClient, err := client.New(&client.Config{
		IdentityKey: identityKey,
		Logger:      d.logger,
	})
	if err != nil {
		d.connectionMgr.SetError(fmt.Errorf("failed to create MESHX client: %w", err))
		return
	}

	// Connect to entry relay
	if err := meshClient.Connect(ctx, entryRelay); err != nil {
		d.connectionMgr.SetError(fmt.Errorf("failed to connect to entry relay: %w", err))
		return
	}

	d.meshClient = meshClient

	// Start transport layer
	switch d.config.TransportMode {
	case ModeSocks5:
		if err := d.startSocks5(exitNodeID); err != nil {
			meshClient.Close()
			d.meshClient = nil
			d.connectionMgr.SetError(fmt.Errorf("failed to start SOCKS5: %w", err))
			return
		}

	case ModeTUN:
		if err := d.startTUN(exitNodeID); err != nil {
			meshClient.Close()
			d.meshClient = nil
			d.connectionMgr.SetError(fmt.Errorf("failed to start TUN: %w", err))
			return
		}
	}

	// Determine exit IP (placeholder - would come from actual connection)
	exitIP := net.ParseIP("10.0.0.1")

	// Mark as connected
	d.connectionMgr.SetConnected(candidate.Country, candidate.Region, exitIP)

	// Update SOCKS5 fail-closed state
	if d.socks5Server != nil {
		d.socks5Server.SetMeshConnected(true)
	}

	d.logger.Info("Connected to MESHX network",
		zap.String("entry_relay", entryRelay),
		zap.String("exit_country", candidate.Country),
		zap.String("mode", string(d.config.TransportMode)))

	// Start statistics loop
	d.wg.Add(1)
	go d.statsLoop()
}

// startSocks5 starts the SOCKS5 proxy server.
func (d *Daemon) startSocks5(exitNodeID []byte) error {
	d.socks5Server = proxy.NewSOCKS5Server(d.meshClient, proxy.Config{
		ListenAddr: d.config.Socks5Addr,
		ExitNodeID: exitNodeID,
		Logger:     d.logger,
	})

	if err := d.socks5Server.Start(); err != nil {
		return err
	}

	d.logger.Info("SOCKS5 proxy started",
		zap.String("addr", d.socks5Server.Addr()))

	return nil
}

// startTUN starts the TUN interface.
func (d *Daemon) startTUN(exitNodeID []byte) error {
	// Create TUN interface
	if err := d.tunAdapter.Create(d.config.TUNConfig); err != nil {
		return fmt.Errorf("TUN create failed: %w", err)
	}

	// Start TUN
	if err := d.tunAdapter.Start(); err != nil {
		d.tunAdapter.Close()
		return fmt.Errorf("TUN start failed: %w", err)
	}

	// Start router
	if err := d.router.Start(); err != nil {
		d.tunAdapter.Close()
		return fmt.Errorf("router start failed: %w", err)
	}

	// Configure routing
	d.router.RoutingTable().SetExitEndpoint(net.ParseIP(d.currentEntryRelay))

	return nil
}

// statsLoop periodically updates connection statistics.
func (d *Daemon) statsLoop() {
	defer d.wg.Done()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			if d.connectionMgr.State() != connection.StateConnected {
				return
			}

			// Get stats from appropriate transport
			switch d.config.TransportMode {
			case ModeSocks5:
				if d.socks5Server != nil {
					stats := d.socks5Server.Stats()
					d.connectionMgr.UpdateStats(stats.BytesUp, stats.BytesDown, 0)
				}
			case ModeTUN:
				if d.tunAdapter != nil {
					stats := d.tunAdapter.Stats()
					d.connectionMgr.UpdateStats(stats.BytesOut, stats.BytesIn, 0)
				}
			}
		}
	}
}

// handleTunnelPacket processes packets that should go through the tunnel (TUN mode).
func (d *Daemon) handleTunnelPacket(packet []byte) error {
	if d.meshClient == nil {
		return fmt.Errorf("not connected")
	}

	// TODO: Send packet through MESHX flow
	// For TUN mode, we need to parse the IP packet, look up/create flow,
	// and send the packet through the appropriate flow.
	//
	// For MVP, we focus on SOCKS5 mode which handles this automatically.

	return nil
}

// Disconnect tears down the connection.
func (d *Daemon) Disconnect(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.disconnectInternal(ctx)
}

// disconnectInternal tears down the connection (caller must hold lock).
func (d *Daemon) disconnectInternal(ctx context.Context) error {
	d.logger.Info("Disconnecting from MESHX network")

	// Initiate disconnect state
	if err := d.connectionMgr.Disconnect(ctx); err != nil {
		return err
	}

	// Stop transport layer
	switch d.config.TransportMode {
	case ModeSocks5:
		if d.socks5Server != nil {
			// Set fail-closed BEFORE stopping to reject any in-flight connections
			d.socks5Server.SetMeshConnected(false)
			d.socks5Server.Stop()
			d.socks5Server = nil
		}

	case ModeTUN:
		if d.router != nil {
			d.router.Stop()
		}
		if d.tunAdapter != nil {
			d.tunAdapter.Stop()
			d.tunAdapter.Close()
		}
	}

	// Close MESHX client
	if d.meshClient != nil {
		d.meshClient.Close()
		d.meshClient = nil
	}

	// Clear connection info
	d.currentEntryRelay = ""
	d.currentExitNodeID = nil

	// Mark as disconnected
	d.connectionMgr.SetDisconnected()

	d.logger.Info("Disconnected from MESHX network")
	return nil
}

// Shutdown initiates daemon shutdown.
func (d *Daemon) Shutdown() {
	d.cancel()
}

// IdentityManager returns the identity manager.
func (d *Daemon) IdentityManager() *identity.Manager {
	return d.identityMgr
}

// ConnectionManager returns the connection manager.
func (d *Daemon) ConnectionManager() *connection.Manager {
	return d.connectionMgr
}

// ExitRegistry returns the exit registry.
func (d *Daemon) ExitRegistry() *exit.Registry {
	return d.exitRegistry
}

// ExitSelector returns the exit selector.
func (d *Daemon) ExitSelector() *exit.Selector {
	return d.exitSelector
}

// IPCServer returns the IPC server.
func (d *Daemon) IPCServer() *IPCServer {
	return d.ipcServer
}

// MeshClient returns the MESHX client (nil if not connected).
func (d *Daemon) MeshClient() *client.Client {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.meshClient
}

// Socks5Server returns the SOCKS5 server (nil if not in SOCKS5 mode or not connected).
func (d *Daemon) Socks5Server() *proxy.SOCKS5Server {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.socks5Server
}

// IsRunning returns true if the daemon is running.
func (d *Daemon) IsRunning() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.running
}

// TransportMode returns the configured transport mode.
func (d *Daemon) TransportMode() TransportMode {
	return d.config.TransportMode
}

// Socks5Addr returns the SOCKS5 listen address.
func (d *Daemon) Socks5Addr() string {
	if d.socks5Server != nil {
		return d.socks5Server.Addr()
	}
	return d.config.Socks5Addr
}
