// Package service provides the gRPC IPC server for the MESHX desktop client.
//
// The IPC server runs on a Unix socket (macOS) or named pipe (Windows)
// and provides the interface between the native UI and the Go service.
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/desktop/connection"
	"github.com/iRavenIO/MESHX/client/desktop/exit"
	"github.com/iRavenIO/MESHX/client/desktop/identity"
)

// Version information (set at build time).
var (
	Version   = "0.1.0"
	BuildDate = "unknown"
	GitCommit = "unknown"
)

// IPCServer provides the gRPC service implementation.
type IPCServer struct {
	daemon          *Daemon
	identityMgr     *identity.Manager
	connectionMgr   *connection.Manager
	exitSelector    *exit.Selector
	exitRegistry    *exit.Registry

	// Status streaming
	statusSubscribers map[chan *ConnectionStatus]struct{}
	statusMu          sync.RWMutex

	// Socket path
	socketPath string
	listener   net.Listener

	ctx    context.Context
	cancel context.CancelFunc
}

// ConnectionStatus mirrors the proto ConnectionStatus for internal use.
type ConnectionStatus struct {
	State            connection.State
	ExitCountry      string
	ExitRegion       string
	ExitIP           string
	ExitNodeID       []byte
	EntryRelay       string
	LatencyMs        int
	BytesUp          uint64
	BytesDown        uint64
	ConnectedAtUnix  int64
	Error            string
	KillSwitchEnabled bool
}

// NewIPCServer creates a new IPC server.
func NewIPCServer(daemon *Daemon, identityMgr *identity.Manager, connectionMgr *connection.Manager, exitSelector *exit.Selector, exitRegistry *exit.Registry) *IPCServer {
	ctx, cancel := context.WithCancel(context.Background())

	s := &IPCServer{
		daemon:            daemon,
		identityMgr:       identityMgr,
		connectionMgr:     connectionMgr,
		exitSelector:      exitSelector,
		exitRegistry:      exitRegistry,
		statusSubscribers: make(map[chan *ConnectionStatus]struct{}),
		ctx:               ctx,
		cancel:            cancel,
	}

	// Subscribe to connection state changes
	connectionMgr.OnStateChange(func(oldState, newState connection.State) {
		s.broadcastStatus()
	})

	return s
}

// socketPathForPlatform returns the appropriate socket path.
func socketPathForPlatform(dataDir string) string {
	switch runtime.GOOS {
	case "darwin":
		// Use a Unix socket in the data directory
		return filepath.Join(dataDir, "meshx.sock")
	case "windows":
		// Use a named pipe
		return `\\.\pipe\meshx-desktop`
	default:
		// Linux: use XDG_RUNTIME_DIR if available
		if xdgRuntime := os.Getenv("XDG_RUNTIME_DIR"); xdgRuntime != "" {
			return filepath.Join(xdgRuntime, "meshx.sock")
		}
		return filepath.Join(dataDir, "meshx.sock")
	}
}

// Start starts the IPC server.
func (s *IPCServer) Start(dataDir string) error {
	s.socketPath = socketPathForPlatform(dataDir)

	// Remove existing socket file
	if runtime.GOOS != "windows" {
		os.Remove(s.socketPath)
	}

	// Create listener
	var err error
	if runtime.GOOS == "windows" {
		// TODO: Use npipe for Windows named pipes
		return fmt.Errorf("Windows named pipes not yet implemented")
	}

	s.listener, err = net.Listen("unix", s.socketPath)
	if err != nil {
		return fmt.Errorf("failed to listen on socket: %w", err)
	}

	// Set socket permissions (readable by user only)
	if runtime.GOOS != "windows" {
		os.Chmod(s.socketPath, 0600)
	}

	// Start status broadcast loop
	go s.statusBroadcastLoop()

	// Start accepting connections
	go s.acceptLoop()

	return nil
}

// acceptLoop accepts incoming connections.
func (s *IPCServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.ctx.Done():
				return
			default:
				continue
			}
		}
		go s.handleConnection(conn)
	}
}

// handleConnection handles a single client connection.
func (s *IPCServer) handleConnection(conn net.Conn) {
	defer conn.Close()

	decoder := json.NewDecoder(conn)
	encoder := json.NewEncoder(conn)

	for {
		var req IPCRequest
		if err := decoder.Decode(&req); err != nil {
			return
		}

		resp := s.handleRequest(&req)
		if err := encoder.Encode(resp); err != nil {
			return
		}
	}
}

// IPCRequest is a JSON-RPC style request.
type IPCRequest struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// IPCResponse is a JSON-RPC style response.
type IPCResponse struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// handleRequest dispatches a request to the appropriate handler.
func (s *IPCServer) handleRequest(req *IPCRequest) *IPCResponse {
	resp := &IPCResponse{ID: req.ID}

	switch req.Method {
	case "status":
		status := s.getStatus()
		data, _ := json.Marshal(status)
		resp.Result = data

	case "hasIdentity":
		hasIdent, isUnlocked, nodeID := s.HasIdentity()
		result := map[string]interface{}{
			"hasIdentity": hasIdent,
			"isUnlocked":  isUnlocked,
			"nodeID":      nodeID,
		}
		data, _ := json.Marshal(result)
		resp.Result = data

	case "importBundle":
		var params struct {
			BundlePath       string `json:"bundlePath"`
			BundlePassphrase string `json:"bundlePassphrase"`
			LocalPassphrase  string `json:"localPassphrase"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = "invalid params"
			return resp
		}
		nodeID, err := s.ImportBundle(params.BundlePath, params.BundlePassphrase, params.LocalPassphrase)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		data, _ := json.Marshal(map[string]string{"nodeID": nodeID})
		resp.Result = data

	case "unlock":
		var params struct {
			Passphrase string `json:"passphrase"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = "invalid params"
			return resp
		}
		if err := s.Unlock(params.Passphrase); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.Result = json.RawMessage(`{"success":true}`)

	case "lock":
		s.Lock()
		resp.Result = json.RawMessage(`{"success":true}`)

	case "deleteIdentity":
		if err := s.DeleteIdentity(); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.Result = json.RawMessage(`{"success":true}`)

	case "connect":
		var params struct {
			ExitNodeID string `json:"exitNodeID,omitempty"`
			EntryRelay string `json:"entryRelay,omitempty"`
		}
		json.Unmarshal(req.Params, &params)

		var exitNodeID []byte
		if params.ExitNodeID != "" {
			exitNodeID = []byte(params.ExitNodeID)
		}
		if err := s.Connect(context.Background(), exitNodeID, params.EntryRelay); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.Result = json.RawMessage(`{"success":true}`)

	case "disconnect":
		if err := s.Disconnect(context.Background()); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.Result = json.RawMessage(`{"success":true}`)

	case "listExits":
		candidates := s.ListExits()
		data, _ := json.Marshal(candidates)
		resp.Result = data

	case "listExitsByCountry":
		byCountry := s.ListExitsByCountry()
		data, _ := json.Marshal(byCountry)
		resp.Result = data

	case "exits":
		// Simplified exits response for CLI
		byCountry := s.ListExitsByCountry()
		result := map[string]interface{}{
			"exits": byCountry,
		}
		data, _ := json.Marshal(result)
		resp.Result = data

	case "setExitPreference":
		var prefs exit.Preferences
		if err := json.Unmarshal(req.Params, &prefs); err != nil {
			resp.Error = "invalid params"
			return resp
		}
		if err := s.SetExitPreference(prefs); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.Result = json.RawMessage(`{"success":true}`)

	case "enableKillSwitch":
		if err := s.EnableKillSwitch(); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.Result = json.RawMessage(`{"success":true}`)

	case "disableKillSwitch":
		if err := s.DisableKillSwitch(); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.Result = json.RawMessage(`{"success":true}`)

	case "version":
		v, bd, gc := s.GetVersion()
		result := map[string]string{
			"version":   v,
			"buildDate": bd,
			"gitCommit": gc,
		}
		data, _ := json.Marshal(result)
		resp.Result = data

	case "shutdown":
		s.Shutdown()
		resp.Result = json.RawMessage(`{"success":true}`)

	default:
		resp.Error = fmt.Sprintf("unknown method: %s", req.Method)
	}

	return resp
}

// Stop stops the IPC server.
func (s *IPCServer) Stop() error {
	s.cancel()

	if s.listener != nil {
		s.listener.Close()
	}

	// Remove socket file
	if runtime.GOOS != "windows" && s.socketPath != "" {
		os.Remove(s.socketPath)
	}

	return nil
}

// SocketPath returns the socket path.
func (s *IPCServer) SocketPath() string {
	return s.socketPath
}

// statusBroadcastLoop periodically broadcasts status to subscribers.
func (s *IPCServer) statusBroadcastLoop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.broadcastStatus()
		}
	}
}

// broadcastStatus sends current status to all subscribers.
func (s *IPCServer) broadcastStatus() {
	status := s.getStatus()

	s.statusMu.RLock()
	defer s.statusMu.RUnlock()

	for ch := range s.statusSubscribers {
		select {
		case ch <- status:
		default:
			// Channel full, skip
		}
	}
}

// subscribeStatus adds a subscriber for status updates.
func (s *IPCServer) subscribeStatus() chan *ConnectionStatus {
	ch := make(chan *ConnectionStatus, 16)

	s.statusMu.Lock()
	s.statusSubscribers[ch] = struct{}{}
	s.statusMu.Unlock()

	return ch
}

// unsubscribeStatus removes a subscriber.
func (s *IPCServer) unsubscribeStatus(ch chan *ConnectionStatus) {
	s.statusMu.Lock()
	delete(s.statusSubscribers, ch)
	s.statusMu.Unlock()

	close(ch)
}

// getStatus returns the current connection status.
func (s *IPCServer) getStatus() *ConnectionStatus {
	connStatus := s.connectionMgr.Status()

	var exitIP string
	if connStatus.ExitIP != nil {
		exitIP = connStatus.ExitIP.String()
	}

	var connectedAt int64
	if !connStatus.ConnectedAt.IsZero() {
		connectedAt = connStatus.ConnectedAt.Unix()
	}

	return &ConnectionStatus{
		State:             connStatus.State,
		ExitCountry:       connStatus.ExitCountry,
		ExitRegion:        connStatus.ExitRegion,
		ExitIP:            exitIP,
		ExitNodeID:        connStatus.ExitNodeID,
		EntryRelay:        connStatus.EntryRelay,
		LatencyMs:         connStatus.LatencyMs,
		BytesUp:           connStatus.BytesUp,
		BytesDown:         connStatus.BytesDown,
		ConnectedAtUnix:   connectedAt,
		Error:             connStatus.LastError,
		KillSwitchEnabled: connStatus.KillSwitch,
	}
}

// HasIdentity checks if an identity is configured.
func (s *IPCServer) HasIdentity() (hasIdentity, isUnlocked bool, nodeID string) {
	hasIdentity = s.identityMgr.HasIdentity()

	if ident, err := s.identityMgr.GetIdentity(); err == nil {
		isUnlocked = true
		nodeID = ident.NodeID
	}

	return
}

// ImportBundle imports an enrollment bundle.
func (s *IPCServer) ImportBundle(bundlePath, bundlePassphrase, localPassphrase string) (string, error) {
	err := s.identityMgr.ImportBundle(bundlePath, bundlePassphrase, localPassphrase)
	if err != nil {
		return "", err
	}

	ident, err := s.identityMgr.GetIdentity()
	if err != nil {
		return "", err
	}

	return ident.NodeID, nil
}

// Unlock unlocks the identity.
func (s *IPCServer) Unlock(passphrase string) error {
	return s.identityMgr.Unlock(passphrase)
}

// Lock locks the identity.
func (s *IPCServer) Lock() {
	s.identityMgr.Lock()
}

// DeleteIdentity deletes the identity.
func (s *IPCServer) DeleteIdentity() error {
	return s.identityMgr.Delete()
}

// Connect initiates a connection.
func (s *IPCServer) Connect(ctx context.Context, exitNodeID []byte, entryRelay string) error {
	// Get identity
	ident, err := s.identityMgr.GetIdentity()
	if err != nil {
		return identity.ErrNoIdentity
	}

	// Select exit if not specified
	if len(exitNodeID) == 0 {
		candidate, err := s.exitSelector.Select()
		if err != nil {
			return err
		}
		exitNodeID = candidate.NodeID
	}

	// Select entry relay if not specified
	if entryRelay == "" {
		if len(ident.Seeds) > 0 {
			entryRelay = ident.Seeds[0]
		} else {
			return fmt.Errorf("no entry relay available")
		}
	}

	// Initiate connection via daemon
	return s.daemon.Connect(ctx, exitNodeID, entryRelay)
}

// Disconnect tears down the connection.
func (s *IPCServer) Disconnect(ctx context.Context) error {
	return s.daemon.Disconnect(ctx)
}

// GetConnectionStatus returns the current status.
func (s *IPCServer) GetConnectionStatus() *ConnectionStatus {
	return s.getStatus()
}

// StreamStatus returns a channel for status updates.
func (s *IPCServer) StreamStatus() (<-chan *ConnectionStatus, func()) {
	ch := s.subscribeStatus()
	return ch, func() { s.unsubscribeStatus(ch) }
}

// ListExits returns all available exits.
func (s *IPCServer) ListExits() []*exit.Candidate {
	return s.exitRegistry.GetAllCandidates()
}

// ListExitsByCountry returns exits grouped by country.
func (s *IPCServer) ListExitsByCountry() map[string][]*exit.Candidate {
	return s.exitSelector.ListByCountry()
}

// SetExitPreference sets the exit selection preferences.
func (s *IPCServer) SetExitPreference(prefs exit.Preferences) error {
	return s.exitSelector.SetPreferences(prefs)
}

// GetExitPreference returns the current preferences.
func (s *IPCServer) GetExitPreference() exit.Preferences {
	return s.exitSelector.GetPreferences()
}

// EnableKillSwitch enables the kill-switch.
func (s *IPCServer) EnableKillSwitch() error {
	return s.connectionMgr.EnableKillSwitch()
}

// DisableKillSwitch disables the kill-switch.
func (s *IPCServer) DisableKillSwitch() error {
	return s.connectionMgr.DisableKillSwitch()
}

// GetVersion returns version information.
func (s *IPCServer) GetVersion() (version, buildDate, gitCommit string) {
	return Version, BuildDate, GitCommit
}

// Shutdown initiates service shutdown.
func (s *IPCServer) Shutdown() {
	s.daemon.Shutdown()
}
