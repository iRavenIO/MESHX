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
	"math/rand"
	"net"
	"strconv"
	"strings"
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

// ParsedSeed holds the parsed components of a seed string.
type ParsedSeed struct {
	NodeID  string            // Base64 node ID (empty for legacy format)
	Address string            // host:port
	Host    string            // host only
	Port    int               // port number
	Params  map[string]string // Query parameters (region, role, etc.)
}

// EntryPoint represents a potential entry node (relay or exit) for connection.
type EntryPoint struct {
	Address string            // "ip:port"
	NodeID  string            // 64-char hex public key
	Role    string            // "relay" or "exit"
	Region  string            // Region identifier
	Params  map[string]string // Additional parameters
}

// parseSeed parses a seed string into its components.
// Supports three formats:
//   - Full format: nodeID@host:port?key1=value1&key2=value2
//   - Without params: nodeID@host:port
//   - Legacy format: host:port
func parseSeed(seed string) (*ParsedSeed, error) {
	if seed == "" {
		return nil, fmt.Errorf("empty seed string")
	}

	result := &ParsedSeed{
		Params: make(map[string]string),
	}

	// Check for @ symbol to separate node ID from address
	atIndex := strings.Index(seed, "@")
	var addressPart string

	if atIndex != -1 {
		// Full format: nodeID@address...
		result.NodeID = seed[:atIndex]
		addressPart = seed[atIndex+1:]
	} else {
		// Legacy format: just host:port
		addressPart = seed
	}

	// Check for ? symbol to separate address from parameters
	queryIndex := strings.Index(addressPart, "?")
	if queryIndex != -1 {
		// Parse query parameters
		queryPart := addressPart[queryIndex+1:]
		addressPart = addressPart[:queryIndex]

		result.Params = parseQueryParams(queryPart)
	}

	// Parse host:port
	host, portStr, err := net.SplitHostPort(addressPart)
	if err != nil {
		return nil, fmt.Errorf("invalid address format '%s': %w", addressPart, err)
	}

	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid port '%s'", portStr)
	}

	result.Address = addressPart
	result.Host = host
	result.Port = port

	return result, nil
}

// parseQueryParams parses URL-style query parameters.
func parseQueryParams(query string) map[string]string {
	params := make(map[string]string)
	if query == "" {
		return params
	}

	pairs := strings.Split(query, "&")
	for _, pair := range pairs {
		kv := strings.SplitN(pair, "=", 2)
		if len(kv) == 2 {
			params[kv[0]] = kv[1]
		} else if len(kv) == 1 && kv[0] != "" {
			params[kv[0]] = ""
		}
	}
	return params
}

// collectEntryPoints parses seeds and returns entry points based on entry mode.
// Seeds are shuffled to distribute load across servers.
func collectEntryPoints(seeds []string, entryMode exit.EntryMode) []EntryPoint {
	var relays, exits []EntryPoint

	// Parse all seeds
	for _, seed := range seeds {
		parsed, err := parseSeed(seed)
		if err != nil {
			continue
		}

		ep := EntryPoint{
			Address: parsed.Address,
			NodeID:  parsed.NodeID,
			Role:    parsed.Params["role"],
			Region:  parsed.Params["region"],
			Params:  parsed.Params,
		}

		// Default role to "relay" if not specified (legacy seeds)
		if ep.Role == "" {
			ep.Role = "relay"
		}

		if ep.Role == "relay" {
			relays = append(relays, ep)
		} else {
			exits = append(exits, ep)
		}
	}

	// Shuffle both lists for load distribution
	shuffleEntryPoints(relays)
	shuffleEntryPoints(exits)

	// Combine based on entry mode
	var entryPoints []EntryPoint
	switch entryMode {
	case exit.EntryModeRelayOnly:
		entryPoints = relays
	case exit.EntryModeDirectExit:
		// Exits first, then relays as fallback
		entryPoints = append(exits, relays...)
	default: // EntryModeAuto
		// Relays first, then exits as fallback
		entryPoints = append(relays, exits...)
	}

	// Limit to max seeds
	if len(entryPoints) > maxTotalSeeds {
		entryPoints = entryPoints[:maxTotalSeeds]
	}

	return entryPoints
}

// shuffleEntryPoints randomly shuffles entry points for load distribution.
func shuffleEntryPoints(eps []EntryPoint) {
	rand.Seed(time.Now().UnixNano())
	rand.Shuffle(len(eps), func(i, j int) {
		eps[i], eps[j] = eps[j], eps[i]
	})
}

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

	// Try to load identity on startup (for passphrase-free v2 keystores)
	if err := identityMgr.Load(); err != nil {
		d.logger.Debug("Identity not loaded on startup (may need enrollment)",
			zap.Error(err))
	} else {
		d.logger.Info("Identity loaded on startup")
	}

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
	if ident == nil || len(ident.Seeds) == 0 {
		return
	}

	for _, seed := range ident.Seeds {
		// Parse seed using the robust parser
		parsed, err := parseSeed(seed)
		if err != nil {
			d.logger.Warn("Failed to parse seed, skipping",
				zap.String("seed", seed),
				zap.Error(err))
			continue
		}

		// Check role parameter - skip if not an exit node
		role := parsed.Params["role"]
		if role == "relay" {
			d.logger.Debug("Skipping relay seed (not an exit)",
				zap.String("seed", seed))
			continue
		}

		// Create node ID from parsed data or generate from address
		var nodeID []byte
		if parsed.NodeID != "" {
			// Use the actual node ID from the seed
			nodeID = []byte(parsed.NodeID)
		} else {
			// Create a deterministic node ID from the address
			nodeID = make([]byte, 32)
			copy(nodeID, []byte(parsed.Host))
		}

		// Extract region from params or use default
		region := parsed.Params["region"]
		if region == "" {
			region = "Bootstrap"
		}

		candidate := &exit.Candidate{
			NodeID:      nodeID,
			Endpoints:   []string{parsed.Address},
			Country:     "Unknown",
			Region:      region,
			Reliability: 0.8,
			Load:        0.5,
		}

		d.exitRegistry.AddCandidate(candidate)
		d.logger.Info("Bootstrapped exit candidate from seed",
			zap.String("address", parsed.Address),
			zap.String("region", region),
			zap.String("role", role))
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
// Uses multi-seed fallback: tries all available entry points until one succeeds.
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

	// Collect entry points based on entry mode preference
	prefs := d.exitSelector.GetPreferences()
	var entryPoints []EntryPoint

	if entryRelay != "" {
		// Entry relay was explicitly provided - parse it
		if strings.Contains(entryRelay, "@") || strings.Contains(entryRelay, "?") {
			parsed, err := parseSeed(entryRelay)
			if err != nil {
				return fmt.Errorf("invalid entry relay format: %w", err)
			}
			entryPoints = []EntryPoint{{
				Address: parsed.Address,
				NodeID:  parsed.NodeID,
				Role:    parsed.Params["role"],
				Region:  parsed.Params["region"],
				Params:  parsed.Params,
			}}
		} else {
			// Already a plain address
			entryPoints = []EntryPoint{{Address: entryRelay, Role: "relay"}}
		}
	} else {
		// Collect and shuffle entry points from seeds
		entryPoints = collectEntryPoints(ident.Seeds, prefs.EntryMode)
	}

	if len(entryPoints) == 0 {
		return fmt.Errorf("no entry points available: no valid seeds found")
	}

	d.logger.Info("Collected entry points for connection",
		zap.Int("total", len(entryPoints)),
		zap.String("entry_mode", prefs.EntryMode.String()))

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

	// Store for reconnection (will be updated when connection succeeds)
	d.currentExitNodeID = exitNodeID

	// Initiate connection state machine with first entry point
	if err := d.connectionMgr.Connect(ctx, exitNodeID, entryPoints[0].Address); err != nil {
		return err
	}

	// Start connection in background with multi-seed fallback
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		d.connectAsyncMultiSeed(ctx, ident, exitNodeID, entryPoints)
	}()

	return nil
}

// Connection retry configuration
const (
	maxRetriesPerSeed    = 2              // Retries per seed (reduced since we try multiple seeds)
	retryDelayFirst      = 0 * time.Second
	retryDelaySecond     = 2 * time.Second
	connectionTimeout    = 15 * time.Second
	proxyVerifyTimeout   = 5 * time.Second
	maxTotalSeeds        = 10             // Max seeds to try before giving up
	seedSwitchDelay      = 1 * time.Second // Delay before trying next seed
)

// connectAsyncMultiSeed performs connection with multi-seed fallback.
// Tries each entry point with retries before moving to the next.
func (d *Daemon) connectAsyncMultiSeed(ctx context.Context, ident *identity.Identity, exitNodeID []byte, entryPoints []EntryPoint) {
	// Get exit candidate info for status
	candidate, err := d.exitRegistry.GetCandidate(exitNodeID)
	if err != nil {
		candidate = &exit.Candidate{
			NodeID:  exitNodeID,
			Country: "Unknown",
			Region:  "Unknown",
		}
	}

	retryDelays := []time.Duration{retryDelayFirst, retryDelaySecond}
	var lastErr error
	totalAttempts := 0

	// Iterate through entry points
	for epIndex, ep := range entryPoints {
		d.logger.Info("Trying entry point",
			zap.Int("seed", epIndex+1),
			zap.Int("total_seeds", len(entryPoints)),
			zap.String("address", ep.Address),
			zap.String("role", ep.Role),
			zap.String("region", ep.Region))

		// Apply delay between seeds (skip for first seed)
		if epIndex > 0 {
			d.logger.Debug("Waiting before trying next seed", zap.Duration("delay", seedSwitchDelay))
			select {
			case <-ctx.Done():
				d.connectionMgr.SetError(fmt.Errorf("connection cancelled"))
				return
			case <-time.After(seedSwitchDelay):
			}
		}

		// Try this entry point with retries
		for attempt := 1; attempt <= maxRetriesPerSeed; attempt++ {
			totalAttempts++

			d.logger.Info("Connecting to MESHX network",
				zap.Int("seed", epIndex+1),
				zap.Int("attempt", attempt),
				zap.Int("max_attempts", maxRetriesPerSeed),
				zap.String("entry_point", ep.Address),
				zap.String("exit_country", candidate.Country))

			// Apply retry delay (skip for first attempt of this seed)
			if attempt > 1 && attempt-1 < len(retryDelays) {
				delay := retryDelays[attempt-1]
				if delay > 0 {
					d.logger.Debug("Waiting before retry", zap.Duration("delay", delay))
					select {
					case <-ctx.Done():
						d.connectionMgr.SetError(fmt.Errorf("connection cancelled"))
						return
					case <-time.After(delay):
					}
				}
			}

			// Create connection context with timeout
			connectCtx, cancel := context.WithTimeout(ctx, connectionTimeout)
			err := d.attemptConnection(connectCtx, ident, exitNodeID, ep.Address, candidate)
			cancel()

			if err == nil {
				// Success!
				d.currentEntryRelay = ep.Address
				d.logger.Info("Connected to MESHX network",
					zap.String("entry_point", ep.Address),
					zap.String("role", ep.Role),
					zap.String("exit_country", candidate.Country),
					zap.String("mode", string(d.config.TransportMode)),
					zap.Int("seed", epIndex+1),
					zap.Int("total_attempts", totalAttempts))

				// Start statistics loop
				d.wg.Add(1)
				go d.statsLoop()
				return
			}

			lastErr = err
			d.logger.Warn("Connection attempt failed",
				zap.Int("seed", epIndex+1),
				zap.Int("attempt", attempt),
				zap.String("entry_point", ep.Address),
				zap.Error(err))

			// Check if context was cancelled
			if ctx.Err() != nil {
				d.connectionMgr.SetError(fmt.Errorf("connection cancelled"))
				return
			}
		}

		d.logger.Warn("Entry point exhausted, trying next",
			zap.Int("seed", epIndex+1),
			zap.String("address", ep.Address))
	}

	// All entry points exhausted
	d.connectionMgr.SetError(fmt.Errorf("failed after trying %d seeds (%d total attempts): %w",
		len(entryPoints), totalAttempts, lastErr))
}

// attemptConnection performs a single connection attempt.
func (d *Daemon) attemptConnection(ctx context.Context, ident *identity.Identity, exitNodeID []byte, entryRelay string, candidate *exit.Candidate) error {
	d.logger.Debug("Starting connection attempt",
		zap.String("entry_relay", entryRelay),
		zap.String("exit_country", candidate.Country),
		zap.String("exit_region", candidate.Region),
	)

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
		d.logger.Error("Failed to create MESHX client", zap.Error(err))
		return fmt.Errorf("failed to create MESHX client: %w", err)
	}

	// Connect to entry relay
	d.logger.Debug("Connecting to entry relay", zap.String("relay", entryRelay))
	if err := meshClient.Connect(ctx, entryRelay); err != nil {
		d.logger.Error("Failed to connect to relay",
			zap.String("relay", entryRelay),
			zap.Error(err),
		)
		meshClient.Close()
		return fmt.Errorf("failed to connect to relay at %s: %w", entryRelay, err)
	}
	d.logger.Debug("Connected to entry relay", zap.String("relay", entryRelay))

	d.meshClient = meshClient

	// Start transport layer
	d.logger.Debug("Starting transport layer", zap.String("mode", string(d.config.TransportMode)))
	switch d.config.TransportMode {
	case ModeSocks5:
		if err := d.startSocks5(exitNodeID); err != nil {
			d.logger.Error("Failed to start SOCKS5 proxy",
				zap.String("addr", d.config.Socks5Addr),
				zap.Error(err),
			)
			meshClient.Close()
			d.meshClient = nil
			return fmt.Errorf("failed to start SOCKS5 proxy: %w", err)
		}

		// Verify SOCKS5 proxy is actually listening
		if err := d.verifySocks5Proxy(ctx); err != nil {
			d.logger.Error("SOCKS5 proxy verification failed",
				zap.String("addr", d.config.Socks5Addr),
				zap.Error(err),
			)
			d.socks5Server.Stop()
			d.socks5Server = nil
			meshClient.Close()
			d.meshClient = nil
			return fmt.Errorf("SOCKS5 proxy verification failed: %w", err)
		}

	case ModeTUN:
		if err := d.startTUN(exitNodeID); err != nil {
			d.logger.Error("Failed to start TUN interface", zap.Error(err))
			meshClient.Close()
			d.meshClient = nil
			return fmt.Errorf("failed to start TUN interface: %w", err)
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

	d.logger.Info("Connection attempt successful",
		zap.String("exit_country", candidate.Country),
		zap.String("exit_region", candidate.Region),
		zap.String("entry_relay", entryRelay),
		zap.String("transport_mode", string(d.config.TransportMode)),
	)

	return nil
}

// verifySocks5Proxy verifies that the SOCKS5 proxy is actually listening and accepting connections.
func (d *Daemon) verifySocks5Proxy(ctx context.Context) error {
	if d.socks5Server == nil {
		return fmt.Errorf("SOCKS5 server is nil")
	}

	addr := d.socks5Server.Addr()
	if addr == "" {
		addr = d.config.Socks5Addr
	}

	// Create a context with timeout for verification
	verifyCtx, cancel := context.WithTimeout(ctx, proxyVerifyTimeout)
	defer cancel()

	// Try to connect to the SOCKS5 proxy
	var dialer net.Dialer
	conn, err := dialer.DialContext(verifyCtx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("cannot connect to SOCKS5 proxy at %s: %w", addr, err)
	}
	conn.Close()

	d.logger.Debug("SOCKS5 proxy verified",
		zap.String("addr", addr))

	return nil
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
