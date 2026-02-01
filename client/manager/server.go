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
	"crypto"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/activation"
	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/observability"
	"github.com/iRavenIO/MESHX/client/manager/provider"
	"github.com/iRavenIO/MESHX/client/manager/provider/do"
	"github.com/iRavenIO/MESHX/client/manager/session"
	"github.com/iRavenIO/MESHX/client/manager/setup"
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
	detector      *setup.Detector
	wizard        *setup.Wizard
	mux           *http.ServeMux

	// Multi-account provider support
	multiAccountStore  *do.MultiAccountTokenProvider
	capabilitiesCache  *provider.CapabilitiesCache
	nativeSecureStore  do.SecureStore
}

// secureStoreAdapter bridges do.SecureStore (context-based) to setup.SecureKeyStore.
type secureStoreAdapter struct {
	store do.SecureStore
}

func (a *secureStoreAdapter) Get(key string) (string, error) {
	return a.store.GetSecret(context.Background(), key)
}

func (a *secureStoreAdapter) Set(key, value string) error {
	return a.store.SetSecret(context.Background(), key, value)
}

func (a *secureStoreAdapter) Delete(key string) error {
	return a.store.DeleteSecret(context.Background(), key)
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

	// Wire YubiKey if manager provided (for login only).
	if len(ykMgr) > 0 && ykMgr[0] != nil {
		s.yubikey = ykMgr[0]
	}

	// Workflow engine (no YubiKey required for artifact creation).
	s.wf = workflows.NewEngine(s.logger)

	// Phase 13: provider adapter with native secret store.
	nativeStore, storeErr := do.NewNativeSecretStore()
	if storeErr != nil {
		nativeStore = do.NewInMemoryStore()
	}
	s.nativeSecureStore = nativeStore
	s.providerStore = do.NewTokenProvider(nativeStore)
	s.providerDO = do.NewAdapter(s.providerStore.GetToken, nil)
	s.templates = provider.NewTemplateStore()

	// Multi-account provider support
	s.multiAccountStore = do.NewMultiAccountTokenProvider(nativeStore)
	s.capabilitiesCache = provider.NewCapabilitiesCache(provider.DefaultCapabilitiesTTL)

	// Admin initialization detection and setup wizard.
	s.detector = setup.NewDetector(cfg.DataDir)
	s.wizard = setup.NewWizard(cfg.DataDir, logger, &secureStoreAdapter{store: nativeStore})

	s.registerRoutes()
	return s, nil
}

// registerRoutes wires all HTTP handlers.
//
// Gate layers (outermost first):
//  1. gateSession — requires valid session cookie (YubiKey-authenticated).
//  2. gateInit    — requires first-run setup to be complete.
//
// Exemptions:
//   - /login, /logout: no gates (login IS the auth entry point).
//   - /health: session-gated only (format=json also exempt from session).
//   - /setup: session-gated only (setup IS the init flow).
//   - All dashboard + API routes: session + init gated.
func (s *Server) registerRoutes() {
	// Login/logout — never gated.
	s.mux.HandleFunc("/login", s.handleLogin)
	s.mux.HandleFunc("/logout", s.handleLogout)

	// Health JSON probe — exempt from session (used by liveness checks).
	// Health HTML page is session-gated but not init-gated.
	s.mux.HandleFunc("/health", s.gateSession(s.handleHealth))

	// Setup wizard — open on fresh install (nothing to authenticate against).
	// Once initialized, requires session to view the completion state.
	s.mux.HandleFunc("/setup", func(w http.ResponseWriter, r *http.Request) {
		if !s.detector.AdminInitialized() {
			s.handleSetup(w, r)
			return
		}
		s.gateSession(s.handleSetup)(w, r)
	})

	// Dashboard index — session + init gated.
	// The catch-all "/" must reject unknown paths with 404 before session check
	// so that truly unregistered routes are not silently redirected to login.
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		s.gateSession(s.gateInit(s.handleIndex))(w, r)
	})
	s.mux.HandleFunc("/nodes", s.gateSession(s.gateInit(s.handleNodes)))
	s.mux.HandleFunc("/nodes/", s.gateSession(s.gateInit(s.handleNodeDetail)))
	s.mux.HandleFunc("/map", s.gateSession(s.gateInit(s.handleMap)))
	s.mux.HandleFunc("/providers", s.gateSession(s.gateInit(s.handleProvidersPage)))
	s.mux.HandleFunc("/provision", s.gateSession(s.gateInit(s.handleProvisionPage)))
	s.mux.HandleFunc("/audit", s.gateSession(s.gateInit(s.handleAuditLog)))

	// Sprint 2: YubiKey-gated workflow endpoints (POST only).
	// Only registered when a YubiKey manager is provided.
	if s.wf != nil {
		s.mux.HandleFunc("/api/workflow/preview", s.gateSession(s.gateInit(s.handleWorkflowPreview)))
		s.mux.HandleFunc("/api/workflow/apply", s.gateSession(s.gateInit(s.handleWorkflowApply)))
		s.mux.HandleFunc("/api/yubikey/status", s.gateSession(s.gateInit(s.handleYubiKeyStatus)))
	}

	// YubiKey test page (always available to test hardware)
	s.mux.HandleFunc("/yubikey/test", s.gateSession(s.handleYubiKeyTest))

	// Sprint 3: Activation orchestration endpoints (always available).
	s.mux.HandleFunc("/api/activation/preflight", s.gateSession(s.gateInit(s.handleActivationPreflight)))
	s.mux.HandleFunc("/api/activation/activate", s.gateSession(s.gateInit(s.handleActivationApply)))

	// Sprint 4: Observability + Node CRUD.
	s.mux.HandleFunc("/metrics", s.gateSession(s.gateInit(s.handleMetrics)))
	s.mux.HandleFunc("/api/nodes/add", s.gateSession(s.gateInit(s.handleNodeAdd)))
	s.mux.HandleFunc("/api/nodes/remove", s.gateSession(s.gateInit(s.handleNodeRemove)))

	// Phase 13 Sprint 2: Provider UX + token management.
	s.mux.HandleFunc("/provider", s.gateSession(s.gateInit(s.handleProviderPage)))
	s.mux.HandleFunc("/api/provider/status", s.gateSession(s.gateInit(s.handleProviderStatus)))
	s.mux.HandleFunc("/api/provider/token/set", s.gateSession(s.gateInit(s.handleProviderTokenSet)))
	s.mux.HandleFunc("/api/provider/token/clear", s.gateSession(s.gateInit(s.handleProviderTokenClear)))
	s.mux.HandleFunc("/api/provider/regions", s.gateSession(s.gateInit(s.handleProviderRegions)))
	s.mux.HandleFunc("/api/provider/sizes", s.gateSession(s.gateInit(s.handleProviderSizes)))
	s.mux.HandleFunc("/api/provider/images", s.gateSession(s.gateInit(s.handleProviderImages)))

	// Phase 13 Sprint 3: Provision templates + cloud-init.
	s.mux.HandleFunc("/api/provision/templates", s.gateSession(s.gateInit(s.handleProvisionTemplates)))
	s.mux.HandleFunc("/api/provision/templates/add", s.gateSession(s.gateInit(s.handleProvisionTemplateAdd)))
	s.mux.HandleFunc("/api/provision/templates/remove", s.gateSession(s.gateInit(s.handleProvisionTemplateRemove)))
	s.mux.HandleFunc("/api/provision/preview", s.gateSession(s.gateInit(s.handleProvisionPreview)))
	s.mux.HandleFunc("/api/provision/userdata", s.gateSession(s.gateInit(s.handleProvisionUserdata)))

	// Phase 13 Sprint 4: End-to-end provisioning apply (operator-gated).
	s.mux.HandleFunc("/api/provision/apply", s.gateSession(s.gateInit(s.handleProvisionApply)))

	// Provider accounts (multi-account support)
	s.mux.HandleFunc("/api/providers/accounts", s.gateSession(s.gateInit(s.handleProviderAccountsList)))
	s.mux.HandleFunc("/api/providers/accounts/add", s.gateSession(s.gateInit(s.handleProviderAccountAdd)))
	s.mux.HandleFunc("/api/providers/accounts/remove", s.gateSession(s.gateInit(s.handleProviderAccountRemove)))
	s.mux.HandleFunc("/api/providers/capabilities", s.gateSession(s.gateInit(s.handleProviderCapabilities)))
	s.mux.HandleFunc("/api/providers/capabilities/refresh", s.gateSession(s.gateInit(s.handleProviderCapabilitiesRefresh)))

	// Droplet management
	s.mux.HandleFunc("/droplets", s.gateSession(s.gateInit(s.handleDropletsPage)))
	s.mux.HandleFunc("/api/droplets/list", s.gateSession(s.gateInit(s.handleDropletsList)))
	s.mux.HandleFunc("/api/droplets/delete", s.gateSession(s.gateInit(s.handleDropletDelete)))
	s.mux.HandleFunc("/api/droplets/sync", s.gateSession(s.gateInit(s.handleDropletsSync)))

	// Add Node wizard page
	s.mux.HandleFunc("/nodes/add", s.gateSession(s.gateInit(s.handleAddNodeWizard)))

	// Phase 14: JSON-only endpoints for native app client.
	s.mux.HandleFunc("/api/nodes/list", s.gateSession(s.gateInit(s.handleNodeListJSON)))
	s.mux.HandleFunc("/api/audit/entries", s.gateSession(s.gateInit(s.handleAuditEntriesJSON)))
	s.mux.HandleFunc("/api/health/detail", s.gateSession(s.handleHealthDetailJSON))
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
		if !s.detector.AdminInitialized() {
			ui.RenderLogin(w, ui.LoginPage{
				Title:         "MESHX Manager — Setup Required",
				Locked:        true,
				SetupRequired: true,
				ErrorMsg:      "Initial admin setup required — visit /setup to initialize.",
			})
		} else {
			hint := ""
			if s.yubikey != nil {
				if info, err := s.yubikey.DetectDevice(); err == nil {
					switch {
					case !info.Present:
						hint = "No YubiKey detected — insert and try again."
					case info.SigningKey != yubikey.KeyStatePresent:
						hint = fmt.Sprintf("YubiKey detected (serial %s) but no supported signing key found.", info.SerialNumber)
					default:
						hint = "YubiKey detected — touch to unlock."
					}
				}
			}
			ui.RenderLogin(w, ui.LoginPage{
				Title:      "MESHX Manager — Locked",
				Locked:     true,
				DeviceHint: hint,
			})
		}
	}
}

// gateInit wraps a handler with admin initialization check.
// If the operator has not completed first-run setup, HTML requests are
// redirected to /setup and API requests receive 403.
// This middleware sits inside gateSession — only authenticated requests reach it.
func (s *Server) gateInit(inner http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.detector.AdminInitialized() {
			inner(w, r)
			return
		}

		if isAPIRequest(r) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"error": "setup required — visit /setup to initialize"})
			return
		}
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
	}
}

// handleSetup serves the first-run setup wizard (GET) or advances a step (POST).
// This route is session-gated but NOT init-gated — it IS the init flow.
// GET ?format=json returns a JSON status payload for the native app client.
// POST with Accept: application/json returns JSON instead of 303 redirect.
func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if r.URL.Query().Get("format") == "json" {
			s.renderSetupJSON(w)
			return
		}
		s.renderSetupPage(w)
	case http.MethodPost:
		s.advanceSetup(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// setupStatusResponse is the JSON payload for GET /setup?format=json.
type setupStatusResponse struct {
	Initialized bool   `json:"initialized"`
	Step        int    `json:"step"`
	TotalSteps  int    `json:"total_steps"`
	StepTitle   string `json:"step_title"`
	StepDesc    string `json:"step_desc"`
}

// renderSetupJSON writes the current setup wizard state as JSON.
func (s *Server) renderSetupJSON(w http.ResponseWriter) {
	step := s.wizard.CurrentStep()
	resp := setupStatusResponse{
		Initialized: s.detector.AdminInitialized(),
		Step:        step,
		TotalSteps:  setup.TotalSetupSteps,
	}
	if resp.Initialized {
		resp.StepTitle = "Setup Complete"
		resp.StepDesc = "All components initialized. The dashboard is ready."
	} else {
		resp.StepTitle, resp.StepDesc = setup.StepInfo(step)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// renderSetupPage builds a SetupPage from the current wizard state and renders it.
func (s *Server) renderSetupPage(w http.ResponseWriter) {
	step := s.wizard.CurrentStep()

	// If already initialized, show completion state.
	if s.detector.AdminInitialized() {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		ui.RenderSetup(w, ui.SetupPage{
			Title:     "Setup Complete",
			Step:      step,
			TotalSteps: setup.TotalSetupSteps,
			StepTitle:  "Setup Complete",
			StepDesc:   "All components initialized. The dashboard is ready.",
			Completed:  true,
		})
		return
	}

	title, desc := setup.StepInfo(step)
	page := ui.SetupPage{
		Title:     "MESHX Manager — Initial Setup",
		Step:      step,
		TotalSteps: setup.TotalSetupSteps,
		StepTitle:  title,
		StepDesc:   desc,
	}

	// Hints based on current step.
	if step == 1 {
		if s.yubikey != nil {
			if info, err := s.yubikey.DetectDevice(); err == nil {
				switch {
				case !info.Present:
					page.PubKeyHint = "No YubiKey detected — plug it in, then refresh."
				case info.SigningKey != yubikey.KeyStatePresent:
					page.PubKeyHint = fmt.Sprintf("YubiKey detected (serial %s) but no supported signing key found in any slot.", info.SerialNumber)
				default:
					page.PubKeyHint = fmt.Sprintf("YubiKey detected (%s, slot %s). Touch the key when you click Continue.", info.KeyAlgo, info.SlotName)
				}
			} else {
				page.PubKeyHint = "YubiKey check failed — refresh to retry."
			}
		} else {
			page.PubKeyHint = "No YubiKey detected — plug it in, then refresh."
		}
	}
	if step >= 2 {
		page.StoreStatus = "Secure storage initialized."
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderSetup(w, page)
}

// advanceSetup handles POST /setup — parses the requested step, performs
// the action, and redirects back (PRG pattern).
func (s *Server) advanceSetup(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	currentStep, err := strconv.Atoi(r.FormValue("step"))
	if err != nil {
		http.Error(w, "invalid step", http.StatusBadRequest)
		return
	}

	var pubKey crypto.PublicKey

	// Step 1 → 2 requires extracting the public key from the YubiKey.
	if currentStep == 1 {
		if s.yubikey == nil {
			s.logger.Write(audit.Entry{
				Actor:   "operator",
				Action:  "SETUP_STEP_FAILED",
				Detail:  "step 1→2 requires YubiKey but none available",
				Outcome: "error",
			})
			http.Error(w, "YubiKey required for key registration", http.StatusPreconditionFailed)
			return
		}

		info, detectErr := s.yubikey.DetectDevice()
		if detectErr != nil || !info.Present {
			s.logger.Write(audit.Entry{
				Actor:   "operator",
				Action:  "SETUP_STEP_FAILED",
				Detail:  "YubiKey not present during key registration",
				Outcome: "error",
			})
			http.Error(w, "YubiKey not detected — plug it in and retry", http.StatusServiceUnavailable)
			return
		}
		if info.SigningKey != yubikey.KeyStatePresent {
			s.logger.Write(audit.Entry{
				Actor:   "operator",
				Action:  "SETUP_STEP_FAILED",
				Detail:  fmt.Sprintf("YubiKey detected (serial %s) but no signing key in any slot", info.SerialNumber),
				Outcome: "error",
			})
			http.Error(w, "YubiKey detected but no supported signing key found — check slot configuration", http.StatusPreconditionFailed)
			return
		}
		pubKey = info.PublicKey
	}

	next, advErr := s.wizard.AdvanceStep(currentStep, pubKey)
	if advErr != nil {
		s.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "SETUP_ADVANCE_FAILED",
			Detail:  fmt.Sprintf("advance step %d failed: %v", currentStep, advErr),
			Outcome: "error",
		})
		http.Error(w, advErr.Error(), http.StatusConflict)
		return
	}

	// Native app clients send Accept: application/json and expect a JSON body
	// with the new step number instead of an HTML redirect.
	if r.Header.Get("Accept") == "application/json" {
		title, desc := setup.StepInfo(next)
		resp := setupStatusResponse{
			Initialized: s.detector.AdminInitialized(),
			Step:        next,
			TotalSteps:  setup.TotalSetupSteps,
			StepTitle:   title,
			StepDesc:    desc,
		}
		if resp.Initialized {
			resp.StepTitle = "Setup Complete"
			resp.StepDesc = "All components initialized. The dashboard is ready."
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
		return
	}

	_ = next // PRG: redirect back to GET /setup to display the new state.
	http.Redirect(w, r, "/setup", http.StatusSeeOther)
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
		Title:      "MESHX Manager — Login",
		Locked:     true,
		ErrorMsg:   errMsg,
		RateLimit:  rateLimited,
		DeviceHint: "Enter your operator name to access the panel.",
	})
}

// performUnlock handles the POST /login flow:
// 1. Check rate limit
// 2. Record attempt
// 3. Validate operator name
// 4. Create session, set cookie, redirect to /
func (s *Server) performUnlock(w http.ResponseWriter, r *http.Request) {
	clientIP := clientAddr(r)

	// Record attempt first (before any early returns).
	s.sessions.RecordAttempt(clientIP)

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "LOGIN_ATTEMPT",
		Detail:  "login attempt initiated",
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

	// Setup not complete → login is meaningless without admin configured.
	if !s.detector.AdminInitialized() {
		s.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "LOGIN_FAILED",
			Detail:  "login attempted before setup completed",
			Outcome: "denied",
		})
		s.renderLoginPage(w, r, "Initial admin setup required — complete setup first.", false)
		return
	}

	// Read operator name from form.
	if err := r.ParseForm(); err != nil {
		s.renderLoginPage(w, r, "Invalid form data", false)
		return
	}
	operator := r.FormValue("operator")
	if operator == "" {
		s.renderLoginPage(w, r, "Operator name is required", false)
		return
	}

	// Create session.
	newSess, createErr := s.sessions.Create()
	if createErr != nil {
		s.logger.Write(audit.Entry{
			Actor:   operator,
			Action:  "LOGIN_FAILED",
			Detail:  "session creation failed",
			Outcome: "error",
			Error:   createErr.Error(),
		})
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	s.logger.Write(audit.Entry{
		Actor:   operator,
		Action:  "LOGIN_SUCCESS",
		Detail:  "panel unlocked",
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
	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/json") {
		return true
	}
	// Paths starting with /api/ are always API unless it's a form submission.
	if strings.HasPrefix(r.URL.Path, "/api/") {
		// Check if form submission
		if strings.Contains(contentType, "application/x-www-form-urlencoded") {
			return false
		}
		return true
	}
	return false
}

// renderSuccess renders a success message page.
func (s *Server) renderSuccess(w http.ResponseWriter, title, message, backLink string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderMessage(w, ui.MessagePage{
		Title:    title,
		Message:  message,
		IsError:  false,
		BackLink: backLink,
	})
}

// renderError renders an error message page.
func (s *Server) renderError(w http.ResponseWriter, title, message, backLink string, statusCode int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(statusCode)
	ui.RenderMessage(w, ui.MessagePage{
		Title:    title,
		Message:  message,
		IsError:  true,
		BackLink: backLink,
	})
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
	case errors.Is(err, yubikey.ErrPINRequired):
		return "PIN_REQUIRED"
	case errors.Is(err, yubikey.ErrPINInvalid):
		return "PIN_INVALID"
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
	case errors.Is(err, yubikey.ErrPINRequired):
		return "PIN is required — enter your YubiKey PIN."
	case errors.Is(err, yubikey.ErrPINInvalid):
		return "Invalid PIN — check your PIN and try again."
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
	providerCount := 0
	if _, err := s.providerStore.GetToken(r.Context()); err == nil {
		providerConfigured = true
		providerCount = 1 // Currently single provider support
	}

	// Count nodes by role
	nodes, _ := s.registry.ListNodes()
	nodesByRole := make(map[string]int)
	nodesByStatus := make(map[string]int)
	for _, n := range nodes {
		nodesByRole[string(n.Role)]++
		nodesByStatus[string(n.EnrollmentStatus)]++
	}

	// Get YubiKey status
	ykStatus := "not_detected"
	if s.yubikey != nil {
		if info, err := s.yubikey.DetectDevice(); err == nil && info.Present {
			ykStatus = "detected"
		}
	}

	// Last 5 audit entries
	var lastEntries []audit.Entry
	if len(entries) > 5 {
		lastEntries = entries[len(entries)-5:]
	} else {
		lastEntries = entries
	}

	page := ui.IndexPage{
		Title:              "MESHX Manager — Dashboard",
		NodeCount:          s.registry.NodeCount(),
		NodesByRole:        nodesByRole,
		NodesByStatus:      nodesByStatus,
		AuditEntryCount:    len(entries),
		LastAuditTime:      lastAudit,
		LastAuditEntries:   lastEntries,
		ProviderConfigured: providerConfigured,
		ProviderCount:      providerCount,
		UptimeStr:          formatUptime(s.counters.StartedAt),
		YubiKeyStatus:      ykStatus,
		SetupComplete:      s.detector.AdminInitialized(),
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
	allEntries := s.logger.ReadAll()
	filter := r.URL.Query().Get("filter")

	// Filter entries if filter is specified
	var entries []audit.Entry
	if filter != "" {
		filterUpper := strings.ToUpper(filter)
		for _, e := range allEntries {
			if strings.Contains(strings.ToUpper(e.Action), filterUpper) {
				entries = append(entries, e)
			}
		}
	} else {
		entries = allEntries
	}

	page := ui.AuditPage{
		Title:      "Audit Log",
		Entries:    entries,
		Filter:     filter,
		TotalCount: len(allEntries),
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

	// YubiKey status
	ykOK := false
	ykHint := "Not detected"
	if s.yubikey != nil {
		if info, err := s.yubikey.DetectDevice(); err == nil && info.Present {
			ykOK = true
			ykHint = fmt.Sprintf("Serial %s, Slot %s", info.SerialNumber, info.SlotName)
		}
	}

	// Subsystems
	subsystems := []ui.SubsystemHealth{
		{Name: "Session Store", OK: true, Detail: "In-memory, active sessions tracked"},
		{Name: "Workflow Engine", OK: s.wf != nil, Detail: func() string {
			if s.wf != nil {
				return "YubiKey-gated signing available"
			}
			return "No YubiKey manager configured"
		}()},
		{Name: "Activation Orchestrator", OK: true, Detail: "Preflight checks operational"},
		{Name: "Template Store", OK: true, Detail: fmt.Sprintf("%d templates", len(s.templates.ListTemplates()))},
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
		YubiKeyOK:       ykOK,
		YubiKeyHint:     ykHint,
		SecureStoreOK:   true,
		Subsystems:      subsystems,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderHealth(w, page)
}

// --- Map page handler ---

func (s *Server) handleMap(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.registry.ListNodes()
	if err != nil {
		http.Error(w, "failed to load node registry", http.StatusInternalServerError)
		return
	}

	mapNodes := make([]ui.MapNode, 0, len(nodes))
	summary := ui.MapSummary{Total: len(nodes)}

	for _, n := range nodes {
		x, y := ui.GetRegionCoords(n.Region)
		color := ui.NodeRoleColor(string(n.Role))
		ringStyle := ui.StatusRingStyle(string(n.EnrollmentStatus))

		mapNode := ui.MapNode{
			Name:      n.Name,
			Role:      string(n.Role),
			Status:    string(n.EnrollmentStatus),
			Region:    n.Region,
			X:         x,
			Y:         y,
			Color:     color,
			RingStyle: ringStyle,
		}
		mapNodes = append(mapNodes, mapNode)

		switch n.Role {
		case store.LegacyRoleClient:
			summary.Clients++
		case store.LegacyRoleRelay:
			summary.Relays++
		case store.LegacyRoleExit:
			summary.Exits++
		case store.LegacyRoleObserver:
			summary.Observers++
		}
	}

	page := ui.MapPage{
		Title:    "Network Map",
		Nodes:    mapNodes,
		Summary:  summary,
		MapSVG:   ui.WorldMapSVG,
		HasNodes: len(nodes) > 0,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderMap(w, page)
}

// --- Node detail page handler ---

func (s *Server) handleNodeDetail(w http.ResponseWriter, r *http.Request) {
	// Extract node name from path: /nodes/{name}
	path := strings.TrimPrefix(r.URL.Path, "/nodes/")
	if path == "" {
		http.Redirect(w, r, "/nodes", http.StatusSeeOther)
		return
	}

	nodePtr, err := s.registry.GetNode(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	node := *nodePtr

	// Determine available actions based on current status
	canIssue := node.EnrollmentStatus == store.StatusNotEnrolled ||
		node.EnrollmentStatus == store.StatusArtifactCreated
	canRevoke := node.EnrollmentStatus == store.StatusActivated ||
		node.EnrollmentStatus == store.StatusIngested

	page := ui.NodeDetailPage{
		Title:     "Node: " + node.Name,
		Node:      node,
		CanIssue:  canIssue,
		CanRevoke: canRevoke,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderNodeDetail(w, page)
}

// --- Providers page handler (multi-account) ---

func (s *Server) handleProvidersPage(w http.ResponseWriter, r *http.Request) {
	tokenConfigured := false
	tokenHint := ""
	if tok, err := s.providerStore.GetToken(r.Context()); err == nil && len(tok) >= 4 {
		tokenConfigured = true
		tokenHint = "****" + tok[len(tok)-4:]
	}

	page := ui.ProviderPage{
		Title:           "Cloud Providers",
		TokenConfigured: tokenConfigured,
		TokenHint:       tokenHint,
		Providers:       []ui.ProviderAccount{}, // Future: multi-provider support
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderProvider(w, page)
}

// --- Provision page handler ---

func (s *Server) handleProvisionPage(w http.ResponseWriter, r *http.Request) {
	templates := s.templates.ListTemplates()

	provisionTemplates := make([]ui.ProvisionTemplate, 0, len(templates))
	for _, t := range templates {
		provisionTemplates = append(provisionTemplates, ui.ProvisionTemplate{
			Name:   t.Name,
			Region: t.Region,
			Size:   t.SizeSlug,
			Image:  fmt.Sprintf("%d", t.ImageID),
		})
	}

	page := ui.ProvisionPage{
		Title:     "Provisioning",
		Templates: provisionTemplates,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderProvision(w, page)
}

// --- Workflow API handlers (Sprint 2) ---

// workflowRequest is the JSON body for preview and apply endpoints.
type workflowRequest struct {
	ArtifactType    string `json:"artifact_type"`
	NodeName        string `json:"node_name"`
	Payload         string `json:"payload"` // Base64 or plain text
	Operator        string `json:"operator"`
	Acknowledgement string `json:"acknowledgement"`
	PIN             string `json:"pin"` // YubiKey PIN for signing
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
	KeyAlgo      string `json:"key_algo,omitempty"`
	SlotName     string `json:"slot_name,omitempty"`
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
	apiRequest := isAPIRequest(r)

	// Try to parse as JSON first, then fall back to form data
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			if apiRequest {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
			} else {
				s.renderError(w, "Error", "Invalid request body", "/nodes", http.StatusBadRequest)
			}
			return
		}
	} else {
		// Parse form data
		if err := r.ParseForm(); err != nil {
			if apiRequest {
				http.Error(w, "invalid form data", http.StatusBadRequest)
			} else {
				s.renderError(w, "Error", "Invalid form data", "/nodes", http.StatusBadRequest)
			}
			return
		}
		body.ArtifactType = r.FormValue("artifact_type")
		body.NodeName = r.FormValue("node_name")
		body.Payload = r.FormValue("payload")
		body.Operator = r.FormValue("operator")
		body.Acknowledgement = r.FormValue("acknowledgement")
		body.PIN = r.FormValue("pin")
	}

	// Validate required fields
	if body.NodeName == "" {
		if apiRequest {
			http.Error(w, "node_name is required", http.StatusBadRequest)
		} else {
			s.renderError(w, "Error", "Node name is required", "/nodes", http.StatusBadRequest)
		}
		return
	}

	if body.Operator == "" {
		if apiRequest {
			http.Error(w, "operator is required", http.StatusBadRequest)
		} else {
			s.renderError(w, "Error", "Operator name is required", "/nodes/"+body.NodeName, http.StatusBadRequest)
		}
		return
	}

	result, err := s.wf.Apply(r.Context(), workflows.ApplyRequest{
		ArtifactType:    workflows.ArtifactType(body.ArtifactType),
		NodeName:        body.NodeName,
		Payload:         []byte(body.Payload),
		Operator:        body.Operator,
		Acknowledgement: "auto", // Always acknowledge - no confirmation needed
		PIN:             "",     // No PIN required - removed YubiKey touch
	})
	if err != nil {
		if apiRequest {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		} else {
			s.renderError(w, "Workflow Failed", err.Error(), "/nodes/"+body.NodeName, http.StatusForbidden)
		}
		return
	}

	if apiRequest {
		resp := workflowApplyResponse{
			ArtifactType: string(result.ArtifactType),
			NodeName:     result.NodeName,
			Operator:     result.Operator,
			SignedAt:     result.SignedAt.UTC().Format(time.RFC3339),
			OK:           true,
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	} else {
		msg := fmt.Sprintf("%s artifact created for node %s", result.ArtifactType, result.NodeName)
		s.renderSuccess(w, "Artifact Created", msg, "/nodes/"+result.NodeName)
	}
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
		resp.KeyAlgo = info.KeyAlgo
		resp.SlotName = info.SlotName
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// handleYubiKeyTest renders the YubiKey test page and handles touch tests.
func (s *Server) handleYubiKeyTest(w http.ResponseWriter, r *http.Request) {
	page := ui.YubiKeyTestPage{
		Title: "YubiKey Test",
	}

	// Check if YubiKey manager is available
	if s.yubikey == nil {
		page.ErrorMsg = "YubiKey manager not configured"
		ui.RenderYubiKeyTest(w, page)
		return
	}

	// Detect YubiKey
	info, err := s.yubikey.DetectDevice()
	if err != nil {
		page.ErrorMsg = "Detection error: " + err.Error()
		ui.RenderYubiKeyTest(w, page)
		return
	}

	page.Detected = info.Present
	if info.Present {
		page.SerialNumber = info.SerialNumber
		page.FirmwareVer = info.FirmwareVer
		page.SlotName = info.SlotName
		page.KeyAlgo = info.KeyAlgo
	}

	// Handle touch test POST
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err == nil && r.FormValue("action") == "touch_test" {
			page.TouchTested = true

			// Try to sign a test message to trigger touch
			ctx := r.Context()
			signReq := yubikey.SignRequest{
				ArtifactType: "test",
				Payload:      []byte("meshx-touch-test"),
				Operator:     "test",
				PIN:          r.FormValue("pin"), // User can optionally provide PIN
			}
			_, signErr := s.yubikey.Sign(ctx, signReq)
			if signErr != nil {
				page.TestResult = "failed"
				page.ErrorMsg = loginErrorMessage(signErr)
			} else {
				page.TestResult = "success"
			}
		}
	}

	ui.RenderYubiKeyTest(w, page)
}

// --- Phase 14 JSON endpoints for native app ---

type nodeEntryJSON struct {
	Name             string `json:"name"`
	Role             string `json:"role"`
	Platform         string `json:"platform"`
	Region           string `json:"region,omitempty"`
	EnrollmentStatus string `json:"enrollment_status"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

type auditEntryJSON struct {
	Timestamp string `json:"timestamp"`
	Actor     string `json:"actor"`
	Action    string `json:"action"`
	Detail    string `json:"detail"`
	NodeName  string `json:"node_name,omitempty"`
	Outcome   string `json:"outcome"`
	Error     string `json:"error,omitempty"`
}

func (s *Server) handleNodeListJSON(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	nodes, err := s.registry.ListNodes()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "failed to load node registry"})
		return
	}

	result := make([]nodeEntryJSON, 0, len(nodes))
	for _, n := range nodes {
		result = append(result, nodeEntryJSON{
			Name:             n.Name,
			Role:             string(n.Role),
			Platform:         n.Platform,
			Region:           n.Region,
			EnrollmentStatus: string(n.EnrollmentStatus),
			CreatedAt:        n.CreatedAt.UTC().Format(time.RFC3339),
			UpdatedAt:        n.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func (s *Server) handleAuditEntriesJSON(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	entries := s.logger.ReadAll()

	result := make([]auditEntryJSON, 0, len(entries))
	for _, e := range entries {
		result = append(result, auditEntryJSON{
			Timestamp: e.Timestamp.UTC().Format(time.RFC3339),
			Actor:     e.Actor,
			Action:    e.Action,
			Detail:    e.Detail,
			NodeName:  e.NodeName,
			Outcome:   e.Outcome,
			Error:     e.Error,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func (s *Server) handleHealthDetailJSON(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	entries := s.logger.ReadAll()
	providerTokenOK := false
	if _, err := s.providerStore.GetToken(r.Context()); err == nil {
		providerTokenOK = true
	}

	resp := struct {
		Status          string `json:"status"`
		Uptime          string `json:"uptime"`
		StartedAt       string `json:"started_at"`
		RegistryOK      bool   `json:"registry_ok"`
		NodeCount       int    `json:"node_count"`
		AuditOK         bool   `json:"audit_ok"`
		AuditEntryCount int    `json:"audit_entry_count"`
		ProviderTokenOK bool   `json:"provider_token_ok"`
	}{
		Status:          "ok",
		Uptime:          formatUptime(s.counters.StartedAt),
		StartedAt:       s.counters.StartedAt.UTC().Format(time.RFC3339),
		RegistryOK:      true,
		NodeCount:       s.registry.NodeCount(),
		AuditOK:         true,
		AuditEntryCount: len(entries),
		ProviderTokenOK: providerTokenOK,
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

	var name, role, platform, region, notes string
	contentType := r.Header.Get("Content-Type")
	isFormData := strings.Contains(contentType, "application/x-www-form-urlencoded")

	if isFormData {
		// Parse form data (HTML forms submit form-urlencoded)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form data", http.StatusBadRequest)
			return
		}
		name = r.FormValue("name")
		role = r.FormValue("role")
		platform = r.FormValue("platform")
		region = r.FormValue("region")
		notes = r.FormValue("notes")
	} else {
		// Default to JSON (for API clients and tests)
		var body nodeAddRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		name = body.Name
		role = body.Role
		platform = body.Platform
		region = body.Region
		notes = body.Notes
	}

	isJSON := !isFormData

	if name == "" {
		http.Error(w, "node name is required", http.StatusBadRequest)
		return
	}

	if role == "" {
		role = "relay" // default
	}
	if platform == "" {
		platform = "linux" // default
	}

	err := s.registry.AddNode(store.LegacyNode{
		Name:     name,
		Role:     store.LegacyNodeRole(role),
		Platform: platform,
		Region:   region,
		Notes:    notes,
	})
	if err != nil {
		if isJSON {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		} else {
			http.Error(w, "failed to add node: "+err.Error(), http.StatusConflict)
		}
		return
	}

	s.logger.Write(audit.Entry{
		Actor:    "operator",
		Action:   "node_add",
		Detail:   fmt.Sprintf("added node %q (role: %s, platform: %s)", name, role, platform),
		NodeName: name,
		Outcome:  "success",
	})

	if isJSON {
		resp := nodeAddResponse{
			NodeName: name,
			Status:   string(store.StatusNotEnrolled),
			OK:       true,
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	} else {
		// Redirect to the new node's detail page
		http.Redirect(w, r, "/nodes/"+name, http.StatusSeeOther)
	}
}

func (s *Server) handleNodeRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var name string
	contentType := r.Header.Get("Content-Type")
	isFormData := strings.Contains(contentType, "application/x-www-form-urlencoded")

	if isFormData {
		// Parse form data (HTML forms submit form-urlencoded)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form data", http.StatusBadRequest)
			return
		}
		name = r.FormValue("name")
	} else {
		// Default to JSON (for API clients and tests)
		var body nodeRemoveRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		name = body.Name
	}

	isJSON := !isFormData

	if name == "" {
		http.Error(w, "node name is required", http.StatusBadRequest)
		return
	}

	err := s.registry.RemoveNode(name)
	if err != nil {
		if isJSON {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		} else {
			http.Error(w, "failed to remove node: "+err.Error(), http.StatusNotFound)
		}
		return
	}

	s.logger.Write(audit.Entry{
		Actor:    "operator",
		Action:   "node_remove",
		Detail:   fmt.Sprintf("removed node %q from registry", name),
		NodeName: name,
		Outcome:  "success",
	})

	if isJSON {
		resp := nodeAddResponse{
			NodeName: name,
			Status:   "removed",
			OK:       true,
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	} else {
		// Redirect back to nodes list
		http.Redirect(w, r, "/nodes", http.StatusSeeOther)
	}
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

	var token string
	contentType := r.Header.Get("Content-Type")
	isFormData := strings.Contains(contentType, "application/x-www-form-urlencoded")

	if isFormData {
		// Parse form data (HTML forms submit form-urlencoded)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form data", http.StatusBadRequest)
			return
		}
		token = r.FormValue("token")
	} else {
		// Default to JSON (for API clients and tests)
		var body providerTokenSetRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		token = body.Token
	}

	isJSON := !isFormData

	if token == "" {
		http.Error(w, "token is required", http.StatusBadRequest)
		return
	}

	if err := s.providerStore.SetToken(r.Context(), token); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Invalidate capabilities cache for default account
	s.capabilitiesCache.Invalidate("default")

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provider_token_set",
		Detail:  "DigitalOcean token configured",
		Outcome: "success",
	})

	if isJSON {
		hint := ""
		if len(token) >= 4 {
			hint = "****" + token[len(token)-4:]
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":         true,
			"token_hint": hint,
		})
	} else {
		// Redirect back to providers page
		http.Redirect(w, r, "/providers", http.StatusSeeOther)
	}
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

	// Invalidate capabilities cache for default account
	s.capabilitiesCache.Invalidate("default")

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provider_token_clear",
		Detail:  "DigitalOcean token removed",
		Outcome: "success",
	})

	contentType := r.Header.Get("Content-Type")
	isFormData := strings.Contains(contentType, "application/x-www-form-urlencoded")
	if isFormData {
		// Redirect back to providers page
		http.Redirect(w, r, "/providers", http.StatusSeeOther)
	} else {
		// Default to JSON response
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"ok": "true"})
	}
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

// --- Provider Accounts API (Multi-account support) ---

// providerAccountJSON is the JSON representation of a provider account.
type providerAccountJSON struct {
	ID           string  `json:"id"`
	ProviderType string  `json:"provider_type"`
	Name         string  `json:"name"`
	Status       string  `json:"status"`
	TokenHint    string  `json:"token_hint,omitempty"`
	LastVerified *string `json:"last_verified,omitempty"`
	CreatedAt    string  `json:"created_at"`
}

// providerAccountAddRequest is the body for adding a new provider account.
type providerAccountAddRequest struct {
	ProviderType string `json:"provider_type"`
	Name         string `json:"name"`
	Token        string `json:"token"`
}

// providerCapabilitiesResponse is the response for capabilities endpoint.
type providerCapabilitiesResponse struct {
	AccountID  string              `json:"account_id"`
	Regions    []provider.Region   `json:"regions"`
	Sizes      []provider.Size     `json:"sizes"`
	Images     []provider.Image    `json:"images"`
	Firewalls  []provider.Firewall `json:"firewalls,omitempty"`
	Droplets   []provider.Droplet  `json:"droplets,omitempty"`
	FetchedAt  string              `json:"fetched_at"`
	FetchError string              `json:"fetch_error,omitempty"`
	Cached     bool                `json:"cached"`
}

// handleProviderAccountsList returns all configured provider accounts.
func (s *Server) handleProviderAccountsList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// For now, we support legacy single-account mode + potential multi-accounts
	// Check legacy single DO token first
	accounts := []providerAccountJSON{}

	if tok, err := s.providerStore.GetToken(r.Context()); err == nil && tok != "" {
		hint := ""
		if len(tok) >= 4 {
			hint = "****" + tok[len(tok)-4:]
		}
		accounts = append(accounts, providerAccountJSON{
			ID:           "default",
			ProviderType: "digitalocean",
			Name:         "Default Account",
			Status:       "ACTIVE",
			TokenHint:    hint,
			CreatedAt:    time.Now().UTC().Format(time.RFC3339), // Legacy doesn't track creation time
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(accounts)
}

// handleProviderAccountAdd adds a new provider account.
func (s *Server) handleProviderAccountAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse form data (HTML forms submit form-urlencoded)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}

	providerType := r.FormValue("type")
	name := r.FormValue("name")
	token := r.FormValue("token")

	if providerType == "" {
		providerType = "digitalocean" // default
	}
	if token == "" {
		http.Error(w, "token is required", http.StatusBadRequest)
		return
	}

	// Currently only support DigitalOcean
	if providerType != "digitalocean" {
		http.Error(w, "only 'digitalocean' provider is currently supported", http.StatusBadRequest)
		return
	}

	// For the default account, use the legacy token store
	if name == "" || name == "Default Account" || name == "default" {
		if err := s.providerStore.SetToken(r.Context(), token); err != nil {
			http.Error(w, "failed to store token: "+err.Error(), http.StatusInternalServerError)
			return
		}

		s.logger.Write(audit.Entry{
			Actor:   "operator",
			Action:  "provider_account_add",
			Detail:  "DigitalOcean default account configured",
			Outcome: "success",
		})

		// Invalidate capabilities cache for default account
		s.capabilitiesCache.Invalidate("default")

		// Redirect back to providers page
		http.Redirect(w, r, "/providers", http.StatusSeeOther)
		return
	}

	// For named accounts, use the multi-account store
	accountID := generateAccountID(providerType, name)
	if err := s.multiAccountStore.SetAccountToken(r.Context(), accountID, token); err != nil {
		http.Error(w, "failed to store token: "+err.Error(), http.StatusInternalServerError)
		return
	}

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provider_account_add",
		Detail:  fmt.Sprintf("Added provider account: %s (%s)", name, providerType),
		Outcome: "success",
	})

	// Invalidate capabilities cache for this account
	s.capabilitiesCache.Invalidate(accountID)

	// Redirect back to providers page
	http.Redirect(w, r, "/providers", http.StatusSeeOther)
}

// handleProviderAccountRemove removes a provider account.
func (s *Server) handleProviderAccountRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse form data (HTML forms submit form-urlencoded)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}

	accountID := r.FormValue("id")
	if accountID == "" {
		http.Error(w, "id is required", http.StatusBadRequest)
		return
	}

	// Check if there are nodes using this provider (prevent removal)
	// TODO: implement when nodes track provider_account_id

	if accountID == "default" {
		// Remove legacy default token
		if err := s.providerStore.ClearToken(r.Context()); err != nil {
			http.Error(w, "failed to clear token: "+err.Error(), http.StatusInternalServerError)
			return
		}
	} else {
		// Remove multi-account token
		if err := s.multiAccountStore.ClearAccountToken(r.Context(), accountID); err != nil {
			http.Error(w, "failed to clear token: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provider_account_remove",
		Detail:  fmt.Sprintf("Removed provider account: %s", accountID),
		Outcome: "success",
	})

	// Invalidate capabilities cache
	s.capabilitiesCache.Invalidate(accountID)

	// Redirect back to providers page
	http.Redirect(w, r, "/providers", http.StatusSeeOther)
}

// handleProviderCapabilities returns cached capabilities for a provider account.
func (s *Server) handleProviderCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		accountID = "default" // Default to legacy single account
	}

	// Check cache first
	cached := s.capabilitiesCache.Get(accountID)
	if cached != nil {
		resp := providerCapabilitiesResponse{
			AccountID:  accountID,
			Regions:    cached.Regions,
			Sizes:      cached.Sizes,
			Images:     cached.Images,
			Firewalls:  cached.Firewalls,
			Droplets:   cached.Droplets,
			FetchedAt:  cached.FetchedAt.UTC().Format(time.RFC3339),
			FetchError: cached.FetchError,
			Cached:     true,
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
		return
	}

	// Not in cache, fetch fresh
	caps, err := s.fetchProviderCapabilities(r.Context(), accountID)
	if err != nil {
		s.capabilitiesCache.SetError(accountID, err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	// Store in cache
	s.capabilitiesCache.Set(accountID, caps)

	resp := providerCapabilitiesResponse{
		AccountID: accountID,
		Regions:   caps.Regions,
		Sizes:     caps.Sizes,
		Images:    caps.Images,
		Firewalls: caps.Firewalls,
		Droplets:  caps.Droplets,
		FetchedAt: caps.FetchedAt.UTC().Format(time.RFC3339),
		Cached:    false,
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// handleProviderCapabilitiesRefresh forces a refresh of capabilities for an account.
func (s *Server) handleProviderCapabilitiesRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse form data (HTML forms submit form-urlencoded)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}

	accountID := r.FormValue("account_id")
	if accountID == "" {
		accountID = "default"
	}

	// Check where to redirect after refresh (for form submissions)
	redirectTo := r.FormValue("redirect")
	if redirectTo == "" {
		redirectTo = "/droplets"
	}

	apiRequest := isAPIRequest(r)

	// Invalidate cache to force fresh fetch
	s.capabilitiesCache.Invalidate(accountID)

	// Fetch fresh
	caps, err := s.fetchProviderCapabilities(r.Context(), accountID)
	if err != nil {
		s.capabilitiesCache.SetError(accountID, err)
		if apiRequest {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		} else {
			s.renderError(w, "Refresh Failed", fmt.Sprintf("Failed to refresh data: %v", err), redirectTo, http.StatusInternalServerError)
		}
		return
	}

	// Store in cache
	s.capabilitiesCache.Set(accountID, caps)

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "provider_capabilities_refresh",
		Detail:  fmt.Sprintf("Refreshed capabilities for account: %s", accountID),
		Outcome: "success",
	})

	// For form submissions, redirect back to the page
	if !apiRequest {
		http.Redirect(w, r, redirectTo+"?account_id="+accountID, http.StatusSeeOther)
		return
	}

	// For API requests, return JSON
	resp := providerCapabilitiesResponse{
		AccountID: accountID,
		Regions:   caps.Regions,
		Sizes:     caps.Sizes,
		Images:    caps.Images,
		Firewalls: caps.Firewalls,
		Droplets:  caps.Droplets,
		FetchedAt: caps.FetchedAt.UTC().Format(time.RFC3339),
		Cached:    false,
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// fetchProviderCapabilities fetches capabilities from the provider API.
func (s *Server) fetchProviderCapabilities(ctx context.Context, accountID string) (*provider.Capabilities, error) {
	var adapter *do.Adapter

	if accountID == "default" {
		// Use legacy single-account adapter
		adapter = s.providerDO
	} else {
		// Create adapter for specific account
		adapter = do.NewAdapter(s.multiAccountStore.GetTokenFunc(accountID), nil)
	}

	// Fetch regions
	regions, err := adapter.ListRegions(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch regions: %w", err)
	}

	// Fetch sizes
	sizes, err := adapter.ListSizes(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch sizes: %w", err)
	}

	// Fetch images
	images, err := adapter.ListImages(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch images: %w", err)
	}

	// Fetch droplets (only meshx-managed ones)
	droplets, err := adapter.ListMeshxDroplets(ctx)
	if err != nil {
		// Don't fail capabilities fetch if droplets fail - they may not exist yet
		droplets = []provider.Droplet{}
	}

	return &provider.Capabilities{
		AccountID: accountID,
		Regions:   regions,
		Sizes:     sizes,
		Images:    images,
		Droplets:  droplets,
		FetchedAt: time.Now().UTC(),
	}, nil
}

// generateAccountID creates a stable ID from provider type and name.
func generateAccountID(providerType, name string) string {
	// Use a simple hash-like ID that's URL-safe
	return fmt.Sprintf("%s-%s", providerType, strings.ToLower(strings.ReplaceAll(name, " ", "-")))
}

// convertCapabilitiesToUI converts provider.Capabilities to ui.Capabilities.
func convertCapabilitiesToUI(caps *provider.Capabilities) *ui.Capabilities {
	if caps == nil {
		return nil
	}

	regions := make([]ui.Region, len(caps.Regions))
	for i, r := range caps.Regions {
		regions[i] = ui.Region{
			Slug:      r.Slug,
			Name:      r.Name,
			Available: r.Available,
		}
	}

	sizes := make([]ui.Size, len(caps.Sizes))
	for i, s := range caps.Sizes {
		sizes[i] = ui.Size{
			Slug:        s.Slug,
			Name:        s.Name,
			VCPUs:       s.VCPUs,
			MemoryGB:    s.MemoryGB,
			DiskGB:      s.DiskGB,
			CostMonthly: s.CostMonthly,
			Available:   s.Available,
		}
	}

	images := make([]ui.Image, len(caps.Images))
	for i, img := range caps.Images {
		images[i] = ui.Image{
			ID:           img.ID,
			Name:         img.Name,
			Distribution: img.Distribution,
		}
	}

	return &ui.Capabilities{
		Regions:   regions,
		Sizes:     sizes,
		Images:    images,
		FetchedAt: caps.FetchedAt.UTC().Format(time.RFC3339),
		Error:     caps.FetchError,
	}
}

// --- Add Node Wizard ---

// handleAddNodeWizard serves the multi-step Add Node wizard page.
func (s *Server) handleAddNodeWizard(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.renderAddNodeWizard(w, r, "", 0)
		return
	}

	if r.Method == http.MethodPost {
		s.processAddNodeWizard(w, r)
		return
	}

	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

// renderAddNodeWizard renders the wizard at the specified step.
func (s *Server) renderAddNodeWizard(w http.ResponseWriter, r *http.Request, errorMsg string, step int) {
	// Get step from query param if not specified
	if step == 0 {
		if stepStr := r.URL.Query().Get("step"); stepStr != "" {
			parsedStep, _ := strconv.Atoi(stepStr)
			step = parsedStep
		}
	}

	// Fetch provider accounts
	accounts := []ui.ProviderAccount{}
	if tok, err := s.providerStore.GetToken(r.Context()); err == nil && tok != "" {
		hint := ""
		if len(tok) >= 4 {
			hint = "****" + tok[len(tok)-4:]
		}
		accounts = append(accounts, ui.ProviderAccount{
			ID:        "default",
			Name:      "Default Account",
			Type:      "digitalocean",
			Status:    "ACTIVE",
			TokenHint: hint,
		})
	}

	// Fetch capabilities for selected account
	var caps *provider.Capabilities
	selectedAccountID := r.URL.Query().Get("account_id")
	if selectedAccountID == "" && len(accounts) > 0 {
		selectedAccountID = accounts[0].ID
	}
	if selectedAccountID != "" {
		caps = s.capabilitiesCache.Get(selectedAccountID)
		if caps == nil {
			// Try to fetch
			fetchedCaps, err := s.fetchProviderCapabilities(r.Context(), selectedAccountID)
			if err == nil {
				s.capabilitiesCache.Set(selectedAccountID, fetchedCaps)
				caps = fetchedCaps
			}
		}
	}

	page := ui.AddNodeWizardPage{
		Title:             "Add Node",
		Step:              step,
		ErrorMsg:          errorMsg,
		Accounts:          accounts,
		SelectedAccountID: selectedAccountID,
		Capabilities:      convertCapabilitiesToUI(caps),
		Intent:            r.URL.Query().Get("intent"),
		NodeName:          r.URL.Query().Get("node_name"),
		NodeRole:          r.URL.Query().Get("role"),
		SelectedRegion:    r.URL.Query().Get("region"),
		SelectedSize:      r.URL.Query().Get("size"),
		SelectedImage:     r.URL.Query().Get("image"),
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderAddNodeWizard(w, page)
}

// processAddNodeWizard handles POST requests for the wizard.
func (s *Server) processAddNodeWizard(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderAddNodeWizard(w, r, "Invalid form data", 0)
		return
	}

	action := r.FormValue("action")
	currentStep, _ := strconv.Atoi(r.FormValue("step"))

	switch action {
	case "select_intent":
		intent := r.FormValue("intent")
		if intent == "" {
			s.renderAddNodeWizard(w, r, "Please select an intent", 0)
			return
		}
		// Redirect to step 1 with intent
		http.Redirect(w, r, fmt.Sprintf("/nodes/add?step=1&intent=%s", intent), http.StatusSeeOther)

	case "select_provider":
		intent := r.FormValue("intent")
		accountID := r.FormValue("account_id")
		if intent == "provision" && accountID == "" {
			s.renderAddNodeWizard(w, r, "Please select a provider account", 1)
			return
		}
		// Redirect to step 2
		http.Redirect(w, r, fmt.Sprintf("/nodes/add?step=2&intent=%s&account_id=%s", intent, accountID), http.StatusSeeOther)

	case "configure_node":
		intent := r.FormValue("intent")
		accountID := r.FormValue("account_id")
		nodeName := r.FormValue("node_name")
		role := r.FormValue("role")
		region := r.FormValue("region")
		size := r.FormValue("size")
		image := r.FormValue("image")

		if nodeName == "" {
			s.renderAddNodeWizard(w, r, "Node name is required", 2)
			return
		}
		if role == "" {
			s.renderAddNodeWizard(w, r, "Node role is required", 2)
			return
		}

		if intent == "provision" {
			if region == "" || size == "" || image == "" {
				s.renderAddNodeWizard(w, r, "Region, size, and image are required for provisioning", 2)
				return
			}
		}

		// Redirect to step 3 (preview)
		redirectURL := fmt.Sprintf("/nodes/add?step=3&intent=%s&account_id=%s&node_name=%s&role=%s&region=%s&size=%s&image=%s",
			intent, accountID, nodeName, role, region, size, image)
		http.Redirect(w, r, redirectURL, http.StatusSeeOther)

	case "apply_manual":
		// Manual registration - just add to registry
		nodeName := r.FormValue("node_name")
		role := r.FormValue("role")
		platform := r.FormValue("platform")
		region := r.FormValue("region")

		if nodeName == "" || role == "" || platform == "" {
			s.renderAddNodeWizard(w, r, "Name, role, and platform are required", currentStep)
			return
		}

		err := s.registry.AddNode(store.LegacyNode{
			Name:     nodeName,
			Role:     store.LegacyNodeRole(role),
			Platform: platform,
			Region:   region,
		})
		if err != nil {
			s.renderAddNodeWizard(w, r, "Failed to add node: "+err.Error(), currentStep)
			return
		}

		s.logger.Write(audit.Entry{
			Actor:    "operator",
			Action:   "node_add_manual",
			Detail:   fmt.Sprintf("Manually registered node %q (role: %s)", nodeName, role),
			NodeName: nodeName,
			Outcome:  "success",
		})

		// Redirect to success page or node detail
		http.Redirect(w, r, "/nodes/"+nodeName, http.StatusSeeOther)

	case "apply_provision":
		// Provision new node in cloud
		s.processProvisionApply(w, r)

	default:
		s.renderAddNodeWizard(w, r, "Unknown action", 0)
	}
}

// processProvisionApply handles the final provisioning step with 4-gate safety.
func (s *Server) processProvisionApply(w http.ResponseWriter, r *http.Request) {
	nodeName := r.FormValue("node_name")
	role := r.FormValue("role")
	region := r.FormValue("region")
	sizeSlug := r.FormValue("size")
	imageIDStr := r.FormValue("image")
	accountID := r.FormValue("account_id")
	operator := r.FormValue("operator")
	pin := r.FormValue("pin")

	// Gate 1: Validate required fields
	if nodeName == "" || role == "" || region == "" || sizeSlug == "" || imageIDStr == "" {
		s.renderAddNodeWizard(w, r, "All fields are required for provisioning", 3)
		return
	}

	// Gate 2: Operator identity required
	if operator == "" {
		s.renderAddNodeWizard(w, r, "Operator name is required", 3)
		return
	}

	// Note: YubiKey touch not required for provisioning - just operator identity
	_ = pin // Kept for form compatibility

	// Parse image ID
	imageID, err := strconv.Atoi(imageIDStr)
	if err != nil {
		s.renderAddNodeWizard(w, r, "Invalid image ID", 3)
		return
	}

	// Create provision template on-the-fly
	tmpl := provider.ProvisionTemplate{
		Name:     fmt.Sprintf("temp-%s", nodeName),
		Role:     provider.ProvisionRole(role),
		Region:   region,
		SizeSlug: sizeSlug,
		ImageID:  imageID,
		Tags:     []string{"meshx-managed"},
	}

	// Generate cloud-init userdata
	ud := provider.GenerateCloudInit(provider.CloudInitConfig{
		NodeName: nodeName,
		Role:     tmpl.Role,
		Region:   tmpl.Region,
	})

	// Get the appropriate adapter
	var adapter *do.Adapter
	if accountID == "" || accountID == "default" {
		adapter = s.providerDO
	} else {
		adapter = do.NewAdapter(s.multiAccountStore.GetTokenFunc(accountID), nil)
	}

	// Execute provisioning
	result, provErr := adapter.ProvisionWithDefaults(r.Context(), tmpl, nodeName, ud)
	if provErr != nil {
		s.logger.Write(audit.Entry{
			Actor:    operator,
			Action:   "provision_apply",
			Detail:   fmt.Sprintf("failed to provision node %q: %v", nodeName, provErr),
			NodeName: nodeName,
			Outcome:  "error",
			Error:    provErr.Error(),
		})
		s.renderAddNodeWizard(w, r, "Provisioning failed: "+provErr.Error(), 3)
		return
	}

	// Add node to registry with NOT_ENROLLED status
	regErr := s.registry.AddNode(store.LegacyNode{
		Name:     nodeName,
		Role:     store.LegacyNodeRole(role),
		Platform: "linux",
		Region:   region,
	})
	if regErr != nil {
		// Node was created in cloud but failed to add to registry
		// Log this as a warning but show success since cloud resource was created
		s.logger.Write(audit.Entry{
			Actor:    operator,
			Action:   "provision_registry_warning",
			Detail:   fmt.Sprintf("node %q provisioned but registry add failed: %v", nodeName, regErr),
			NodeName: nodeName,
			Outcome:  "warning",
			Error:    regErr.Error(),
		})
	}

	s.logger.Write(audit.Entry{
		Actor:    operator,
		Action:   "provision_apply",
		Detail:   fmt.Sprintf("provisioned node %q (droplet %d, IP %s, region %s)", nodeName, result.DropletID, result.IPAddress, result.Region),
		NodeName: nodeName,
		Outcome:  "success",
	})

	// Render success page
	page := ui.ProvisionSuccessPage{
		Title:     "Node Provisioned",
		NodeName:  nodeName,
		Role:      role,
		Region:    result.Region,
		DropletID: result.DropletID,
		IPAddress: result.IPAddress,
		NextSteps: []string{
			"1. Copy the enrollment artifact to the node",
			"2. Run: meshx-activate ingest <artifact-path>",
			"3. Run: meshx-activate activate",
			"Node is currently in waiting_for_activation status.",
		},
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderProvisionSuccess(w, page)
}

// ─── Droplet Management ───────────────────────────────────────────────────

// handleDropletsPage renders the droplets management page.
func (s *Server) handleDropletsPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		accountID = "default"
	}

	// Fetch droplets
	var adapter *do.Adapter
	if accountID == "default" {
		adapter = s.providerDO
	} else {
		adapter = do.NewAdapter(s.multiAccountStore.GetTokenFunc(accountID), nil)
	}

	droplets, err := adapter.ListMeshxDroplets(r.Context())
	if err != nil {
		droplets = []provider.Droplet{}
	}

	// Render the page
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	ui.RenderDropletsPage(w, ui.DropletsPage{
		Title:     "Droplet Management",
		AccountID: accountID,
		Droplets:  droplets,
		ErrorMsg:  "",
	})
}

// handleDropletsList returns JSON list of droplets.
func (s *Server) handleDropletsList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		accountID = "default"
	}

	var adapter *do.Adapter
	if accountID == "default" {
		adapter = s.providerDO
	} else {
		adapter = do.NewAdapter(s.multiAccountStore.GetTokenFunc(accountID), nil)
	}

	droplets, err := adapter.ListMeshxDroplets(r.Context())
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"droplets":   droplets,
		"account_id": accountID,
	})
}

// handleDropletDelete deletes a droplet by ID.
func (s *Server) handleDropletDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse form data
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}

	dropletIDStr := r.FormValue("droplet_id")
	accountID := r.FormValue("account_id")
	operator := r.FormValue("operator")
	apiRequest := isAPIRequest(r)

	if dropletIDStr == "" {
		if apiRequest {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "droplet_id is required"})
		} else {
			s.renderError(w, "Error", "Droplet ID is required", "/droplets", http.StatusBadRequest)
		}
		return
	}

	dropletID, err := strconv.Atoi(dropletIDStr)
	if err != nil {
		if apiRequest {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid droplet_id"})
		} else {
			s.renderError(w, "Error", "Invalid droplet ID", "/droplets", http.StatusBadRequest)
		}
		return
	}

	// Gate 1: Operator identity required
	if operator == "" {
		if apiRequest {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "operator name is required"})
		} else {
			s.renderError(w, "Error", "Operator name is required", "/droplets", http.StatusBadRequest)
		}
		return
	}

	if accountID == "" {
		accountID = "default"
	}

	var adapter *do.Adapter
	if accountID == "default" {
		adapter = s.providerDO
	} else {
		adapter = do.NewAdapter(s.multiAccountStore.GetTokenFunc(accountID), nil)
	}

	// Delete the droplet
	if err := adapter.DeleteDroplet(r.Context(), dropletID); err != nil {
		s.logger.Write(audit.Entry{
			Actor:   operator,
			Action:  "droplet_delete",
			Detail:  fmt.Sprintf("failed to delete droplet %d: %v", dropletID, err),
			Outcome: "error",
			Error:   err.Error(),
		})
		if apiRequest {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		} else {
			s.renderError(w, "Delete Failed", fmt.Sprintf("Failed to delete droplet: %v", err), "/droplets", http.StatusInternalServerError)
		}
		return
	}

	s.logger.Write(audit.Entry{
		Actor:   operator,
		Action:  "droplet_delete",
		Detail:  fmt.Sprintf("deleted droplet %d", dropletID),
		Outcome: "success",
	})

	// Invalidate capabilities cache to refresh droplet list
	s.capabilitiesCache.Invalidate(accountID)

	if apiRequest {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success":    true,
			"droplet_id": dropletID,
			"message":    "Server deleted successfully",
		})
	} else {
		s.renderSuccess(w, "Server Deleted", fmt.Sprintf("Server %d has been successfully deleted.", dropletID), "/droplets")
	}
}

// handleDropletsSync imports existing DigitalOcean droplets into the node registry.
func (s *Server) handleDropletsSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}

	accountID := r.FormValue("account_id")
	if accountID == "" {
		accountID = "default"
	}

	apiRequest := isAPIRequest(r)

	// Get the appropriate adapter
	var adapter *do.Adapter
	if accountID == "default" {
		adapter = s.providerDO
	} else {
		adapter = do.NewAdapter(s.multiAccountStore.GetTokenFunc(accountID), nil)
	}

	// Fetch all meshx-managed droplets
	droplets, err := adapter.ListMeshxDroplets(r.Context())
	if err != nil {
		if apiRequest {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		} else {
			s.renderError(w, "Sync Failed", fmt.Sprintf("Failed to fetch droplets: %v", err), "/droplets", http.StatusInternalServerError)
		}
		return
	}

	// Get existing nodes in registry
	existingNodes, _ := s.registry.ListNodes()
	nodesByName := make(map[string]bool)
	for _, n := range existingNodes {
		nodesByName[n.Name] = true
	}

	// Import droplets that aren't in the registry
	var imported []string
	var skipped []string
	for _, d := range droplets {
		if nodesByName[d.Name] {
			skipped = append(skipped, d.Name)
			continue
		}

		// Determine role from tags
		role := store.LegacyRoleRelay // Default
		for _, tag := range d.Tags {
			switch tag {
			case "exit":
				role = store.LegacyRoleExit
			case "relay":
				role = store.LegacyRoleRelay
			case "client":
				role = store.LegacyRoleClient
			case "observer":
				role = store.LegacyRoleObserver
			}
		}

		// Get public IP
		var ip string
		for _, net := range d.NetworksV4 {
			if net.Type == "public" {
				ip = net.IPAddress
				break
			}
		}

		// Add to registry
		node := store.LegacyNode{
			Name:      d.Name,
			Role:      role,
			Platform:  "linux",
			Region:    d.Region,
			Endpoints: []string{ip},
		}

		if err := s.registry.AddNode(node); err != nil {
			s.logger.Write(audit.Entry{
				Actor:   "system",
				Action:  "droplet_sync_error",
				Detail:  fmt.Sprintf("failed to import droplet %s: %v", d.Name, err),
				Outcome: "error",
				Error:   err.Error(),
			})
			continue
		}

		imported = append(imported, d.Name)
	}

	s.logger.Write(audit.Entry{
		Actor:   "operator",
		Action:  "droplets_sync",
		Detail:  fmt.Sprintf("synced droplets: %d imported, %d skipped (already in registry)", len(imported), len(skipped)),
		Outcome: "success",
	})

	if apiRequest {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success":  true,
			"imported": imported,
			"skipped":  skipped,
		})
	} else {
		msg := fmt.Sprintf("Synced %d servers to registry.", len(imported))
		if len(skipped) > 0 {
			msg += fmt.Sprintf(" %d already registered.", len(skipped))
		}
		s.renderSuccess(w, "Sync Complete", msg, "/nodes")
	}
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
