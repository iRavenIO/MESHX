// Package manager implements the MESHX-Manager local operator panel.
//
// Phase 12 — Local Operator Panel
//
// Security invariants:
//   - Binds ONLY to 127.0.0.1 (loopback). Non-loopback connections are rejected
//     at accept() level before any HTTP processing.
//   - Introduces NO new authority. All artifact production delegates to
//     Phase 8–11 libraries (meshx-admin, meshx-activate, installer).
//   - No autonomous actions. No background propagation. No mutation of
//     live node runtime state.
//   - Every operation produces an artifact OR an explicit error, plus an
//     audit entry.
package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/store"
	"github.com/iRavenIO/MESHX/client/manager/ui"
	"github.com/iRavenIO/MESHX/client/manager/workflows"
	"github.com/iRavenIO/MESHX/client/manager/yubikey"
)

const (
	// DefaultBindAddr is the loopback-only listen address.
	DefaultBindAddr = "127.0.0.1:9090"

	// ReadTimeout caps time allowed to read a request.
	ReadTimeout = 5 * time.Second

	// WriteTimeout caps time allowed to write a response.
	WriteTimeout = 10 * time.Second

	// IdleTimeout caps keep-alive idle connections.
	IdleTimeout = 30 * time.Second
)

// Config holds all runtime configuration for the manager server.
type Config struct {
	BindAddr string // Must resolve to loopback. Defaults to DefaultBindAddr.
	DataDir  string // Directory for audit logs, node registry, artifact output.
}

// Server is the MESHX-Manager HTTP server.
type Server struct {
	config   Config
	logger   *audit.Logger
	registry *store.Registry
	yubikey  *yubikey.Manager
	wf       *workflows.Engine
	mux      *http.ServeMux
}

// NewServer creates a Server from the given config.
// Returns error if DataDir cannot be initialized.
// ykMgr is optional — pass nil to disable YubiKey-gated workflow endpoints.
func NewServer(cfg Config, ykMgr ...*yubikey.Manager) (*Server, error) {
	if cfg.BindAddr == "" {
		cfg.BindAddr = DefaultBindAddr
	}

	// Validate bind address is loopback.
	if err := validateLoopback(cfg.BindAddr); err != nil {
		return nil, err
	}

	// Initialize audit logger.
	logger, err := audit.NewLogger(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("audit logger init: %w", err)
	}

	// Initialize node registry.
	registry, err := store.NewRegistry(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("node registry init: %w", err)
	}

	s := &Server{
		config:   cfg,
		logger:   logger,
		registry: registry,
		mux:      http.NewServeMux(),
	}

	// Wire YubiKey + workflow engine if manager provided.
	if len(ykMgr) > 0 && ykMgr[0] != nil {
		s.yubikey = ykMgr[0]
		s.wf = workflows.NewEngine(s.yubikey, s.logger)
	}

	s.registerRoutes()
	return s, nil
}

// registerRoutes wires all HTTP handlers.
func (s *Server) registerRoutes() {
	s.mux.HandleFunc("/", s.handleIndex)
	s.mux.HandleFunc("/nodes", s.handleNodes)
	s.mux.HandleFunc("/audit", s.handleAuditLog)
	s.mux.HandleFunc("/health", s.handleHealth)

	// Sprint 2: YubiKey-gated workflow endpoints (POST only).
	// Only registered when a YubiKey manager is provided.
	if s.wf != nil {
		s.mux.HandleFunc("/api/workflow/preview", s.handleWorkflowPreview)
		s.mux.HandleFunc("/api/workflow/apply", s.handleWorkflowApply)
		s.mux.HandleFunc("/api/yubikey/status", s.handleYubiKeyStatus)
	}
}

// Run starts the HTTP server. Blocks until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.config.BindAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", s.config.BindAddr, err)
	}

	// Wrap listener to reject any non-loopback connection at accept() level.
	ln = &loopbackListener{Listener: ln}

	srv := &http.Server{
		Handler:      s.mux,
		ReadTimeout:  ReadTimeout,
		WriteTimeout: WriteTimeout,
		IdleTimeout:  IdleTimeout,
	}

	s.logger.Write(audit.Entry{
		Actor:  "meshx-manager",
		Action: "server_start",
		Detail: fmt.Sprintf("listening on %s", s.config.BindAddr),
	})

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutCtx)
		return nil
	case err := <-errCh:
		return err
	}
}

// --- HTTP Handlers ---

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	page := ui.IndexPage{
		Title: "MESHX Manager — Local Operator Panel",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderIndex(w, page)
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.registry.ListNodes()
	if err != nil {
		http.Error(w, "failed to load node registry", http.StatusInternalServerError)
		return
	}
	page := ui.NodesPage{
		Title: "Node Registry",
		Nodes: nodes,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderNodes(w, page)
}

func (s *Server) handleAuditLog(w http.ResponseWriter, r *http.Request) {
	entries := s.logger.ReadAll()
	page := ui.AuditPage{
		Title:   "Audit Log",
		Entries: entries,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderAudit(w, page)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintln(w, "OK")
}

// --- Workflow API handlers (Sprint 2) ---

// workflowRequest is the JSON body for preview and apply endpoints.
type workflowRequest struct {
	ArtifactType    string `json:"artifact_type"`
	NodeName        string `json:"node_name"`
	Payload         string `json:"payload"` // Base64 or plain text
	Operator        string `json:"operator"`
	Acknowledgement string `json:"acknowledgement"`
}

// workflowPreviewResponse is the JSON response for preview.
type workflowPreviewResponse struct {
	ArtifactType string   `json:"artifact_type"`
	NodeName     string   `json:"node_name"`
	PayloadSize  int      `json:"payload_size"`
	Warnings     []string `json:"warnings,omitempty"`
	ReadyToApply bool     `json:"ready_to_apply"`
}

// workflowApplyResponse is the JSON response for apply.
type workflowApplyResponse struct {
	ArtifactType string `json:"artifact_type"`
	NodeName     string `json:"node_name"`
	Operator     string `json:"operator"`
	SignedAt     string `json:"signed_at"`
	OK           bool   `json:"ok"`
}

// yubikeyStatusResponse is the JSON response for YubiKey status.
type yubikeyStatusResponse struct {
	Present      bool   `json:"present"`
	SerialNumber string `json:"serial_number,omitempty"`
	FirmwareVer  string `json:"firmware_ver,omitempty"`
	SigningKey   string `json:"signing_key,omitempty"`
}

func (s *Server) handleWorkflowPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body workflowRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	result, err := s.wf.Preview(workflows.ApplyRequest{
		ArtifactType: workflows.ArtifactType(body.ArtifactType),
		NodeName:     body.NodeName,
		Payload:      []byte(body.Payload),
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	resp := workflowPreviewResponse{
		ArtifactType: string(result.ArtifactType),
		NodeName:     result.NodeName,
		PayloadSize:  result.PayloadSize,
		Warnings:     result.Warnings,
		ReadyToApply: result.ReadyToApply,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleWorkflowApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body workflowRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	result, err := s.wf.Apply(r.Context(), workflows.ApplyRequest{
		ArtifactType:    workflows.ArtifactType(body.ArtifactType),
		NodeName:        body.NodeName,
		Payload:         []byte(body.Payload),
		Operator:        body.Operator,
		Acknowledgement: body.Acknowledgement,
	})
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	resp := workflowApplyResponse{
		ArtifactType: string(result.ArtifactType),
		NodeName:     result.NodeName,
		Operator:     result.Operator,
		SignedAt:     result.SignedAt.UTC().Format(time.RFC3339),
		OK:           true,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleYubiKeyStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	info, err := s.yubikey.DetectDevice()
	if err != nil {
		http.Error(w, "detection failed", http.StatusInternalServerError)
		return
	}

	resp := yubikeyStatusResponse{
		Present: info.Present,
	}
	if info.Present {
		resp.SerialNumber = info.SerialNumber
		resp.FirmwareVer = info.FirmwareVer
		resp.SigningKey = info.SigningKey.String()
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// --- Loopback enforcement ---

// validateLoopback checks that the given address resolves to a loopback IP.
func validateLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid bind address %q: %w", addr, err)
	}

	ip := net.ParseIP(host)
	if ip == nil {
		// Try resolving hostname.
		ips, err := net.LookupIP(host)
		if err != nil || len(ips) == 0 {
			return fmt.Errorf("cannot resolve bind host %q", host)
		}
		ip = ips[0]
	}

	if !ip.IsLoopback() {
		return fmt.Errorf("bind address %q is not loopback — meshx-manager must bind to 127.0.0.1 only", addr)
	}

	return nil
}

// loopbackListener wraps a net.Listener and rejects non-loopback connections
// at the accept() level, before any HTTP processing occurs.
type loopbackListener struct {
	net.Listener
}

func (l *loopbackListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}

		// Extract remote address and verify it is loopback.
		remoteAddr, ok := conn.RemoteAddr().(*net.TCPAddr)
		if !ok {
			conn.Close()
			continue
		}

		if !remoteAddr.IP.IsLoopback() {
			conn.Close()
			continue
		}

		return conn, nil
	}
}
