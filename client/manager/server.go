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
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/activation"
	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/observability"
	"github.com/iRavenIO/MESHX/client/manager/provider"
	"github.com/iRavenIO/MESHX/client/manager/provider/do"
	"github.com/iRavenIO/MESHX/client/manager/session"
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
	config        Config
	logger        *audit.Logger
	registry      *store.Registry
	yubikey       *yubikey.Manager
	sessions      *session.Store
	wf            *workflows.Engine
	activation    *activation.Orchestrator
	counters      *observability.Counters
	providerStore *do.TokenProvider
	providerDO    *do.Adapter
	templates     *provider.TemplateStore
	mux           *http.ServeMux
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
		config:     cfg,
		logger:     logger,
		registry:   registry,
		sessions:   session.NewStore(),
		activation: activation.NewOrchestrator(registry, logger),
		counters:   observability.NewCounters(),
		mux:        http.NewServeMux(),
	}

	// Wire YubiKey + workflow engine if manager provided.
	if len(ykMgr) > 0 && ykMgr[0] != nil {
		s.yubikey = ykMgr[0]
		s.wf = workflows.NewEngine(s.yubikey, s.logger)
	}

	// Phase 13: provider adapter with native secret store.
	nativeStore, storeErr := do.NewNativeSecretStore()
	if storeErr != nil {
		nativeStore = do.NewInMemoryStore()
	}
	s.providerStore = do.NewTokenProvider(nativeStore)
	s.providerDO = do.NewAdapter(s.providerStore.GetToken, nil)
	s.templates = provider.NewTemplateStore()

	s.registerRoutes()
	return s, nil
}

// registerRoutes wires all HTTP handlers.
// /login (GET+POST) and /health?format=json are exempt from session gate.
// All other routes require a valid session cookie.
func (s *Server) registerRoutes() {
	// Login/logout — never gated.
	s.mux.HandleFunc("/login", s.handleLogin)
	s.mux.HandleFunc("/logout", s.handleLogout)

	// Health JSON probe — exempt (used by liveness checks).
	// Health HTML page is gated like all other pages.
	s.mux.HandleFunc("/health", s.gateSession(s.handleHealth))

	// All dashboard pages — gated.
	// The catch-all "/" must reject unknown paths with 404 before session check
	// so that truly unregistered routes are not silently redirected to login.
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		s.gateSession(s.handleIndex)(w, r)
	})
	s.mux.HandleFunc("/nodes", s.gateSession(s.handleNodes))
	s.mux.HandleFunc("/audit", s.gateSession(s.handleAuditLog))

	// Sprint 2: YubiKey-gated workflow endpoints (POST only).
	// Only registered when a YubiKey manager is provided.
	if s.wf != nil {
		s.mux.HandleFunc("/api/workflow/preview", s.gateSession(s.handleWorkflowPreview))
		s.mux.HandleFunc("/api/workflow/apply", s.gateSession(s.handleWorkflowApply))
		s.mux.HandleFunc("/api/yubikey/status", s.gateSession(s.handleYubiKeyStatus))
	}

	// Sprint 3: Activation orchestration endpoints (always available).
	s.mux.HandleFunc("/api/activation/preflight", s.gateSession(s.handleActivationPreflight))
	s.mux.HandleFunc("/api/activation/activate", s.gateSession(s.handleActivationApply))

	// Sprint 4: Observability + Node CRUD.
	s.mux.HandleFunc("/metrics", s.gateSession(s.handleMetrics))
	s.mux.HandleFunc("/api/nodes/add", s.gateSession(s.handleNodeAdd))
	s.mux.HandleFunc("/api/nodes/remove", s.gateSession(s.handleNodeRemove))

	// Phase 13 Sprint 2: Provider UX + token management.
	s.mux.HandleFunc("/provider", s.gateSession(s.handleProviderPage))
	s.mux.HandleFunc("/api/provider/status", s.gateSession(s.handleProviderStatus))
	s.mux.HandleFunc("/api/provider/token/set", s.gateSession(s.handleProviderTokenSet))
	s.mux.HandleFunc("/api/provider/token/clear", s.gateSession(s.handleProviderTokenClear))
	s.mux.HandleFunc("/api/provider/regions", s.gateSession(s.handleProviderRegions))
	s.mux.HandleFunc("/api/provider/sizes", s.gateSession(s.handleProviderSizes))
	s.mux.HandleFunc("/api/provider/images", s.gateSession(s.handleProviderImages))

	// Phase 13 Sprint 3: Provision templates + cloud-init.
	s.mux.HandleFunc("/api/provision/templates", s.gateSession(s.handleProvisionTemplates))
	s.mux.HandleFunc("/api/provision/templates/add", s.gateSession(s.handleProvisionTemplateAdd))
	s.mux.HandleFunc("/api/provision/templates/remove", s.gateSession(s.handleProvisionTemplateRemove))
	s.mux.HandleFunc("/api/provision/preview", s.gateSession(s.handleProvisionPreview))
	s.mux.HandleFunc("/api/provision/userdata", s.gateSession(s.handleProvisionUserdata))

	// Phase 13 Sprint 4: End-to-end provisioning apply (operator-gated).
	s.mux.HandleFunc("/api/provision/apply", s.gateSession(s.handleProvisionApply))
}

// gateSession wraps a handler with session verification.
// If the request has a valid session cookie, the inner handler is called.
// Otherwise, the login page is rendered (for HTML) or 401 returned (for API).
// Exception: /health with ?format=json passes through without session check.
func (s *Server) gateSession(inner http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// /health?format=json is always exempt.
		if r.URL.Path == "/health" && r.URL.Query().Get("format") == "json" {
			inner(w, r)
			return
		}

		tok := sessionToken(r)
		if tok != "" {
			if _, err := s.sessions.Lookup(tok); err == nil {
				inner(w, r)
				return
			}
			// Token present but invalid/expired — log session expiry.
			s.logger.Write(audit.Entry{
				Actor:   "meshx-manager",
				Action:  "SESSION_EXPIRED",
				Detail:  "session cookie present but expired or invalid",
				Outcome: "denied",
			})
		}

		// No valid session — return login page or 401.
		if isAPIRequest(r) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{"error": "authentication required"})
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		ui.RenderLogin(w, ui.LoginPage{
			Title:  "MESHX Manager — Locked",
			Locked: true,
		})
	}
}

// handleLogin serves the login page (GET) or performs the unlock (POST).
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.renderLoginPage(w, r, "", false)
	case http.MethodPost:
		s.performUnlock(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleLogout invalidates the current session and redirects to login.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	tok := sessionToken(r)
	if tok != "" {
		s.sessions.Invalidate(tok)
		s.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "LOGOUT",
			Detail:  "session invalidated by operator",
			Outcome: "success",
		})
	}

	// Clear cookie and redirect to login.
	http.SetCookie(w, &http.Cookie{
		Name:     session.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// renderLoginPage renders the login page with optional error.
func (s *Server) renderLoginPage(w http.ResponseWriter, r *http.Request, errMsg string, rateLimited bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderLogin(w, ui.LoginPage{
		Title:     "MESHX Manager — Locked",
		Locked:    true,
		ErrorMsg:  errMsg,
		RateLimit: rateLimited,
	})
}

// performUnlock handles the POST /login flow:
// 1. Check rate limit
// 2. Record attempt
// 3. Verify YubiKey presence
// 4. Perform challenge-response via yubikey.Manager.Unlock
// 5. Create session, set cookie, redirect to /
func (s *Server) performUnlock(w http.ResponseWriter, r *http.Request) {
	clientIP := clientAddr(r)

	// Record attempt first (before any early returns).
	s.sessions.RecordAttempt(clientIP)

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "LOGIN_ATTEMPT",
		Detail:  "unlock attempt initiated",
		Outcome: "pending",
	})

	// Rate limit check.
	if err := s.sessions.CheckRateLimit(clientIP); err != nil {
		s.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "LOGIN_FAILED",
			Detail:  "rate limited: too many attempts",
			Outcome: "denied",
		})
		s.renderLoginPage(w, r, "", true)
		return
	}

	// No YubiKey manager → cannot authenticate.
	if s.yubikey == nil {
		s.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "LOGIN_FAILED",
			Detail:  "no YubiKey manager configured",
			Outcome: "denied",
		})
		s.renderLoginPage(w, r, "No YubiKey configured — contact operator.", false)
		return
	}

	// Perform YubiKey challenge-response unlock.
	sess, err := s.yubikey.Unlock(r.Context())
	if err != nil {
		reason := classifyLoginError(err)
		s.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "LOGIN_FAILED",
			Detail:  "unlock failed: " + reason,
			Outcome: "denied",
		})
		s.renderLoginPage(w, r, loginErrorMessage(err), false)
		return
	}

	// YubiKey unlock succeeded — create our own session in the session store.
	newSess, createErr := s.sessions.Create()
	if createErr != nil {
		s.logger.Write(audit.Entry{
			Actor:   "meshx-manager",
			Action:  "LOGIN_FAILED",
			Detail:  "session creation failed",
			Outcome: "error",
			Error:   createErr.Error(),
		})
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Discard the yubikey.Session token — we use our own.
	_ = sess

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "LOGIN_SUCCESS",
		Detail:  "panel unlocked via YubiKey",
		Outcome: "success",
	})

	// Set session cookie: HttpOnly, SameSite=Strict, no Secure (loopback only).
	http.SetCookie(w, &http.Cookie{
		Name:     session.CookieName,
		Value:    newSess.Token,
		Path:     "/",
		MaxAge:   int(session.SessionDuration.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// sessionToken extracts the session token from the request cookie.
func sessionToken(r *http.Request) string {
	c, err := r.Cookie(session.CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// isAPIRequest returns true if the request looks like an API call (not browser HTML).
func isAPIRequest(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		return true
	}
	// Paths starting with /api/ are always API.
	return strings.HasPrefix(r.URL.Path, "/api/")
}

// clientAddr returns the remote IP for rate limiting.
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// classifyLoginError returns a category string for audit logging.
// No raw nonce, signature bytes, or key material is included.
func classifyLoginError(err error) string {
	switch {
	case errors.Is(err, yubikey.ErrNoYubiKey):
		return "NO_DEVICE"
	case errors.Is(err, yubikey.ErrTouchTimeout):
		return "TOUCH_TIMEOUT"
	case errors.Is(err, yubikey.ErrTouchDenied):
		return "BAD_SIGNATURE"
	default:
		return "INTERNAL"
	}
}

// loginErrorMessage returns a safe user-facing error for the login form.
func loginErrorMessage(err error) string {
	switch {
	case errors.Is(err, yubikey.ErrNoYubiKey):
		return "YubiKey not detected — insert and try again."
	case errors.Is(err, yubikey.ErrTouchTimeout):
		return "Touch timed out — try again and touch promptly."
	case errors.Is(err, yubikey.ErrTouchDenied):
		return "Authentication failed — wrong key or touch denied."
	default:
		return "Authentication failed — try again."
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

	entries := s.logger.ReadAll()
	lastAudit := ""
	if len(entries) > 0 {
		lastAudit = entries[len(entries)-1].Timestamp.UTC().Format(time.RFC3339)
	}

	providerConfigured := false
	if _, err := s.providerStore.GetToken(r.Context()); err == nil {
		providerConfigured = true
	}

	page := ui.IndexPage{
		Title:              "MESHX Manager — Local Operator Panel",
		NodeCount:          s.registry.NodeCount(),
		AuditEntryCount:    len(entries),
		LastAuditTime:      lastAudit,
		ProviderConfigured: providerConfigured,
		UptimeStr:          formatUptime(s.counters.StartedAt),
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
	// Accept: text/html or bare GET → HTML panel.
	// Accept: application/json or ?format=json → JSON probe response.
	if r.URL.Query().Get("format") == "json" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}

	entries := s.logger.ReadAll()
	providerTokenOK := false
	providerHint := ""
	if tok, err := s.providerStore.GetToken(r.Context()); err == nil {
		providerTokenOK = true
		if len(tok) >= 4 {
			providerHint = "****" + tok[len(tok)-4:]
		}
	}

	page := ui.HealthPage{
		Title:           "Health Check",
		UptimeStr:       formatUptime(s.counters.StartedAt),
		StartedAt:       s.counters.StartedAt.Format(time.RFC3339),
		RegistryOK:      true,
		NodeCount:       s.registry.NodeCount(),
		AuditOK:         true,
		AuditEntryCount: len(entries),
		AuditPath:       s.logger.Path(),
		ProviderTokenOK: providerTokenOK,
		ProviderHint:    providerHint,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderHealth(w, page)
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

// --- Activation API handlers (Sprint 3) ---

// activationPreflightRequest is the JSON body for preflight check.
type activationPreflightRequest struct {
	NodeName string `json:"node_name"`
}

// activationPreflightResponse is the JSON response for preflight check.
type activationPreflightResponse struct {
	NodeName  string                     `json:"node_name"`
	Status    string                     `json:"status"`
	AllPassed bool                       `json:"all_passed"`
	Items     []activationChecklistItem  `json:"items"`
}

type activationChecklistItem struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// activationApplyRequest is the JSON body for activation command.
type activationApplyRequest struct {
	NodeName        string `json:"node_name"`
	ArtifactSig     string `json:"artifact_sig"` // Base64 or hex-encoded signature.
	Operator        string `json:"operator"`
	Acknowledgement string `json:"acknowledgement"`
}

// activationApplyResponse is the JSON response for activation command.
type activationApplyResponse struct {
	NodeName       string `json:"node_name"`
	PreviousStatus string `json:"previous_status"`
	NewStatus      string `json:"new_status"`
	Operator       string `json:"operator"`
	ActivatedAt    string `json:"activated_at"`
	CliInstruction string `json:"cli_instruction"`
	OK             bool   `json:"ok"`
}

func (s *Server) handleActivationPreflight(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body activationPreflightRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	result, err := s.activation.PreflightCheck(body.NodeName)
	if err != nil {
		http.Error(w, "preflight check failed", http.StatusInternalServerError)
		return
	}

	resp := activationPreflightResponse{
		NodeName:  result.NodeName,
		Status:    string(result.Status),
		AllPassed: result.AllPassed,
	}
	for _, item := range result.Items {
		resp.Items = append(resp.Items, activationChecklistItem{
			Name:   item.Name,
			Passed: item.Passed,
			Detail: item.Detail,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleActivationApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body activationApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	result, err := s.activation.Activate(activation.ActivationRequest{
		NodeName:        body.NodeName,
		ArtifactSig:     []byte(body.ArtifactSig),
		Operator:        body.Operator,
		Acknowledgement: body.Acknowledgement,
	})
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	resp := activationApplyResponse{
		NodeName:       result.NodeName,
		PreviousStatus: string(result.PreviousStatus),
		NewStatus:      string(result.NewStatus),
		Operator:       result.Operator,
		ActivatedAt:    result.ActivatedAt.UTC().Format(time.RFC3339),
		CliInstruction: result.CliInstruction,
		OK:             true,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// --- Observability + Node CRUD handlers (Sprint 4) ---

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	snap := observability.CollectSnapshot(s.counters, s.registry, s.logger)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	observability.WritePrometheus(w, snap)
}

// nodeAddRequest is the JSON body for adding a node.
type nodeAddRequest struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Platform string `json:"platform"`
	Region   string `json:"region,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

// nodeAddResponse is the JSON response for node add/remove.
type nodeAddResponse struct {
	NodeName string `json:"node_name"`
	Status   string `json:"status"`
	OK       bool   `json:"ok"`
}

// nodeRemoveRequest is the JSON body for removing a node.
type nodeRemoveRequest struct {
	Name string `json:"name"`
}

func (s *Server) handleNodeAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body nodeAddRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	if body.Name == "" {
		http.Error(w, "node name is required", http.StatusBadRequest)
		return
	}

	err := s.registry.AddNode(store.Node{
		Name:     body.Name,
		Role:     store.NodeRole(body.Role),
		Platform: body.Platform,
		Region:   body.Region,
		Notes:    body.Notes,
	})
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	s.logger.Write(audit.Entry{
		Actor:    "operator",
		Action:   "node_add",
		Detail:   fmt.Sprintf("added node %q (role: %s, platform: %s)", body.Name, body.Role, body.Platform),
		NodeName: body.Name,
		Outcome:  "success",
	})

	resp := nodeAddResponse{
		NodeName: body.Name,
		Status:   string(store.StatusNotEnrolled),
		OK:       true,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleNodeRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body nodeRemoveRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	if body.Name == "" {
		http.Error(w, "node name is required", http.StatusBadRequest)
		return
	}

	err := s.registry.RemoveNode(body.Name)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	s.logger.Write(audit.Entry{
		Actor:    "operator",
		Action:   "node_remove",
		Detail:   fmt.Sprintf("removed node %q from registry", body.Name),
		NodeName: body.Name,
		Outcome:  "success",
	})

	resp := nodeAddResponse{
		NodeName: body.Name,
		Status:   "removed",
		OK:       true,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// --- Provider API handlers (Phase 13 Sprint 2) ---

type providerTokenSetRequest struct {
	Token string `json:"token"`
}

type providerStatusResponse struct {
	TokenConfigured bool   `json:"token_configured"`
	TokenHint       string `json:"token_hint,omitempty"` // last 4 chars only
	Reachable       bool   `json:"reachable"`
}

func (s *Server) handleProviderPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/provider" {
		http.NotFound(w, r)
		return
	}

	// Probe token status for the page.
	tokenConfigured := false
	tokenHint := ""
	if _, err := s.providerStore.GetToken(r.Context()); err == nil {
		tokenConfigured = true
	}
	// Retrieve token for hint (last 4 only — never expose full token).
	if tok, err := s.providerStore.GetToken(r.Context()); err == nil && len(tok) >= 4 {
		tokenHint = "****" + tok[len(tok)-4:]
	}

	page := ui.ProviderPage{
		Title:           "Cloud Provider — DigitalOcean",
		TokenConfigured: tokenConfigured,
		TokenHint:       tokenHint,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderProvider(w, page)
}

func (s *Server) handleProviderStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	resp := providerStatusResponse{}

	tok, err := s.providerStore.GetToken(r.Context())
	if err == nil && tok != "" {
		resp.TokenConfigured = true
		if len(tok) >= 4 {
			resp.TokenHint = "****" + tok[len(tok)-4:]
		}
		// Quick reachability check.
		if _, listErr := s.providerDO.ListRegions(r.Context()); listErr == nil {
			resp.Reachable = true
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleProviderTokenSet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body providerTokenSetRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	if err := s.providerStore.SetToken(r.Context(), body.Token); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provider_token_set",
		Detail:  "DigitalOcean token configured",
		Outcome: "success",
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":         true,
		"token_hint": "****" + body.Token[len(body.Token)-4:],
	})
}

func (s *Server) handleProviderTokenClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := s.providerStore.ClearToken(r.Context()); err != nil {
		http.Error(w, "clear failed", http.StatusInternalServerError)
		return
	}

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provider_token_clear",
		Detail:  "DigitalOcean token removed",
		Outcome: "success",
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"ok": "true"})
}

func (s *Server) handleProviderRegions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	regions, err := s.providerDO.ListRegions(r.Context())
	if err != nil {
		writeProviderError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(regions)
}

func (s *Server) handleProviderSizes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sizes, err := s.providerDO.ListSizes(r.Context())
	if err != nil {
		writeProviderError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(sizes)
}

func (s *Server) handleProviderImages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	images, err := s.providerDO.ListImages(r.Context())
	if err != nil {
		writeProviderError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(images)
}

// --- Provision Template handlers (Phase 13 Sprint 3) ---

type provisionTemplateAddRequest struct {
	Name        string                 `json:"name"`
	Role        provider.ProvisionRole `json:"role"`
	Region      string                 `json:"region"`
	SizeSlug    string                 `json:"size_slug"`
	ImageID     int                    `json:"image_id"`
	Tags        []string               `json:"tags"`
	Description string                 `json:"description,omitempty"`
}

type provisionTemplateRemoveRequest struct {
	Name string `json:"name"`
}

func (s *Server) handleProvisionTemplates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	templates := s.templates.ListTemplates()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(templates)
}

func (s *Server) handleProvisionTemplateAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body provisionTemplateAddRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	tmpl := provider.ProvisionTemplate{
		Name:        body.Name,
		Role:        body.Role,
		Region:      body.Region,
		SizeSlug:    body.SizeSlug,
		ImageID:     body.ImageID,
		Tags:        body.Tags,
		Description: body.Description,
	}
	if err := s.templates.AddTemplate(tmpl); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provision_template_add",
		Detail:  fmt.Sprintf("added template %q (role: %s, region: %s)", body.Name, body.Role, body.Region),
		Outcome: "success",
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":   true,
		"name": body.Name,
	})
}

func (s *Server) handleProvisionTemplateRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body provisionTemplateRemoveRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if err := s.templates.RemoveTemplate(body.Name); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provision_template_remove",
		Detail:  fmt.Sprintf("removed template %q", body.Name),
		Outcome: "success",
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"ok": "true", "name": body.Name})
}

func (s *Server) handleProvisionPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body provider.ProvisionRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	tmpl, ok := s.templates.GetTemplate(body.TemplateName)
	if !ok {
		http.Error(w, fmt.Sprintf("template %q not found", body.TemplateName), http.StatusNotFound)
		return
	}

	if body.NodeName == "" {
		http.Error(w, "node_name is required", http.StatusBadRequest)
		return
	}

	ud := provider.GenerateCloudInit(provider.CloudInitConfig{
		NodeName: body.NodeName,
		Role:     tmpl.Role,
		Region:   tmpl.Region,
	})

	preview := provider.ProvisionPreview{
		TemplateName: tmpl.Name,
		NodeName:     body.NodeName,
		Role:         tmpl.Role,
		Region:       tmpl.Region,
		SizeSlug:     tmpl.SizeSlug,
		ImageID:      tmpl.ImageID,
		Tags:         tmpl.Tags,
		UserData:     ud,
		ReadyToApply: true,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(preview)
}

func (s *Server) handleProvisionUserdata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body provider.ProvisionRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	tmpl, ok := s.templates.GetTemplate(body.TemplateName)
	if !ok {
		http.Error(w, fmt.Sprintf("template %q not found", body.TemplateName), http.StatusNotFound)
		return
	}

	if body.NodeName == "" {
		http.Error(w, "node_name is required", http.StatusBadRequest)
		return
	}

	ud := provider.GenerateCloudInit(provider.CloudInitConfig{
		NodeName: body.NodeName,
		Role:     tmpl.Role,
		Region:   tmpl.Region,
	})

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provision_userdata_generated",
		Detail:  fmt.Sprintf("userdata for node %q from template %q (role: %s)", body.NodeName, body.TemplateName, tmpl.Role),
		Outcome: "success",
	})

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, ud)
}

// --- Provision Apply (Phase 13 Sprint 4) ---

// provisionApplyRequest is the gated body for the provision/apply endpoint.
// Requires operator identity and explicit acknowledgement.
type provisionApplyRequest struct {
	TemplateName     string `json:"template_name"`
	NodeName         string `json:"node_name"`
	Operator         string `json:"operator"`
	Acknowledgement string `json:"acknowledgement"`
}

// provisionApplyResponse is the result of a successful provision.
type provisionApplyResponse struct {
	NodeName   string `json:"node_name"`
	Role       string `json:"role"`
	Region     string `json:"region"`
	DropletID  int    `json:"droplet_id"`
	IPAddress  string `json:"ip_address"`
	FirewallID string `json:"firewall_id,omitempty"`
	CreatedAt  string `json:"created_at"`
	OK         bool   `json:"ok"`
}

func (s *Server) handleProvisionApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body provisionApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	if body.Operator == "" {
		http.Error(w, "operator identity is required", http.StatusForbidden)
		return
	}

	if body.Acknowledgement != "I acknowledge" {
		http.Error(w, "acknowledgement must be 'I acknowledge'", http.StatusForbidden)
		return
	}

	tmpl, ok := s.templates.GetTemplate(body.TemplateName)
	if !ok {
		http.Error(w, fmt.Sprintf("template %q not found", body.TemplateName), http.StatusNotFound)
		return
	}

	if body.NodeName == "" {
		http.Error(w, "node_name is required", http.StatusBadRequest)
		return
	}

	ud := provider.GenerateCloudInit(provider.CloudInitConfig{
		NodeName: body.NodeName,
		Role:     tmpl.Role,
		Region:   tmpl.Region,
	})

	result, err := s.providerDO.ProvisionWithDefaults(r.Context(), tmpl, body.NodeName, ud)
	if err != nil {
		s.logger.Write(audit.Entry{
			Actor:    body.Operator,
			Action:   "provision_apply",
			Detail:   fmt.Sprintf("failed to provision node %q: %v", body.NodeName, err),
			NodeName: body.NodeName,
			Outcome:  "error",
			Error:    err.Error(),
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	s.logger.Write(audit.Entry{
		Actor:    body.Operator,
		Action:   "provision_apply",
		Detail:   fmt.Sprintf("provisioned node %q (droplet %d, IP %s)", body.NodeName, result.DropletID, result.IPAddress),
		NodeName: body.NodeName,
		Outcome:  "success",
	})

	resp := provisionApplyResponse{
		NodeName:   result.NodeName,
		Role:       string(result.Role),
		Region:     result.Region,
		DropletID:  result.DropletID,
		IPAddress:  result.IPAddress,
		FirewallID: result.FirewallID,
		CreatedAt:  result.CreatedAt.UTC().Format(time.RFC3339),
		OK:         true,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func writeProviderError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, provider.ErrTokenMissing):
		code = http.StatusPreconditionFailed
	case errors.Is(err, provider.ErrUnauthorized):
		code = http.StatusUnauthorized
	case errors.Is(err, provider.ErrRateLimit):
		code = http.StatusTooManyRequests
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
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

// formatUptime returns a human-readable duration string since startedAt.
func formatUptime(startedAt time.Time) string {
	d := time.Since(startedAt)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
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
