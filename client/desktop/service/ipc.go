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

// Error codes for IPC responses.
const (
	ErrCodeNoIdentity       = "NO_IDENTITY"
	ErrCodeInvalidSeed      = "INVALID_SEED"
	ErrCodeRelayUnreachable = "RELAY_UNREACHABLE"
	ErrCodeProxyStartFailed = "PROXY_START_FAILED"
	ErrCodeConnectionTimeout = "CONNECTION_TIMEOUT"
	ErrCodeExitUnavailable  = "EXIT_UNAVAILABLE"
	ErrCodeInvalidParams    = "INVALID_PARAMS"
	ErrCodeAlreadyConnected = "ALREADY_CONNECTED"
	ErrCodeNotConnected     = "NOT_CONNECTED"
	ErrCodeUnknown          = "UNKNOWN"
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
// Note: State is serialized as a lowercase string for Swift compatibility.
type ConnectionStatus struct {
	State             string `json:"State"` // "disconnected", "connecting", "connected", "disconnecting", "error"
	ExitCountry       string `json:"ExitCountry"`
	ExitRegion        string `json:"ExitRegion"`
	ExitIP            string `json:"ExitIP"`
	ExitNodeID        []byte `json:"ExitNodeID"`
	EntryRelay        string `json:"EntryRelay"`
	LatencyMs         int    `json:"LatencyMs"`
	BytesUp           uint64 `json:"BytesUp"`
	BytesDown         uint64 `json:"BytesDown"`
	ConnectedAtUnix   int64  `json:"ConnectedAtUnix"`
	Error             string `json:"Error"`
	KillSwitchEnabled bool   `json:"KillSwitchEnabled"`
}

// stateToString converts connection.State to lowercase string for Swift.
func stateToString(s connection.State) string {
	switch s {
	case connection.StateDisconnected:
		return "disconnected"
	case connection.StateConnecting:
		return "connecting"
	case connection.StateConnected:
		return "connected"
	case connection.StateDisconnecting:
		return "disconnecting"
	case connection.StateError:
		return "error"
	default:
		return "unknown"
	}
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
	ID        int             `json:"id"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	ErrorCode string          `json:"errorCode,omitempty"`
}

// IPCError represents a structured error with code and message.
type IPCError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// setError sets the error fields on the response.
func (r *IPCResponse) setError(code, message string) {
	r.Error = message
	r.ErrorCode = code
}

// classifyConnectError maps connection errors to error codes.
func classifyConnectError(err error) string {
	if err == nil {
		return ""
	}
	errMsg := err.Error()

	switch {
	case errMsg == "no identity configured" || errMsg == "identity not found":
		return ErrCodeNoIdentity
	case contains(errMsg, "invalid seed") || contains(errMsg, "parse seed"):
		return ErrCodeInvalidSeed
	case contains(errMsg, "relay unreachable") || contains(errMsg, "connection refused") ||
	     contains(errMsg, "no route to host") || contains(errMsg, "dial tcp"):
		return ErrCodeRelayUnreachable
	case contains(errMsg, "proxy") || contains(errMsg, "SOCKS"):
		return ErrCodeProxyStartFailed
	case contains(errMsg, "timeout") || contains(errMsg, "deadline exceeded"):
		return ErrCodeConnectionTimeout
	case contains(errMsg, "exit") || contains(errMsg, "no available exit"):
		return ErrCodeExitUnavailable
	case contains(errMsg, "already connected"):
		return ErrCodeAlreadyConnected
	default:
		return ErrCodeUnknown
	}
}

// contains checks if s contains substr (case-insensitive).
func contains(s, substr string) bool {
	return len(s) >= len(substr) &&
		(s == substr ||
		 len(s) > 0 && len(substr) > 0 &&
		 (s[0] == substr[0] || s[0]+32 == substr[0] || s[0] == substr[0]+32) &&
		 containsImpl(s, substr))
}

func containsImpl(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		match := true
		for j := 0; j < len(substr); j++ {
			sc, subc := s[i+j], substr[j]
			if sc != subc && sc+32 != subc && sc != subc+32 {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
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
			BundlePath string `json:"bundlePath"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.setError(ErrCodeInvalidParams, "invalid params: missing bundlePath")
			return resp
		}
		if params.BundlePath == "" {
			resp.setError(ErrCodeInvalidParams, "bundlePath is required")
			return resp
		}
		nodeID, err := s.ImportBundle(params.BundlePath)
		if err != nil {
			// Classify import errors
			errCode := ErrCodeUnknown
			errMsg := err.Error()
			if contains(errMsg, "seed") {
				errCode = ErrCodeInvalidSeed
			} else if contains(errMsg, "invalid") || contains(errMsg, "parse") || contains(errMsg, "decode") {
				errCode = ErrCodeInvalidParams
			}
			resp.setError(errCode, err.Error())
			return resp
		}
		result := map[string]interface{}{
			"success": true,
			"nodeID":  nodeID,
		}
		data, _ := json.Marshal(result)
		resp.Result = data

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
			errCode := classifyConnectError(err)
			resp.setError(errCode, err.Error())
			// Include current state in error response
			status := s.getStatus()
			result := map[string]interface{}{
				"success":   false,
				"state":     status.State,
				"errorCode": errCode,
				"error":     err.Error(),
			}
			data, _ := json.Marshal(result)
			resp.Result = data
			return resp
		}
		status := s.getStatus()
		result := map[string]interface{}{
			"success": true,
			"state":   status.State,
		}
		data, _ := json.Marshal(result)
		resp.Result = data

	case "disconnect":
		if err := s.Disconnect(context.Background()); err != nil {
			resp.setError(ErrCodeNotConnected, err.Error())
			status := s.getStatus()
			result := map[string]interface{}{
				"success": false,
				"state":   status.State,
				"error":   err.Error(),
			}
			data, _ := json.Marshal(result)
			resp.Result = data
			return resp
		}
		status := s.getStatus()
		result := map[string]interface{}{
			"success": true,
			"state":   status.State,
		}
		data, _ := json.Marshal(result)
		resp.Result = data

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
		State:             stateToString(connStatus.State),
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

// ImportBundle imports an enrollment bundle (passphrase-free Version 2 format).
func (s *IPCServer) ImportBundle(bundlePath string) (string, error) {
	// Use ImportBundleSimple for passphrase-free import
	err := s.identityMgr.ImportBundleSimple(bundlePath, "")
	if err != nil {
		return "", err
	}

	ident, err := s.identityMgr.GetIdentity()
	if err != nil {
		return "", err
	}

	return ident.NodeID, nil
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

	// NOTE: Don't select entry relay here - let daemon.Connect handle it properly.
	// The daemon has logic to find a relay (role=relay) from the seeds,
	// not just use the first seed which might be an exit node.
	// Just verify that seeds exist for a meaningful error message.
	if entryRelay == "" && len(ident.Seeds) == 0 {
		return fmt.Errorf("no entry relay available: no seeds configured")
	}

	// Initiate connection via daemon (daemon will select relay from seeds if entryRelay is empty)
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
