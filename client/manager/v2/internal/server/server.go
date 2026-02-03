// Package server provides the HTTP server for the MESHX Manager.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/admin"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/cleanup"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/config"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/enrollment"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/naming"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/network"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/provider"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/region"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/version"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/yubikey"
	"github.com/iRavenIO/MESHX/client/manager/v2/web"
)

// Server is the main HTTP server for the MESHX Manager.
type Server struct {
	config     config.Config
	httpServer *http.Server
	router     *Router

	// Database
	db *store.DB

	// Stores
	nodes          *store.NodeStore
	groups         *store.GroupStore
	audit          *store.AuditStore
	sessions       *store.SessionStore
	tokens         *store.APITokenStore
	settings       *store.SettingsStore
	providers      *store.ProviderAccountStore
	artifacts      *store.ArtifactStore
	credentials    *store.CredentialStore
	appliedConfigs *store.AppliedConfigStore

	// Provider registry
	providerRegistry *provider.Registry

	// Auth
	authenticator *auth.Authenticator
	authMW        *auth.Middleware

	// YubiKey
	pivAuth *yubikey.PIVAuth

	// Naming and Enrollment
	namingAllocator     *naming.Allocator
	enrollmentGenerator *enrollment.Generator

	// Cleanup
	cleanupScanner *cleanup.Scanner

	// SSH
	sshClient *ssh.Client

	// Templates
	templates *web.Templates

	// Admin service (lazily initialized)
	adminService *admin.Service

	// Binary artifact store
	binaryStore *BinaryStore

	// Network observability and WebSocket
	networkObs *network.ObservabilityService
	wsHub      *WSHub
	stopCh     chan struct{}

	// Activation manager for auto-activation flow
	activationManager *ActivationManager

	// Observability cache for pulled node data
	obsCache *ObservabilityCache

	// Background health poller for automatic node status updates
	healthPoller *NodeHealthPoller

	// Binary update manager for tracking update progress
	updateManager *BinaryUpdateManager
}

// New creates a new Server instance.
func New(cfg config.Config) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	if err := cfg.EnsureDataDir(); err != nil {
		return nil, fmt.Errorf("failed to ensure data dir: %w", err)
	}

	// Open database
	db, err := store.Open(cfg.DatabasePath())
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Initialize stores
	nodes := store.NewNodeStore(db)
	groups := store.NewGroupStore(db)
	auditStore := store.NewAuditStore(db)
	sessions := store.NewSessionStore(db)
	tokens := store.NewAPITokenStore(db)
	settingsStore := store.NewSettingsStore(db)
	providerAccounts := store.NewProviderAccountStore(db)
	artifacts := store.NewArtifactStore(db)
	appliedConfigs := store.NewAppliedConfigStore(db)

	// Initialize credential store
	credentials, err := store.NewCredentialStore(cfg.DataDir)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to create credential store: %w", err)
	}

	// Initialize provider registry
	providerRegistry := provider.NewRegistry()

	// Get settings for auth
	appSettings, _ := settingsStore.GetAppSettings()

	// Initialize authenticator
	authenticator := auth.NewAuthenticator(
		sessions,
		tokens,
		auditStore,
		appSettings.MaxLoginAttempts,
		time.Duration(appSettings.LockoutDurationMins)*time.Minute,
	)

	// Disable YubiKey if configured (for testing only)
	if cfg.DisableYubiKey {
		log.Println("WARNING: YubiKey authentication disabled - for testing only!")
		authenticator.YubiKeyEnabled = false
	}

	// Initialize auth middleware
	authMW := auth.NewMiddleware(authenticator)

	// Initialize templates
	templates, err := web.NewTemplates()
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to load templates: %w", err)
	}

	// Initialize YubiKey PIV auth
	pivAuth := yubikey.NewPIVAuth()

	// Initialize naming allocator
	namingAlloc := naming.NewAllocator(nodes)

	// Initialize enrollment generator
	enrollGen := enrollment.NewGenerator(artifacts, nodes, auditStore, pivAuth)

	// Initialize admin key store and admin artifact store, set them on enrollment generator
	adminKeyStore := store.NewAdminKeyStore(db)
	adminArtifactStore := store.NewAdminArtifactStore(db)
	enrollGen.SetAdminKeyStore(adminKeyStore)
	enrollGen.SetAdminArtifactStore(adminArtifactStore)

	// Initialize cleanup scanner (project dir is parent of data dir)
	projectDir := filepath.Dir(filepath.Dir(cfg.DataDir)) // Go up from v2/data to client
	cleanupScan := cleanup.NewScanner(projectDir)

	// Initialize SSH client
	sshSettings, _ := settingsStore.GetSSHSettings()
	sshConfig := ssh.DefaultConfig(cfg.DataDir)
	if sshSettings != nil && sshSettings.KeyPath != "" {
		sshConfig.KeyPath = sshSettings.KeyPath
	}
	sshClient, err := ssh.NewClient(sshConfig)
	if err != nil {
		log.Printf("Warning: SSH client initialization failed: %v", err)
		// Don't fail server startup, SSH is optional
	}

	// Initialize network observability service
	networkObs := network.NewObservabilityService(nodes, nil) // No core observability for now

	// Initialize WebSocket hub
	wsHub := NewWSHub(networkObs)

	// Create stop channel
	stopCh := make(chan struct{})

	s := &Server{
		config:              cfg,
		router:              NewRouter(),
		db:                  db,
		nodes:               nodes,
		groups:              groups,
		audit:               auditStore,
		sessions:            sessions,
		tokens:              tokens,
		settings:            settingsStore,
		providers:           providerAccounts,
		artifacts:           artifacts,
		credentials:         credentials,
		appliedConfigs:      appliedConfigs,
		providerRegistry:    providerRegistry,
		authenticator:       authenticator,
		authMW:              authMW,
		pivAuth:             pivAuth,
		namingAllocator:     namingAlloc,
		enrollmentGenerator: enrollGen,
		cleanupScanner:      cleanupScan,
		sshClient:           sshClient,
		templates:           templates,
		networkObs:          networkObs,
		wsHub:               wsHub,
		stopCh:              stopCh,
		binaryStore:         NewBinaryStore(getBinaryBaseURL(cfg), filepath.Join(cfg.DataDir, "binaries")),
	}

	s.httpServer = &http.Server{
		Addr:              cfg.BindAddr,
		Handler:           s.router,
		ReadTimeout:       15 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      5 * time.Minute, // Extended for long operations like VM provisioning
		IdleTimeout:       60 * time.Second,
	}

	// Initialize activation manager for auto-activation flow
	s.activationManager = NewActivationManager(s)

	// Initialize observability cache (30 second TTL)
	s.obsCache = NewObservabilityCache(30 * time.Second)

	// Initialize background health poller for automatic node status updates
	s.healthPoller = NewNodeHealthPoller(nodes, networkObs, NodeHealthPollerConfig{
		Interval:    15 * time.Second,
		Timeout:     5 * time.Second,
		MaxParallel: 10,
	})

	// Initialize binary update manager
	s.updateManager = NewBinaryUpdateManager()

	s.setupRoutes()

	return s, nil
}

// setupRoutes configures the HTTP routes.
func (s *Server) setupRoutes() {
	// Configure custom error handlers
	s.router.SetNotFound(s.handleNotFound)
	s.router.SetMethodNotAllowed(s.handleMethodNotAllowed)

	// Health and version endpoints (no auth required)
	s.router.Get("/health", s.handleHealth)
	s.router.Get("/api/version", s.handleVersion)

	// Public network observability endpoints (no auth required)
	s.router.Get("/api/network/snapshot", s.handleNetworkSnapshot)
	s.router.Get("/api/network/events", s.handleNetworkEvents)
	s.router.Get("/ws/network", s.handleNetworkWebSocket)
	s.router.Get("/network", s.handleNetworkDashboard)

	// Static files
	s.router.Get("/static/*", s.handleStatic)

	// Favicon
	s.router.Get("/favicon.ico", s.handleFavicon)

	// Login/Logout (no session required)
	s.router.Get("/login", s.handleLoginPage)
	s.router.Post("/login", s.handleLogin)
	s.router.Post("/logout", s.handleLogout)

	// YubiKey authentication API (no session required)
	s.router.Get("/api/auth/yubikey/detect", s.handleYubiKeyDetect)
	s.router.Post("/api/auth/yubikey/challenge", s.handleYubiKeyChallenge)
	s.router.Post("/api/auth/yubikey/login", s.handleYubiKeyLogin)

	// Dashboard (session required)
	s.router.Get("/", s.authMW.RequireSession(s.handleDashboard))

	// Nodes
	s.router.Get("/nodes", s.authMW.RequireSession(s.handleNodesPage))

	// Clients
	s.router.Get("/clients", s.authMW.RequireSession(s.handleClientsPage))
	s.router.Get("/nodes/add", s.authMW.RequireSession(s.handleNodeAddPage))
	s.router.Get("/nodes/new", s.authMW.RequireSession(s.handleNodeNewPage)) // Legacy redirect
	s.router.Post("/nodes", s.authMW.RequireSession(s.handleNodeCreate))
	s.router.Get("/nodes/*/edit", s.authMW.RequireSession(s.handleNodeEditPage))
	s.router.Post("/nodes/*/edit", s.authMW.RequireSession(s.handleNodeUpdate))
	// Note: /nodes/*/install route removed - cloud-init handles installation during provisioning
	// Legacy install requests redirect to enrollment page
	s.router.Get("/nodes/*/install", s.authMW.RequireSession(s.handleNodeInstallRedirect))
	s.router.Get("/nodes/*/enroll", s.authMW.RequireSession(s.handleNodeEnrollPage))
	s.router.Get("/nodes/*", s.authMW.RequireSession(s.handleNodeDetail))
	s.router.Post("/nodes/*/delete", s.authMW.RequireSession(s.handleNodeDelete))

	// Groups
	s.router.Get("/groups", s.authMW.RequireSession(s.handleGroupsPage))
	s.router.Post("/groups", s.authMW.RequireSession(s.handleGroupCreate))
	s.router.Get("/groups/*/edit", s.authMW.RequireSession(s.handleGroupEditPage))
	s.router.Post("/groups/*/edit", s.authMW.RequireSession(s.handleGroupUpdate))
	s.router.Post("/groups/*/delete", s.authMW.RequireSession(s.handleGroupDelete))

	// Audit
	s.router.Get("/audit", s.authMW.RequireSession(s.handleAuditPage))
	s.router.Get("/audit/export", s.authMW.RequireSession(s.handleAuditExport))

	// Settings
	s.router.Get("/settings", s.authMW.RequireSession(s.handleSettingsPage))
	s.router.Get("/settings/cleanup", s.authMW.RequireSession(s.handleCleanupPage))

	// Admin Pages
	s.router.Get("/admin/keys", s.authMW.RequireSession(s.handleAdminKeysPage))
	s.router.Get("/admin/artifacts", s.authMW.RequireSession(s.handleAdminArtifactsPage))
	s.router.Get("/admin/audit", s.authMW.RequireSession(s.handleAdminAuditPage))
	s.router.Get("/admin/applied-configs", s.authMW.RequireSession(s.handleAdminAppliedConfigsPage))

	// Binaries Page
	s.router.Get("/binaries", s.authMW.RequireSession(s.handleBinariesPage))

	// Cleanup API
	s.router.Post("/api/cleanup/scan", s.authMW.RequireAuth(s.handleAPICleanupScan))
	s.router.Post("/api/cleanup/archive", s.authMW.RequireAuth(s.handleAPICleanupArchive))
	s.router.Post("/api/cleanup/delete", s.authMW.RequireAuth(s.handleAPICleanupDelete))

	// Cloud Providers
	s.router.Get("/providers", s.authMW.RequireSession(s.handleProvidersPage))
	s.router.Post("/providers", s.authMW.RequireSession(s.handleProviderCreate))
	s.router.Post("/providers/*/delete", s.authMW.RequireSession(s.handleProviderDelete))

	// Provisioning
	s.router.Get("/provision", s.authMW.RequireSession(s.handleProvisionPage))

	// Servers (cloud servers)
	s.router.Get("/servers", s.authMW.RequireSession(s.handleServersPage))

	// World Map
	s.router.Get("/map", s.authMW.RequireSession(s.handleMapPage))
	s.router.Get("/api/map/nodes", s.authMW.RequireAuth(s.handleAPIMapNodes))

	// Enrollment (new node enrollment wizard)
	s.router.Get("/enroll", s.authMW.RequireSession(s.handleEnrollPage))
	s.router.Get("/enroll/cloud", s.authMW.RequireSession(s.handleEnrollCloudPage))
	s.router.Get("/enroll/external", s.authMW.RequireSession(s.handleEnrollExternalPage))

	// API endpoints
	api := s.router.Group("/api")
	api.Get("/nodes", s.authMW.RequireAuth(s.handleAPINodesList))
	api.Get("/clients/stats", s.authMW.RequireAuth(s.handleAPIClientsStats))
	api.Get("/nodes/*", s.authMW.RequireAuth(s.handleAPINodeGet))
	api.Post("/nodes", s.authMW.RequireAuth(s.handleAPINodeCreate))
	api.Patch("/nodes/*", s.authMW.RequireAuth(s.handleAPINodePatch))

	// Cloud Provider API endpoints
	api.Get("/providers", s.authMW.RequireAuth(s.handleAPIProvidersList))
	api.Get("/providers/*", s.authMW.RequireAuth(s.handleAPIProviderResource))
	api.Post("/providers/*/servers", s.authMW.RequireAuth(s.handleAPIProviderCreateServer))
	api.Post("/providers/*/servers/*/power", s.authMW.RequireAuth(s.handleAPIProviderServerPower))
	api.Delete("/providers/*/servers/*", s.authMW.RequireAuth(s.handleAPIProviderDeleteServer))
	api.Post("/providers/*/upload-ssh-key", s.authMW.RequireAuth(s.handleAPIProviderUploadSSHKey))

	// Naming API
	api.Post("/naming/preview", s.authMW.RequireAuth(s.handleAPINamingPreview))

	// Enrollment API
	api.Post("/enrollment/create", s.authMW.RequireAuth(s.handleAPIEnrollmentCreate))
	api.Post("/enrollment/deploy", s.authMW.RequireAuth(s.handleAPIEnrollmentDeploy)) // Create + Deploy + Activate in one step
	api.Get("/enrollment/*/download", s.authMW.RequireAuth(s.handleAPIEnrollmentDownload))
	api.Get("/nodes/*/artifacts", s.authMW.RequireAuth(s.handleAPINodeArtifacts))

	// Client Bundle API (for desktop clients)
	api.Post("/enrollment/client-bundle", s.authMW.RequireAuth(s.handleAPIClientBundleCreate))
	api.Get("/enrollment/client/*/download", s.authMW.RequireAuth(s.handleAPIClientBundleDownload))

	// Provision API (complete flow)
	api.Post("/provision/cloud", s.authMW.RequireAuth(s.handleAPIProvisionCloud))
	api.Post("/provision/cloud-with-activation", s.authMW.RequireAuth(s.handleAPIProvisionCloudWithActivation))

	// Replace node API
	api.Post("/nodes/*/replace", s.authMW.RequireAuth(s.handleAPINodeReplace))
	api.Post("/nodes/*/destroy", s.authMW.RequireAuth(s.handleAPINodeDestroy))
	api.Post("/nodes/*/revoke", s.authMW.RequireAuth(s.handleAPINodeRevoke))
	api.Post("/nodes/*/status", s.authMW.RequireAuth(s.handleAPINodeStatusUpdate))

	// Node Health Check API (verify and sync node identity)
	api.Get("/nodes/*/verify", s.authMW.RequireAuth(s.handleAPINodeVerify))
	api.Post("/nodes/*/sync-identity", s.authMW.RequireAuth(s.handleAPINodeSyncIdentity))
	api.Get("/nodes/*/probe", s.authMW.RequireAuth(s.handleAPINodeProbe))
	api.Get("/nodes/*/observability", s.authMW.RequireAuth(s.handleAPINodeObservability))

	// Network configuration API
	api.Post("/nodes/*/configure-network", s.authMW.RequireAuth(s.handleAPIConfigureNetwork))
	api.Get("/nodes/*/network-status", s.authMW.RequireAuth(s.handleAPINetworkStatus))

	// Binary update API
	api.Post("/nodes/*/update-binary", s.authMW.RequireAuth(s.handleAPINodeUpdateBinary))
	api.Get("/nodes/*/update-progress", s.authMW.RequireAuth(s.handleAPINodeUpdateProgress))
	api.Post("/nodes/batch-update-binary", s.authMW.RequireAuth(s.handleAPIBatchUpdateBinary))

	// Gossip & Network Sync API
	api.Post("/network/sync", s.authMW.RequireAuth(s.handleAPINetworkSync))
	api.Get("/network/gossip-status", s.authMW.RequireAuth(s.handleAPIGossipStatus))
	api.Get("/network/sync-history", s.authMW.RequireAuth(s.handleAPINetworkSyncHistory))
	api.Post("/network/broadcast-add-node", s.authMW.RequireAuth(s.handleAPIBroadcastAddNode))

	// SSH connectivity API (used for enrollment deployment, not installation)
	// Note: /api/install/run removed - cloud-init handles Docker installation during provisioning
	api.Post("/install/preflight", s.authMW.RequireAuth(s.handleAPIInstallPreflight))
	api.Post("/install/confirm-host", s.authMW.RequireAuth(s.handleAPIInstallConfirmHost))

	// SSH Settings API
	api.Get("/settings/ssh", s.authMW.RequireAuth(s.handleAPISSHSettingsGet))
	api.Post("/settings/ssh", s.authMW.RequireAuth(s.handleAPISSHSettingsUpdate))
	api.Post("/settings/ssh/validate-key", s.authMW.RequireAuth(s.handleAPISSHValidateKey))

	// Admin API endpoints
	adminAPI := s.router.Group("/api/admin")
	adminAPI.Get("/keys/status", s.authMW.RequireAuth(s.handleAPIAdminKeyStatus))
	adminAPI.Get("/keys", s.authMW.RequireAuth(s.handleAPIAdminKeysList))
	adminAPI.Get("/keys/*", s.authMW.RequireAuth(s.handleAPIAdminKeyGet))
	adminAPI.Post("/keys/register", s.authMW.RequireAuth(s.handleAPIAdminKeyRegister))
	adminAPI.Post("/keys/*/primary", s.authMW.RequireAuth(s.handleAPIAdminKeySetPrimary))
	adminAPI.Post("/keys/*/revoke", s.authMW.RequireAuth(s.handleAPIAdminKeyRevoke))
	adminAPI.Get("/artifacts", s.authMW.RequireAuth(s.handleAPIAdminArtifactsList))
	adminAPI.Get("/artifacts/*", s.authMW.RequireAuth(s.handleAPIAdminArtifactGet))
	adminAPI.Post("/artifacts/*/verify", s.authMW.RequireAuth(s.handleAPIAdminArtifactVerify))
	adminAPI.Post("/artifacts/add-node", s.authMW.RequireAuth(s.handleAPIAdminAddNode))
	adminAPI.Post("/artifacts/revoke-node", s.authMW.RequireAuth(s.handleAPIAdminRevokeNode))
	adminAPI.Post("/artifacts/*/broadcast", s.authMW.RequireAuth(s.handleAPIAdminBroadcastArtifact))
	adminAPI.Post("/broadcast/add-node", s.authMW.RequireAuth(s.handleAPIAdminCreateAndBroadcastAddNode))
	adminAPI.Post("/broadcast/revoke-node", s.authMW.RequireAuth(s.handleAPIAdminCreateAndBroadcastRevokeNode))
	adminAPI.Get("/audit", s.authMW.RequireAuth(s.handleAPIAdminAuditList))
	adminAPI.Get("/audit/verify", s.authMW.RequireAuth(s.handleAPIAdminAuditVerify))
	adminAPI.Get("/audit/export", s.authMW.RequireAuth(s.handleAPIAdminAuditExport))
	adminAPI.Get("/epochs", s.authMW.RequireAuth(s.handleAPIAdminEpochStatus))

	// Applied configs API (crisis response)
	adminAPI.Get("/applied-configs", s.authMW.RequireAuth(s.handleAPIAdminAppliedConfigsList))
	adminAPI.Get("/applied-configs/*", s.authMW.RequireAuth(s.handleAPIAdminAppliedConfigGet))
	adminAPI.Post("/applied-configs", s.authMW.RequireAuth(s.handleAPIAdminAppliedConfigCreate))
	adminAPI.Post("/applied-configs/*/broadcast", s.authMW.RequireAuth(s.handleAPIAdminAppliedConfigBroadcast))
	adminAPI.Post("/applied-configs/*/revoke", s.authMW.RequireAuth(s.handleAPIAdminAppliedConfigRevoke))

	// Binary artifacts API
	api.Get("/binaries", s.authMW.RequireAuth(s.handleAPIBinariesList))
	api.Get("/binaries/versions", s.authMW.RequireAuth(s.handleAPIBinariesVersions))
	api.Get("/binaries/manifest", s.authMW.RequireAuth(s.handleAPIBinariesManifest))
	api.Post("/binaries/download", s.authMW.RequireAuth(s.handleAPIBinariesDownload))
	api.Get("/binaries/for-node", s.authMW.RequireAuth(s.handleAPIBinariesForNode))
	api.Get("/binaries/install-script", s.handleAPIBinariesInstallScript) // No auth - public endpoint

	// Auto-activation API
	api.Post("/activation/start", s.authMW.RequireAuth(s.handleAPIActivationStart))
	api.Get("/activation/progress/*", s.authMW.RequireAuth(s.handleAPIActivationProgress))

	// Observability API (pull-based node health/stats)
	api.Get("/nodes/*/pull-status", s.authMW.RequireAuth(s.handleAPINodePullStatus))
	api.Post("/nodes/pull-all", s.authMW.RequireAuth(s.handleAPINodesPullAll))
	api.Post("/observability/cache/clear", s.authMW.RequireAuth(s.handleAPIObservabilityCacheClear))
}

// Run starts the HTTP server and blocks until it's shut down.
func (s *Server) Run() error {
	// Create listener with loopback enforcement
	ln, err := net.Listen("tcp", s.config.BindAddr)
	if err != nil {
		return fmt.Errorf("failed to create listener: %w", err)
	}

	// Wrap with loopback-only checker
	ln = &loopbackListener{Listener: ln}

	// Start network observability background updates
	go s.networkObs.StartBackgroundUpdates(s.stopCh)

	// Start WebSocket hub
	go s.wsHub.Run(s.stopCh)

	// Start background health poller for automatic node status updates
	go s.healthPoller.Start()

	log.Printf("MESHX Manager %s listening on http://%s", version.Get().String(), s.config.BindAddr)

	if err := s.httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("server error: %w", err)
	}

	return nil
}

// getBinaryBaseURL returns the S3 base URL for binary artifacts.
func getBinaryBaseURL(cfg config.Config) string {
	if cfg.BinaryBaseURL != "" {
		return cfg.BinaryBaseURL
	}
	return DefaultBinaryBaseURL
}

// Shutdown gracefully shuts down the server.
func (s *Server) Shutdown(ctx context.Context) error {
	log.Println("Shutting down server...")

	// Stop background services
	close(s.stopCh)

	// Stop health poller
	if s.healthPoller != nil {
		s.healthPoller.Stop()
	}

	// Close database
	if s.db != nil {
		s.db.Close()
	}

	return s.httpServer.Shutdown(ctx)
}

// renderPageWithFlash renders a page template with flash message support.
func (s *Server) renderPageWithFlash(w http.ResponseWriter, r *http.Request, page string, data web.PageData) error {
	// Get flash message if present
	if flash := getFlash(r, w); flash != nil {
		data.Flash = &web.FlashMessage{
			Type:    flash.Type,
			Message: flash.Message,
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return s.templates.RenderPage(w, page, data)
}

// handleHealth returns a health check response.
// For browsers: HTML page, For API: JSON response
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	status := "healthy"
	dbStatus := "ok"
	ykStatus := "unknown"

	// Check database
	if err := s.db.Ping(); err != nil {
		dbStatus = "error: " + err.Error()
		status = "degraded"
	}

	// Check YubiKey
	ykDeviceStatus, _, _ := s.pivAuth.DetectDevice()
	switch ykDeviceStatus {
	case yubikey.DeviceStatusPresent:
		ykStatus = "present"
	case yubikey.DeviceStatusNoKey:
		ykStatus = "no_signing_key"
	default:
		ykStatus = "not_detected"
	}

	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status": status,
			"time":   time.Now().UTC().Format(time.RFC3339),
			"version": version.Get().Version,
			"build":   version.Get().Build,
			"subsystems": map[string]string{
				"database": dbStatus,
				"yubikey":  ykStatus,
			},
		})
		return
	}

	// HTML response for browsers
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	html := `<!DOCTYPE html>
<html lang="en" class="dark">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>Health - MESHX Manager</title>
    <link rel="icon" type="image/svg+xml" href="/static/images/meshx-icon.svg">
    <script src="https://cdn.tailwindcss.com"></script>
    <script>tailwind.config = { darkMode: 'class' }</script>
</head>
<body class="bg-slate-900 min-h-screen flex items-center justify-center p-4">
    <div class="w-full max-w-md">
        <div class="bg-slate-800 rounded-lg shadow-xl border border-slate-700 p-6">
            <div class="flex items-center mb-6">
                <svg class="w-12 h-12 text-green-500 mr-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"/>
                </svg>
                <div>
                    <h1 class="text-xl font-bold text-white">System Health</h1>
                    <p class="text-slate-400 text-sm">MESHX Manager v` + version.Get().Version + `</p>
                </div>
            </div>
            <div class="space-y-3">
                <div class="flex items-center justify-between p-3 bg-slate-900 rounded-lg">
                    <span class="text-slate-400">Status</span>
                    <span class="text-green-400 font-medium">` + status + `</span>
                </div>
                <div class="flex items-center justify-between p-3 bg-slate-900 rounded-lg">
                    <span class="text-slate-400">Database</span>
                    <span class="text-green-400 font-medium">` + dbStatus + `</span>
                </div>
                <div class="flex items-center justify-between p-3 bg-slate-900 rounded-lg">
                    <span class="text-slate-400">YubiKey</span>
                    <span class="text-slate-300 font-medium">` + ykStatus + `</span>
                </div>
            </div>
            <div class="mt-6 pt-4 border-t border-slate-700 text-center">
                <a href="/login" class="text-primary-500 hover:text-primary-400 text-sm">Go to Login</a>
            </div>
        </div>
    </div>
</body>
</html>`
	w.Write([]byte(html))
}

// handleVersion returns version information.
func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(version.Get())
}

// respondJSON writes a standard JSON API response.
func respondJSON(w http.ResponseWriter, status int, success bool, message string, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	response := map[string]interface{}{
		"success": success,
	}
	if message != "" {
		if success {
			response["message"] = message
		} else {
			response["error"] = message
		}
	}
	if data != nil {
		response["data"] = data
	}
	json.NewEncoder(w).Encode(response)
}

// handleStatic serves static files.
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	// Strip /static/ prefix
	path := strings.TrimPrefix(r.URL.Path, "/static/")
	http.ServeFileFS(w, r, web.StaticFS(), path)
}

// handleFavicon serves the favicon.
func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	// Serve the SVG icon as favicon
	http.ServeFileFS(w, r, web.StaticFS(), "images/meshx-icon.svg")
}

// handleLoginPage shows the login page.
func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	// Check if already logged in
	if session, _ := s.authenticator.ValidateSession(r); session != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	s.templates.Render(w, "pages/login", map[string]interface{}{
		"Error":           r.URL.Query().Get("error"),
		"YubiKeyRequired": s.authenticator.YubiKeyEnabled,
	})
}

// handleLogin processes login form.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/login?error=Invalid+form", http.StatusSeeOther)
		return
	}

	operatorName := strings.TrimSpace(r.FormValue("operator"))
	if operatorName == "" {
		http.Redirect(w, r, "/login?error=Operator+name+required", http.StatusSeeOther)
		return
	}

	ip := auth.GetClientIP(r)
	session, err := s.authenticator.Login(operatorName, ip)
	if err != nil {
		http.Redirect(w, r, "/login?error="+err.Error(), http.StatusSeeOther)
		return
	}

	auth.SetSessionCookie(w, session)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleLogout processes logout.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if session := auth.GetSessionFromContext(r.Context()); session != nil {
		s.authenticator.Logout(session.ID, session.OperatorName)
	}
	auth.ClearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// handleDashboard shows the main dashboard.
func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Dashboard] Handler called")
	operator := auth.GetOperatorFromContext(r.Context())
	log.Printf("[Dashboard] Operator: %s", operator)

	// Get stats
	totalNodes, _ := s.nodes.Count(store.NodeFilter{})
	activeNodes, _ := s.nodes.Count(store.NodeFilter{Status: store.NodeStatusActivated})
	pendingNodes, _ := s.nodes.Count(store.NodeFilter{Status: store.NodeStatusArtifactCreated})
	providerCount, _ := s.providers.Count()

	log.Printf("[Dashboard] Stats: total=%d, active=%d, pending=%d, providers=%d",
		totalNodes, activeNodes, pendingNodes, providerCount)

	// Get nodes by role
	nodesByRole, _ := s.nodes.CountByRole()
	var roleStats []map[string]interface{}
	for role, count := range nodesByRole {
		roleStats = append(roleStats, map[string]interface{}{
			"Role":  role,
			"Count": count,
		})
	}

	// Get nodes by status
	nodesByStatus, _ := s.nodes.CountByStatus()
	var statusStats []map[string]interface{}
	for status, count := range nodesByStatus {
		statusStats = append(statusStats, map[string]interface{}{
			"Status": string(status), // Convert to string for template
			"Count":  count,
		})
	}

	// Get recent activity
	recentActivity, _ := s.audit.Recent(10)

	data := map[string]interface{}{
		"TotalNodes":     totalNodes,
		"ActiveNodes":    activeNodes,
		"PendingNodes":   pendingNodes,
		"ProviderCount":  providerCount,
		"NodesByRole":    roleStats,
		"NodesByStatus":  statusStats,
		"RecentActivity": recentActivity,
	}

	log.Printf("[Dashboard] Rendering template with data: %+v", data)

	err := s.renderPageWithFlash(w, r, "pages/dashboard", web.PageData{
		Title:     "Dashboard",
		Operator:  operator,
		ActiveNav: "dashboard",
		Theme:     "dark",
		Data:      data,
	})
	if err != nil {
		log.Printf("[Dashboard] ERROR rendering template: %v", err)
		renderErrorPage(w, http.StatusInternalServerError, "Rendering Error", "Failed to render dashboard", err.Error(), "/login")
	}
}

// handleNodesPage shows the server nodes list (excludes clients).
func (s *Server) handleNodesPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Parse query params
	role := store.NodeRole(r.URL.Query().Get("role"))
	status := store.NodeStatus(r.URL.Query().Get("status"))
	search := r.URL.Query().Get("search")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	limit := 20
	offset := (page - 1) * limit

	var nodes []store.Node
	var total int

	// If a specific role is selected, use filter directly
	// Otherwise, we need to exclude clients
	if role != "" {
		filter := store.NodeFilter{
			Role:   role,
			Status: status,
			Limit:  limit,
			Offset: offset,
		}
		nodes, _ = s.nodes.List(filter)
		total, _ = s.nodes.Count(filter)
	} else {
		// No role filter - get all non-client nodes
		// Fetch all nodes and filter out clients in memory
		allNodes, _ := s.nodes.List(store.NodeFilter{Status: status})
		var filteredNodes []store.Node
		for _, n := range allNodes {
			if n.Role != store.NodeRoleClient {
				filteredNodes = append(filteredNodes, n)
			}
		}
		total = len(filteredNodes)

		// Apply pagination
		start := offset
		end := offset + limit
		if start > len(filteredNodes) {
			start = len(filteredNodes)
		}
		if end > len(filteredNodes) {
			end = len(filteredNodes)
		}
		nodes = filteredNodes[start:end]
	}

	totalPages := (total + limit - 1) / limit
	if totalPages < 1 {
		totalPages = 1
	}

	data := map[string]interface{}{
		"Nodes":      nodes,
		"Role":       role,
		"Status":     status,
		"Search":     search,
		"Page":       page,
		"Total":      total,
		"TotalPages": totalPages,
		"Offset":     offset,
	}

	s.renderPageWithFlash(w, r, "pages/nodes", web.PageData{
		Title:     "Server Nodes",
		Operator:  operator,
		ActiveNav: "nodes",
		Theme:     "dark",
		Data:      data,
	})
}

// handleNodeNewPage redirects to the new add page.
func (s *Server) handleNodeNewPage(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/nodes/add", http.StatusSeeOther)
}

// handleNodeAddPage shows the new node add wizard.
func (s *Server) handleNodeAddPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Get provider accounts
	providers, _ := s.providers.List()
	groups, _ := s.groups.List()

	// Group by provider type
	type ProviderAccount struct {
		ID       string
		Name     string
		Provider string
		Slug     string
	}

	var accounts []ProviderAccount
	for _, p := range providers {
		accounts = append(accounts, ProviderAccount{
			ID:       p.ID,
			Name:     p.Name,
			Provider: string(p.Provider),
			Slug:     p.Slug,
		})
	}

	data := map[string]interface{}{
		"ProviderAccounts": accounts,
		"Groups":           groups,
		"HasProviders":     len(providers) > 0,
	}

	s.renderPageWithFlash(w, r, "pages/nodes-add", web.PageData{
		Title:     "Add Node",
		Operator:  operator,
		ActiveNav: "nodes-add",
		Theme:     "dark",
		Data:      data,
	})
}

// handleNodeCreate creates a new node.
func (s *Server) handleNodeCreate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	if err := r.ParseForm(); err != nil {
		respondError(w, r, http.StatusBadRequest, "Invalid form data", err.Error(), "/nodes/new")
		return
	}

	node := &store.Node{
		Name:     strings.TrimSpace(r.FormValue("name")),
		Role:     store.NodeRole(r.FormValue("role")),
		Platform: r.FormValue("platform"),
		Region:   r.FormValue("region"),
		Status:   store.NodeStatusNotEnrolled,
		AutoSeed: r.FormValue("auto_seed") == "true",
	}

	if err := s.nodes.Create(node); err != nil {
		s.audit.LogFailure(operator, "node_create", "node", node.Name, "failed to create node", err.Error())
		respondError(w, r, http.StatusBadRequest, "Failed to create node: "+err.Error(), "", "/nodes/new")
		return
	}

	s.audit.LogSuccess(operator, "node_create", "node", node.ID, "created node "+node.Name)
	redirectWithFlash(w, r, "/nodes/"+node.ID, FlashSuccess, "Node '"+node.Name+"' created successfully")
}

// handleNodeDetail shows node details.
func (s *Server) handleNodeDetail(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path
	path := strings.TrimPrefix(r.URL.Path, "/nodes/")
	nodeID := strings.Split(path, "/")[0]

	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		if wantsJSON(r) {
			jsonResponse(w, http.StatusNotFound, map[string]interface{}{
				"success": false,
				"error":   "Node not found",
			})
			return
		}
		renderErrorPage(w, http.StatusNotFound, "Node Not Found", "The requested node could not be found.", "", "/nodes")
		return
	}

	artifacts, _ := s.artifacts.GetByNode(nodeID)

	data := map[string]interface{}{
		"Node":      node,
		"Artifacts": artifacts,
	}

	s.renderPageWithFlash(w, r, "pages/node-detail", web.PageData{
		Title:     node.Name,
		Operator:  operator,
		ActiveNav: "nodes",
		Theme:     "dark",
		Data:      data,
	})
}

// handleNodeDelete deletes a node and all related data.
// Supports optional cloud resource deletion via ?delete_cloud=true query parameter.
func (s *Server) handleNodeDelete(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path
	path := strings.TrimPrefix(r.URL.Path, "/nodes/")
	path = strings.TrimSuffix(path, "/delete")
	nodeID := path

	node, _ := s.nodes.Get(nodeID)
	if node == nil {
		if wantsJSON(r) {
			jsonResponse(w, http.StatusNotFound, map[string]interface{}{
				"success": false,
				"error":   "Node not found",
			})
			return
		}
		renderErrorPage(w, http.StatusNotFound, "Node Not Found", "The requested node could not be found.", "", "/nodes")
		return
	}

	nodeName := node.Name

	// Check if cloud resource deletion is requested
	var cloudDeleted bool
	deleteCloud := r.URL.Query().Get("delete_cloud") == "true" || r.FormValue("delete_cloud") == "true"
	if deleteCloud && node.ProviderAccountID != "" && node.ProviderID != "" {
		if err := s.deleteCloudResource(node); err != nil {
			s.audit.LogFailure(operator, "CLOUD_DELETE", "node", nodeID,
				fmt.Sprintf("Failed to delete cloud resource for %s", nodeName), err.Error())
			// Continue with database deletion even if cloud delete fails
		} else {
			cloudDeleted = true
			s.audit.LogSuccess(operator, "CLOUD_DELETE", "node", nodeID,
				fmt.Sprintf("Deleted cloud resource %s on %s", node.ProviderID, node.Provider))
		}
	}

	// Use cascade delete to remove node and related data
	summary, err := s.nodes.DeleteWithCascade(nodeID)
	if err != nil {
		s.audit.LogFailure(operator, "NODE_DELETE", "node", nodeID, "Failed to delete node", err.Error())
		respondError(w, r, http.StatusInternalServerError, "Failed to delete node: "+err.Error(), "", "/nodes")
		return
	}

	summary.CloudResourceDeleted = cloudDeleted

	s.audit.LogSuccess(operator, "NODE_DELETE", "node", nodeID,
		fmt.Sprintf("Deleted node %s (artifacts: %d, admin_artifacts: %d, cloud: %v)",
			nodeName, summary.ArtifactsDeleted, summary.AdminArtifactsUpdated, cloudDeleted))

	if wantsJSON(r) {
		jsonResponse(w, http.StatusOK, map[string]interface{}{
			"success": true,
			"message": fmt.Sprintf("Node '%s' deleted successfully", nodeName),
			"summary": summary,
		})
		return
	}

	respondAction(w, r, true, fmt.Sprintf("Node '%s' deleted successfully", nodeName), "/nodes", nil)
}

// deleteCloudResource deletes the cloud server for a node.
func (s *Server) deleteCloudResource(node *store.Node) error {
	if node.ProviderAccountID == "" || node.ProviderID == "" {
		return fmt.Errorf("node has no cloud resource to delete")
	}

	account, err := s.providers.Get(node.ProviderAccountID)
	if err != nil || account == nil {
		return fmt.Errorf("provider account not found: %s", node.ProviderAccountID)
	}

	// Get credentials
	token, err := s.credentials.GetToken(account.ID)
	if err != nil || token == "" {
		return fmt.Errorf("provider credentials not found")
	}

	// Create provider instance
	prov, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		return fmt.Errorf("create provider: %w", err)
	}

	// Delete the server
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := prov.DeleteServer(ctx, node.ProviderID); err != nil {
		return fmt.Errorf("delete server: %w", err)
	}

	return nil
}

// handleNodeEditPage shows the node edit form.
func (s *Server) handleNodeEditPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path
	path := strings.TrimPrefix(r.URL.Path, "/nodes/")
	path = strings.TrimSuffix(path, "/edit")
	nodeID := path

	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		renderErrorPage(w, http.StatusNotFound, "Node Not Found", "The requested node could not be found.", "", "/nodes")
		return
	}

	groups, _ := s.groups.List()

	s.renderPageWithFlash(w, r, "pages/node-edit", web.PageData{
		Title:     "Edit " + node.Name,
		Operator:  operator,
		ActiveNav: "nodes",
		Theme:     "dark",
		Data: map[string]interface{}{
			"Node":   node,
			"Groups": groups,
		},
	})
}

// handleNodeUpdate updates a node.
func (s *Server) handleNodeUpdate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path
	path := strings.TrimPrefix(r.URL.Path, "/nodes/")
	path = strings.TrimSuffix(path, "/edit")
	nodeID := path

	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		renderErrorPage(w, http.StatusNotFound, "Node Not Found", "The requested node could not be found.", "", "/nodes")
		return
	}

	if err := r.ParseForm(); err != nil {
		respondError(w, r, http.StatusBadRequest, "Invalid form data", err.Error(), "/nodes/"+nodeID+"/edit")
		return
	}

	oldName := node.Name
	node.Name = strings.TrimSpace(r.FormValue("name"))
	node.Role = store.NodeRole(r.FormValue("role"))
	node.Platform = r.FormValue("platform")
	node.Region = r.FormValue("region")
	node.GroupID = r.FormValue("group_id")
	node.AutoSeed = r.FormValue("auto_seed") == "true"
	node.IPAddress = strings.TrimSpace(r.FormValue("ip_address"))

	// Handle public key update for relay/exit nodes
	if newPublicKey := strings.TrimSpace(r.FormValue("public_key")); newPublicKey != "" {
		if node.Role == store.NodeRoleRelay || node.Role == store.NodeRoleExit {
			if err := s.nodes.UpdatePublicKey(nodeID, newPublicKey); err != nil {
				s.audit.LogFailure(operator, "node_update", "node", nodeID, "failed to update public key", err.Error())
				respondError(w, r, http.StatusBadRequest, "Failed to update public key: "+err.Error(), "", "/nodes/"+nodeID+"/edit")
				return
			}
			// Refresh node to get normalized public key
			node, _ = s.nodes.Get(nodeID)
		}
	}

	if err := s.nodes.Update(node); err != nil {
		s.audit.LogFailure(operator, "node_update", "node", nodeID, "failed to update node", err.Error())
		respondError(w, r, http.StatusBadRequest, "Failed to update node: "+err.Error(), "", "/nodes/"+nodeID+"/edit")
		return
	}

	s.audit.LogSuccess(operator, "node_update", "node", nodeID, "updated node "+oldName+" -> "+node.Name)
	respondAction(w, r, true, "Node '"+node.Name+"' updated successfully", "/nodes/"+nodeID, nil)
}

// handleNodeInstallRedirect redirects legacy install page requests to the enrollment page.
// Installation is now handled automatically via cloud-init during provisioning.
func (s *Server) handleNodeInstallRedirect(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from path: /nodes/{id}/install
	path := strings.TrimPrefix(r.URL.Path, "/nodes/")
	path = strings.TrimSuffix(path, "/install")
	nodeID := path

	// Redirect to enrollment page (cloud-init handles installation)
	http.Redirect(w, r, "/nodes/"+nodeID+"/enroll", http.StatusSeeOther)
}

// handleNodeEnrollPage shows the enrollment artifact creation page.
func (s *Server) handleNodeEnrollPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path: /nodes/{id}/enroll
	path := strings.TrimPrefix(r.URL.Path, "/nodes/")
	path = strings.TrimSuffix(path, "/enroll")
	nodeID := path

	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		renderErrorPage(w, http.StatusNotFound, "Node Not Found", "The requested node could not be found.", "", "/nodes")
		return
	}

	// Get existing artifacts for this node
	artifacts, _ := s.artifacts.List(store.ArtifactFilter{NodeID: nodeID})

	s.renderPageWithFlash(w, r, "pages/node-enroll", web.PageData{
		Title:     "Create Enrollment - " + node.Name,
		Operator:  operator,
		ActiveNav: "nodes",
		Theme:     "dark",
		Data: map[string]interface{}{
			"Node":      node,
			"Artifacts": artifacts,
		},
	})
}

// handleGroupsPage shows the groups list.
func (s *Server) handleGroupsPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	groups, _ := s.groups.List()

	data := map[string]interface{}{
		"Groups": groups,
	}

	s.renderPageWithFlash(w, r, "pages/groups", web.PageData{
		Title:     "Node Groups",
		Operator:  operator,
		ActiveNav: "groups",
		Theme:     "dark",
		Data:      data,
	})
}

// handleAuditPage shows the audit log.
func (s *Server) handleAuditPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Parse query params
	actor := r.URL.Query().Get("actor")
	outcome := store.AuditOutcome(r.URL.Query().Get("outcome"))
	search := r.URL.Query().Get("search")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	limit := 50
	offset := (page - 1) * limit

	filter := store.AuditFilter{
		Actor:   actor,
		Outcome: outcome,
		Search:  search,
		Limit:   limit,
		Offset:  offset,
	}

	entries, _ := s.audit.List(filter)
	total, _ := s.audit.Count(filter)
	totalPages := (total + limit - 1) / limit
	actors, _ := s.audit.GetDistinctActors()

	data := map[string]interface{}{
		"Entries":    entries,
		"Actors":     actors,
		"Actor":      actor,
		"Outcome":    outcome,
		"Search":     search,
		"Page":       page,
		"Total":      total,
		"TotalPages": totalPages,
		"Offset":     offset,
	}

	s.renderPageWithFlash(w, r, "pages/audit", web.PageData{
		Title:     "Audit Log",
		Operator:  operator,
		ActiveNav: "audit",
		Theme:     "dark",
		Data:      data,
	})
}

// handleAuditExport exports audit log as JSON.
func (s *Server) handleAuditExport(w http.ResponseWriter, r *http.Request) {
	entries, _ := s.audit.List(store.AuditFilter{Limit: 10000})

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=audit-log.json")
	json.NewEncoder(w).Encode(entries)
}

// handleSettingsPage shows the settings page.
func (s *Server) handleSettingsPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	appSettings, _ := s.settings.GetAppSettings()
	apiTokens, _ := s.tokens.List()

	data := map[string]interface{}{
		"Settings":  appSettings,
		"APITokens": apiTokens,
	}

	s.renderPageWithFlash(w, r, "pages/settings", web.PageData{
		Title:     "Settings",
		Operator:  operator,
		ActiveNav: "settings",
		Theme:     "dark",
		Data:      data,
	})
}

// API Handlers

// handleAPINodesList returns nodes as JSON.
func (s *Server) handleAPINodesList(w http.ResponseWriter, r *http.Request) {
	nodes, _ := s.nodes.List(store.NodeFilter{})
	respondJSON(w, http.StatusOK, true, "", nodes)
}

// handleAPINodeGet returns a single node as JSON.
func (s *Server) handleAPINodeGet(w http.ResponseWriter, r *http.Request) {
	nodeID := strings.TrimPrefix(r.URL.Path, "/api/nodes/")

	// Only handle simple /api/nodes/{id} paths - reject paths with additional segments
	// This prevents this handler from matching paths like /api/nodes/{id}/verify
	if strings.Contains(nodeID, "/") {
		http.NotFound(w, r)
		return
	}

	node, _ := s.nodes.Get(nodeID)
	if node == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(node)
}

// handleAPINodeCreate creates a node via API.
func (s *Server) handleAPINodeCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		Role      string `json:"role"`
		Platform  string `json:"platform"`
		Region    string `json:"region"`
		IPAddress string `json:"ip_address"`
		Port      int    `json:"port"`
		PublicKey string `json:"public_key"`
		Status    string `json:"status"`
		AutoSeed  bool   `json:"auto_seed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, false, "Invalid JSON: "+err.Error(), nil)
		return
	}

	// Validate required fields
	if req.Name == "" {
		respondJSON(w, http.StatusBadRequest, false, "Name is required", nil)
		return
	}
	if req.Role == "" {
		respondJSON(w, http.StatusBadRequest, false, "Role is required", nil)
		return
	}

	// Create node
	node := &store.Node{
		Name:      req.Name,
		Role:      store.NodeRole(req.Role),
		Platform:  req.Platform,
		Region:    req.Region,
		IPAddress: req.IPAddress,
		Port:      req.Port,
		PublicKey: req.PublicKey,
		AutoSeed:  req.AutoSeed,
	}

	// Allow setting status to "activated" for seed nodes (relay/exit with IP)
	if req.Status == "activated" && req.IPAddress != "" && (req.Role == "relay" || req.Role == "exit") {
		node.Status = store.NodeStatusActivated
	} else {
		node.Status = store.NodeStatusNotEnrolled
	}

	// Set default port if not provided
	if node.Port == 0 {
		node.Port = 4433
	}

	if err := s.nodes.Create(node); err != nil {
		respondJSON(w, http.StatusBadRequest, false, "Failed to create node: "+err.Error(), nil)
		return
	}

	respondJSON(w, http.StatusCreated, true, "Node created successfully", node)
}

// handleAPINodePatch handles PATCH /api/nodes/{id} to update specific fields.
func (s *Server) handleAPINodePatch(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path: /api/nodes/{id}
	nodeID := strings.TrimPrefix(r.URL.Path, "/api/nodes/")

	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		respondJSON(w, http.StatusNotFound, false, "Node not found", nil)
		return
	}

	var req struct {
		AutoSeed *bool   `json:"auto_seed,omitempty"`
		Region   *string `json:"region,omitempty"`
		// Add other patchable fields as needed
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, false, "Invalid request body", nil)
		return
	}

	// Apply patches
	changes := []string{}
	if req.AutoSeed != nil {
		node.AutoSeed = *req.AutoSeed
		changes = append(changes, "auto_seed="+strconv.FormatBool(*req.AutoSeed))
	}
	if req.Region != nil {
		node.Region = *req.Region
		changes = append(changes, "region="+*req.Region)
	}

	if len(changes) == 0 {
		respondJSON(w, http.StatusBadRequest, false, "No fields to update", nil)
		return
	}

	if err := s.nodes.Update(node); err != nil {
		s.audit.LogFailure(operator, "node_patch", "node", nodeID, "failed to patch node", err.Error())
		respondJSON(w, http.StatusInternalServerError, false, "Failed to update node", nil)
		return
	}

	s.audit.LogSuccess(operator, "node_patch", "node", nodeID, "patched node: "+strings.Join(changes, ", "))
	respondJSON(w, http.StatusOK, true, "Node updated successfully", node)
}

// handleGroupCreate creates a new group.
func (s *Server) handleGroupCreate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	if err := r.ParseForm(); err != nil {
		respondError(w, r, http.StatusBadRequest, "Invalid form data", err.Error(), "/groups")
		return
	}

	group := &store.NodeGroup{
		Name:        strings.TrimSpace(r.FormValue("name")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Color:       r.FormValue("color"),
	}
	if group.Color == "" {
		group.Color = "#7dd3fc"
	}

	if err := s.groups.Create(group); err != nil {
		s.audit.LogFailure(operator, "group_create", "group", group.Name, "failed to create group", err.Error())
		respondError(w, r, http.StatusBadRequest, "Failed to create group: "+err.Error(), "", "/groups")
		return
	}

	s.audit.LogSuccess(operator, "group_create", "group", group.ID, "created group "+group.Name)
	respondAction(w, r, true, "Group '"+group.Name+"' created successfully", "/groups", nil)
}

// handleGroupEditPage shows the group edit form.
func (s *Server) handleGroupEditPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract group ID from path
	path := strings.TrimPrefix(r.URL.Path, "/groups/")
	path = strings.TrimSuffix(path, "/edit")
	groupID := path

	group, err := s.groups.Get(groupID)
	if err != nil || group == nil {
		renderErrorPage(w, http.StatusNotFound, "Group Not Found", "The requested group could not be found.", "", "/groups")
		return
	}

	s.renderPageWithFlash(w, r, "pages/group-edit", web.PageData{
		Title:     "Edit " + group.Name,
		Operator:  operator,
		ActiveNav: "groups",
		Theme:     "dark",
		Data: map[string]interface{}{
			"Group": group,
		},
	})
}

// handleGroupUpdate updates a group.
func (s *Server) handleGroupUpdate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract group ID from path
	path := strings.TrimPrefix(r.URL.Path, "/groups/")
	path = strings.TrimSuffix(path, "/edit")
	groupID := path

	group, err := s.groups.Get(groupID)
	if err != nil || group == nil {
		renderErrorPage(w, http.StatusNotFound, "Group Not Found", "The requested group could not be found.", "", "/groups")
		return
	}

	if err := r.ParseForm(); err != nil {
		respondError(w, r, http.StatusBadRequest, "Invalid form data", err.Error(), "/groups/"+groupID+"/edit")
		return
	}

	oldName := group.Name
	group.Name = strings.TrimSpace(r.FormValue("name"))
	group.Description = strings.TrimSpace(r.FormValue("description"))
	if color := r.FormValue("color"); color != "" {
		group.Color = color
	}

	if err := s.groups.Update(group); err != nil {
		s.audit.LogFailure(operator, "group_update", "group", groupID, "failed to update group", err.Error())
		respondError(w, r, http.StatusBadRequest, "Failed to update group: "+err.Error(), "", "/groups/"+groupID+"/edit")
		return
	}

	s.audit.LogSuccess(operator, "group_update", "group", groupID, "updated group "+oldName+" -> "+group.Name)
	respondAction(w, r, true, "Group '"+group.Name+"' updated successfully", "/groups", nil)
}

// handleGroupDelete deletes a group.
func (s *Server) handleGroupDelete(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract group ID from path
	path := strings.TrimPrefix(r.URL.Path, "/groups/")
	path = strings.TrimSuffix(path, "/delete")
	groupID := path

	group, _ := s.groups.Get(groupID)
	if group == nil {
		if wantsJSON(r) {
			jsonResponse(w, http.StatusNotFound, map[string]interface{}{
				"success": false,
				"error":   "Group not found",
			})
			return
		}
		renderErrorPage(w, http.StatusNotFound, "Group Not Found", "The requested group could not be found.", "", "/groups")
		return
	}

	groupName := group.Name
	if err := s.groups.Delete(groupID); err != nil {
		s.audit.LogFailure(operator, "group_delete", "group", groupID, "failed to delete group", err.Error())
		respondError(w, r, http.StatusInternalServerError, "Failed to delete group: "+err.Error(), "", "/groups")
		return
	}

	s.audit.LogSuccess(operator, "group_delete", "group", groupID, "deleted group "+groupName)
	respondAction(w, r, true, "Group '"+groupName+"' deleted successfully", "/groups", nil)
}

// handleProvidersPage shows the cloud providers page.
func (s *Server) handleProvidersPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	accounts, _ := s.providers.List()
	countByProvider, _ := s.providers.CountByProvider()

	// Group accounts by provider
	doAccounts := []store.ProviderAccount{}
	awsAccounts := []store.ProviderAccount{}
	gcpAccounts := []store.ProviderAccount{}
	hetznerAccounts := []store.ProviderAccount{}

	for _, acc := range accounts {
		switch acc.Provider {
		case store.ProviderDigitalOcean:
			doAccounts = append(doAccounts, acc)
		case store.ProviderAWS:
			awsAccounts = append(awsAccounts, acc)
		case store.ProviderGCP:
			gcpAccounts = append(gcpAccounts, acc)
		case store.ProviderHetzner:
			hetznerAccounts = append(hetznerAccounts, acc)
		}
	}

	data := map[string]interface{}{
		"DOAccounts":          doAccounts,
		"DOAccountCount":      countByProvider[store.ProviderDigitalOcean],
		"AWSAccounts":         awsAccounts,
		"AWSAccountCount":     countByProvider[store.ProviderAWS],
		"GCPAccounts":         gcpAccounts,
		"GCPAccountCount":     countByProvider[store.ProviderGCP],
		"HetznerAccounts":     hetznerAccounts,
		"HetznerAccountCount": countByProvider[store.ProviderHetzner],
	}

	s.renderPageWithFlash(w, r, "pages/providers", web.PageData{
		Title:     "Cloud Providers",
		Operator:  operator,
		ActiveNav: "providers",
		Theme:     "dark",
		Data:      data,
	})
}

// handleProviderCreate creates a new provider account.
func (s *Server) handleProviderCreate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	if err := r.ParseForm(); err != nil {
		respondError(w, r, http.StatusBadRequest, "Invalid form data", err.Error(), "/providers")
		return
	}

	providerType := store.ProviderType(r.FormValue("provider"))
	name := strings.TrimSpace(r.FormValue("name"))
	isDefault := r.FormValue("is_default") == "1"
	sshKeyPath := strings.TrimSpace(r.FormValue("ssh_key_path"))
	sshUser := strings.TrimSpace(r.FormValue("ssh_user"))
	if sshUser == "" {
		sshUser = "root"
	}

	// Create provider account
	account := &store.ProviderAccount{
		Name:       name,
		Provider:   providerType,
		IsDefault:  isDefault,
		SSHKeyPath: sshKeyPath,
		SSHUser:    sshUser,
	}

	if err := s.providers.Create(account); err != nil {
		s.audit.LogFailure(operator, "provider_create", "provider", name, "failed to create provider account", err.Error())
		respondError(w, r, http.StatusBadRequest, "Failed to create provider account: "+err.Error(), "", "/providers")
		return
	}

	// Store credentials based on provider type
	var creds store.Credentials
	switch providerType {
	case store.ProviderDigitalOcean, store.ProviderHetzner:
		creds.Token = r.FormValue("token")
	case store.ProviderAWS:
		creds.AccessKey = r.FormValue("access_key")
		creds.SecretKey = r.FormValue("secret_key")
		creds.Region = r.FormValue("region")
	case store.ProviderGCP:
		creds.Extra = r.FormValue("credentials")
	}

	if err := s.credentials.Store(account.ID, creds); err != nil {
		// Rollback the account creation
		s.providers.Delete(account.ID)
		s.audit.LogFailure(operator, "provider_create", "provider", name, "failed to store credentials", err.Error())
		respondError(w, r, http.StatusInternalServerError, "Failed to store credentials securely", "", "/providers")
		return
	}

	// Validate credentials
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	validationMsg := ""
	token, _ := s.credentials.GetToken(account.ID)
	if err := provider.ValidateToken(ctx, string(providerType), token); err != nil {
		// Keep the account but mark as unverified
		log.Printf("Warning: provider validation failed for %s: %v", name, err)
		validationMsg = " (validation pending - could not verify credentials)"
	} else {
		s.providers.UpdateLastVerified(account.ID, time.Now())
	}

	s.audit.LogSuccess(operator, "provider_create", "provider", account.ID, "created provider account "+name)
	respondAction(w, r, true, "Provider '"+name+"' added successfully"+validationMsg, "/providers", nil)
}

// handleProviderDelete deletes a provider account.
func (s *Server) handleProviderDelete(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	path := strings.TrimPrefix(r.URL.Path, "/providers/")
	path = strings.TrimSuffix(path, "/delete")
	accountID := path

	account, _ := s.providers.Get(accountID)
	if account == nil {
		if wantsJSON(r) {
			jsonResponse(w, http.StatusNotFound, map[string]interface{}{
				"success": false,
				"error":   "Provider account not found",
			})
			return
		}
		renderErrorPage(w, http.StatusNotFound, "Provider Not Found", "The requested provider account could not be found.", "", "/providers")
		return
	}

	accountName := account.Name

	// Delete credentials first
	s.credentials.Delete(accountID)

	// Delete account
	if err := s.providers.Delete(accountID); err != nil {
		s.audit.LogFailure(operator, "provider_delete", "provider", accountID, "failed to delete provider", err.Error())
		respondError(w, r, http.StatusInternalServerError, "Failed to delete provider: "+err.Error(), "", "/providers")
		return
	}

	s.audit.LogSuccess(operator, "provider_delete", "provider", accountID, "deleted provider account "+accountName)
	respondAction(w, r, true, "Provider '"+accountName+"' removed successfully", "/providers", nil)
}

// handleProvisionPage shows the provisioning wizard.
func (s *Server) handleProvisionPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	accounts, _ := s.providers.List()
	groups, _ := s.groups.List()

	// Convert to template-friendly format
	type ProviderInfo struct {
		ID       string
		Name     string
		Provider string
	}

	var providers []ProviderInfo
	for _, acc := range accounts {
		providers = append(providers, ProviderInfo{
			ID:       acc.ID,
			Name:     acc.Name,
			Provider: string(acc.Provider),
		})
	}

	data := map[string]interface{}{
		"Providers": providers,
		"Groups":    groups,
		"Templates": []interface{}{}, // TODO: load provision templates
	}

	s.renderPageWithFlash(w, r, "pages/provision", web.PageData{
		Title:     "Provision Server",
		Operator:  operator,
		ActiveNav: "provision",
		Theme:     "dark",
		Data:      data,
	})
}

// handleServersPage shows all cloud servers.
func (s *Server) handleServersPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// TODO: Aggregate servers from all providers
	data := map[string]interface{}{
		"Servers": []interface{}{},
	}

	s.renderPageWithFlash(w, r, "pages/servers", web.PageData{
		Title:     "Cloud Servers",
		Operator:  operator,
		ActiveNav: "servers",
		Theme:     "dark",
		Data:      data,
	})
}

// handleMapPage shows the world map.
func (s *Server) handleMapPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	nodes, _ := s.nodes.List(store.NodeFilter{})
	groups, _ := s.groups.List()

	data := map[string]interface{}{
		"Nodes":  nodes,
		"Groups": groups,
	}

	s.renderPageWithFlash(w, r, "pages/map", web.PageData{
		Title:     "World Map",
		Operator:  operator,
		ActiveNav: "map",
		Theme:     "dark",
		Data:      data,
	})
}

// handleAPIProvidersList returns all provider accounts as JSON.
func (s *Server) handleAPIProvidersList(w http.ResponseWriter, r *http.Request) {
	accounts, _ := s.providers.List()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(accounts)
}

// handleAPIProviderResource handles provider-specific resource requests.
// Routes: /api/providers/{id}/regions, /api/providers/{id}/sizes, etc.
func (s *Server) handleAPIProviderResource(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/providers/")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	accountID := parts[0]
	resource := parts[1]

	// Get provider account
	account, err := s.providers.Get(accountID)
	if err != nil || account == nil {
		http.NotFound(w, r)
		return
	}

	// Get credentials and create provider
	token, err := s.credentials.GetToken(accountID)
	if err != nil || token == "" {
		http.Error(w, "Credentials not found", http.StatusInternalServerError)
		return
	}

	p, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		http.Error(w, "Failed to create provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	w.Header().Set("Content-Type", "application/json")

	switch resource {
	case "regions":
		regions, err := p.ListRegions(ctx)
		if err != nil {
			http.Error(w, "Failed to list regions: "+err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(regions)

	case "sizes":
		region := r.URL.Query().Get("region")
		sizes, err := p.ListSizes(ctx, region)
		if err != nil {
			http.Error(w, "Failed to list sizes: "+err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(sizes)

	case "images":
		images, err := p.ListImages(ctx)
		if err != nil {
			http.Error(w, "Failed to list images: "+err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(images)

	case "ssh-keys":
		keys, err := p.ListSSHKeys(ctx)
		if err != nil {
			http.Error(w, "Failed to list SSH keys: "+err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(keys)

	case "servers":
		servers, err := p.ListServers(ctx)
		if err != nil {
			http.Error(w, "Failed to list servers: "+err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(servers)

	case "validate":
		if err := p.Validate(ctx); err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"valid": false,
				"error": err.Error(),
			})
		} else {
			s.providers.UpdateLastVerified(accountID, time.Now())
			json.NewEncoder(w).Encode(map[string]interface{}{
				"valid": true,
			})
		}

	default:
		http.NotFound(w, r)
	}
}

// handleAPIProviderCreateServer creates a new server via a provider.
func (s *Server) handleAPIProviderCreateServer(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	path := strings.TrimPrefix(r.URL.Path, "/api/providers/")
	path = strings.TrimSuffix(path, "/servers")
	accountID := path

	// Get provider account
	account, err := s.providers.Get(accountID)
	if err != nil || account == nil {
		http.NotFound(w, r)
		return
	}

	// Parse request body
	var spec provider.ServerSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		http.Error(w, "Invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Get credentials and create provider
	token, err := s.credentials.GetToken(accountID)
	if err != nil || token == "" {
		http.Error(w, "Credentials not found", http.StatusInternalServerError)
		return
	}

	p, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		http.Error(w, "Failed to create provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	// Create the server
	server, err := p.CreateServer(ctx, spec)
	if err != nil {
		s.audit.LogFailure(operator, "server_create", "server", spec.Name, "failed to create server", err.Error())
		http.Error(w, "Failed to create server: "+err.Error(), http.StatusInternalServerError)
		return
	}

	s.audit.LogSuccess(operator, "server_create", "server", server.ID, "created server "+server.Name)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(server)
}

// loopbackListener wraps a net.Listener to reject non-loopback connections.
type loopbackListener struct {
	net.Listener
}

func (l *loopbackListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}

	// Check if the remote address is loopback
	remoteAddr := conn.RemoteAddr().String()
	if !isLoopback(remoteAddr) {
		conn.Close()
		return nil, fmt.Errorf("rejected non-loopback connection from %s", remoteAddr)
	}

	return conn, nil
}

// isLoopback checks if an address is a loopback address.
func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}

	return strings.HasPrefix(host, "127.") || host == "::1" || host == "localhost"
}

// handleAPIProviderServerPower handles power actions on a server.
// POST /api/providers/{accountID}/servers/{serverID}/power
// Body: {"action": "on"|"off"|"reboot"}
func (s *Server) handleAPIProviderServerPower(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Parse path: /api/providers/{accountID}/servers/{serverID}/power
	path := strings.TrimPrefix(r.URL.Path, "/api/providers/")
	path = strings.TrimSuffix(path, "/power")
	parts := strings.Split(path, "/servers/")
	if len(parts) != 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	accountID := parts[0]
	serverID := parts[1]

	// Parse action from request body
	var req struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	if req.Action != "on" && req.Action != "off" && req.Action != "reboot" {
		http.Error(w, "Invalid action: must be 'on', 'off', or 'reboot'", http.StatusBadRequest)
		return
	}

	// Get provider account
	account, err := s.providers.Get(accountID)
	if err != nil || account == nil {
		http.NotFound(w, r)
		return
	}

	// Get credentials and create provider
	token, err := s.credentials.GetToken(accountID)
	if err != nil || token == "" {
		http.Error(w, "Credentials not found", http.StatusInternalServerError)
		return
	}

	p, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		http.Error(w, "Failed to create provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	// Execute the power action
	var actionErr error
	switch req.Action {
	case "on":
		actionErr = p.PowerOn(ctx, serverID)
	case "off":
		actionErr = p.PowerOff(ctx, serverID)
	case "reboot":
		actionErr = p.Reboot(ctx, serverID)
	}

	if actionErr != nil {
		s.audit.LogFailure(operator, "server_power_"+req.Action, "server", serverID, "failed to power "+req.Action, actionErr.Error())
		http.Error(w, "Power action failed: "+actionErr.Error(), http.StatusInternalServerError)
		return
	}

	s.audit.LogSuccess(operator, "server_power_"+req.Action, "server", serverID, "powered "+req.Action+" server")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"action":  req.Action,
		"server":  serverID,
	})
}

// handleAPIProviderDeleteServer deletes a server.
// DELETE /api/providers/{accountID}/servers/{serverID}
func (s *Server) handleAPIProviderDeleteServer(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Parse path: /api/providers/{accountID}/servers/{serverID}
	path := strings.TrimPrefix(r.URL.Path, "/api/providers/")
	parts := strings.Split(path, "/servers/")
	if len(parts) != 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	accountID := parts[0]
	serverID := parts[1]

	// Get provider account
	account, err := s.providers.Get(accountID)
	if err != nil || account == nil {
		http.NotFound(w, r)
		return
	}

	// Get credentials and create provider
	token, err := s.credentials.GetToken(accountID)
	if err != nil || token == "" {
		http.Error(w, "Credentials not found", http.StatusInternalServerError)
		return
	}

	p, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		http.Error(w, "Failed to create provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	// Delete the server
	if err := p.DeleteServer(ctx, serverID); err != nil {
		s.audit.LogFailure(operator, "server_delete", "server", serverID, "failed to delete server", err.Error())
		http.Error(w, "Delete failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	s.audit.LogSuccess(operator, "server_delete", "server", serverID, "deleted server")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"server":  serverID,
	})
}

// handleAPIProviderUploadSSHKey uploads the configured SSH key to the cloud provider.
// POST /api/providers/{accountID}/upload-ssh-key
func (s *Server) handleAPIProviderUploadSSHKey(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Parse path: /api/providers/{accountID}/upload-ssh-key
	path := strings.TrimPrefix(r.URL.Path, "/api/providers/")
	path = strings.TrimSuffix(path, "/upload-ssh-key")
	accountID := path

	// Get provider account
	account, err := s.providers.Get(accountID)
	if err != nil || account == nil {
		s.jsonError(w, "Provider account not found", http.StatusNotFound)
		return
	}

	// Check if SSH key path is configured
	if account.SSHKeyPath == "" {
		s.jsonError(w, "No SSH key path configured for this provider account", http.StatusBadRequest)
		return
	}

	// Read and extract public key from private key
	publicKey, err := ssh.ExtractPublicKey(account.SSHKeyPath)
	if err != nil {
		s.jsonError(w, "Failed to read SSH key: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Get credentials and create provider
	token, err := s.credentials.GetToken(accountID)
	if err != nil || token == "" {
		s.jsonError(w, "Credentials not found", http.StatusInternalServerError)
		return
	}

	p, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		s.jsonError(w, "Failed to create provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// Create SSH key on provider
	keyName := "meshx-manager-" + account.Slug
	sshKey, err := p.CreateSSHKey(ctx, keyName, publicKey)
	if err != nil {
		s.audit.LogFailure(operator, "ssh_key_upload", "provider", accountID, "failed to upload SSH key", err.Error())
		s.jsonError(w, "Failed to upload SSH key: "+err.Error(), http.StatusInternalServerError)
		return
	}

	s.audit.LogSuccess(operator, "ssh_key_upload", "provider", accountID,
		fmt.Sprintf("Uploaded SSH key %s (ID: %s) to %s", keyName, sshKey.ID, account.Provider))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success":     true,
		"ssh_key":     sshKey,
		"message":     fmt.Sprintf("SSH key '%s' uploaded to %s", keyName, account.Provider),
	})
}

// =============================================================================
// YubiKey Authentication Handlers
// =============================================================================

// handleYubiKeyDetect detects if a YubiKey is present.
// GET /api/auth/yubikey/detect
func (s *Server) handleYubiKeyDetect(w http.ResponseWriter, r *http.Request) {
	status, keyInfo, err := s.authenticator.DetectYubiKey()
	if err != nil {
		log.Printf("YubiKey detection error: %v", err)
	}

	w.Header().Set("Content-Type", "application/json")

	response := map[string]interface{}{}

	switch status {
	case yubikey.DeviceStatusPresent:
		response["status"] = "present"
		if keyInfo != nil {
			response["key_info"] = map[string]interface{}{
				"fingerprint": keyInfo.Fingerprint,
				"algorithm":   keyInfo.Algorithm,
				"serial":      keyInfo.Serial,
				"version":     keyInfo.Version,
			}
		}
	case yubikey.DeviceStatusNoKey:
		response["status"] = "nokey"
	default:
		response["status"] = "absent"
	}

	json.NewEncoder(w).Encode(response)
}

// handleYubiKeyChallenge generates a new challenge for YubiKey authentication.
// POST /api/auth/yubikey/challenge
func (s *Server) handleYubiKeyChallenge(w http.ResponseWriter, r *http.Request) {
	token, _, err := s.authenticator.GenerateChallenge()
	if err != nil {
		http.Error(w, "Failed to generate challenge", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"token": token,
	})
}

// handleYubiKeyLogin authenticates with YubiKey.
// POST /api/auth/yubikey/login
// Body: {"operator": "name", "pin": "123456", "challenge_token": "..."}
func (s *Server) handleYubiKeyLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Operator       string `json:"operator"`
		PIN            string `json:"pin"`
		ChallengeToken string `json:"challenge_token"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Invalid request",
		})
		return
	}

	ip := auth.GetClientIP(r)

	session, err := s.authenticator.LoginWithYubiKey(req.Operator, req.PIN, req.ChallengeToken, ip)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)

		errMsg := "Authentication failed"
		switch err {
		case auth.ErrInvalidPIN:
			errMsg = "Invalid PIN"
		case auth.ErrTouchTimeout:
			errMsg = "Touch timeout - please touch your YubiKey"
		case auth.ErrRateLimited:
			errMsg = "Too many login attempts, please try again later"
		case yubikey.ErrNoYubiKey:
			errMsg = "No YubiKey detected"
		case yubikey.ErrNoSigningKey:
			errMsg = "No signing key in YubiKey slot 9C"
		default:
			errMsg = err.Error()
		}

		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   errMsg,
		})
		return
	}

	// Set session cookie
	auth.SetSessionCookie(w, session)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":  true,
		"operator": session.OperatorName,
	})
}

// =============================================================================
// Enrollment Handlers
// =============================================================================

// handleEnrollPage shows the enrollment type selection page.
func (s *Server) handleEnrollPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Get provider accounts for showing available options
	providers, _ := s.providers.List()

	s.renderPageWithFlash(w, r, "pages/enroll", web.PageData{
		Title:     "Enroll Node",
		Operator:  operator,
		ActiveNav: "enroll",
		Theme:     "dark",
		Data: map[string]interface{}{
			"Providers":    providers,
			"HasProviders": len(providers) > 0,
		},
	})
}

// handleEnrollCloudPage shows the cloud node enrollment wizard.
func (s *Server) handleEnrollCloudPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Get all provider accounts
	providers, _ := s.providers.List()

	s.renderPageWithFlash(w, r, "pages/enroll-cloud", web.PageData{
		Title:     "Provision Cloud Node",
		Operator:  operator,
		ActiveNav: "enroll",
		Theme:     "dark",
		Data: map[string]interface{}{
			"Providers": providers,
		},
	})
}

// handleEnrollExternalPage shows the external node enrollment wizard.
func (s *Server) handleEnrollExternalPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	s.renderPageWithFlash(w, r, "pages/enroll-external", web.PageData{
		Title:     "Enroll External Node",
		Operator:  operator,
		ActiveNav: "enroll",
		Theme:     "dark",
		Data: map[string]interface{}{
			"Roles": []string{"client", "relay", "exit"},
			"Platforms": []string{
				"server",
				"linux",
				"darwin",
				"windows",
				"android",
				"ios",
			},
		},
	})
}

// handleAPINamingPreview previews a node name without creating it.
func (s *Server) handleAPINamingPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProviderAccountID string `json:"provider_account_id"`
		Region            string `json:"region"`
		Role              string `json:"role"`
		Country           string `json:"country,omitempty"`
		External          bool   `json:"external"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	var name string
	var err error

	if req.External {
		// External node naming
		name, err = s.namingAllocator.PreviewExternalName(store.NodeRole(req.Role), req.Country)
	} else {
		// Cloud node naming - need to get provider details
		account, err := s.providers.Get(req.ProviderAccountID)
		if err != nil || account == nil {
			s.jsonError(w, "Provider account not found", http.StatusNotFound)
			return
		}

		name, err = s.namingAllocator.PreviewName(account.Provider, account.Slug, req.Region, store.NodeRole(req.Role))
	}

	if err != nil {
		s.jsonError(w, "Failed to generate name: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"name": name,
	})
}

// handleAPIEnrollmentCreate creates an enrollment artifact.
func (s *Server) handleAPIEnrollmentCreate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		NodeID               string   `json:"node_id"`
		PIN                  string   `json:"pin"`
		Validity             string   `json:"validity,omitempty"`  // "1h", "24h", "7d", "30d", "90d", "365d"
		ExpiresInDays        int      `json:"expires_in_days,omitempty"`
		Rationale            string   `json:"rationale"`
		PreferredExitRegions []string `json:"preferred_exit_regions,omitempty"`
		AllowInternalExits   bool     `json:"allow_internal_exits,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	if req.NodeID == "" {
		s.jsonError(w, "node_id is required", http.StatusBadRequest)
		return
	}
	if req.PIN == "" {
		s.jsonError(w, "pin is required", http.StatusBadRequest)
		return
	}

	// Get node
	node, err := s.nodes.Get(req.NodeID)
	if err != nil || node == nil {
		s.jsonError(w, "Node not found", http.StatusNotFound)
		return
	}

	// Build enrollment request
	enrollReq := enrollment.EnrollmentRequest{
		NodeID:               node.ID,
		NodeName:             node.Name,
		Role:                 node.Role,
		Platform:             node.Platform,
		Region:               node.Region,
		Country:              node.Country,
		Rationale:            req.Rationale,
		Operator:             operator,
		PreferredExitRegions: req.PreferredExitRegions,
		AllowInternalExits:   req.AllowInternalExits,
		ProviderAccountID:    node.ProviderAccountID,
		ProviderServerID:     node.ProviderID,
	}

	// Parse validity string (e.g., "1h", "24h", "7d", "30d", "90d", "365d")
	if req.Validity != "" {
		var duration time.Duration
		switch req.Validity {
		case "1h":
			duration = 1 * time.Hour
		case "24h":
			duration = 24 * time.Hour
		case "7d":
			duration = 7 * 24 * time.Hour
		case "30d":
			duration = 30 * 24 * time.Hour
		case "90d":
			duration = 90 * 24 * time.Hour
		case "365d":
			duration = 365 * 24 * time.Hour
		default:
			// Try parsing as Go duration
			var err error
			duration, err = time.ParseDuration(req.Validity)
			if err != nil {
				s.jsonError(w, "Invalid validity format", http.StatusBadRequest)
				return
			}
		}
		expiresAt := time.Now().Add(duration)
		enrollReq.ExpiresAt = &expiresAt
	} else if req.ExpiresInDays > 0 {
		expiresAt := time.Now().AddDate(0, 0, req.ExpiresInDays)
		enrollReq.ExpiresAt = &expiresAt
	}

	// Create artifact (requires PIN + touch)
	artifact, err := s.enrollmentGenerator.CreateEnrollmentArtifact(enrollReq, req.PIN)
	if err != nil {
		s.jsonError(w, "Failed to create artifact: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":     true,
		"artifact_id": artifact.Certificate.NodeID,
		"node_name":   artifact.Certificate.NodeName,
		"issued_at":   artifact.Certificate.IssuedAt,
		"expires_at":  artifact.Certificate.ExpiresAt,
	})
}

// handleAPIEnrollmentDeploy creates an artifact, deploys it to the node, and activates - all in one step.
func (s *Server) handleAPIEnrollmentDeploy(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		NodeID    string `json:"node_id"`
		PIN       string `json:"pin"`
		Validity  string `json:"validity,omitempty"`
		Rationale string `json:"rationale"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	if req.NodeID == "" || req.PIN == "" {
		s.jsonError(w, "node_id and pin are required", http.StatusBadRequest)
		return
	}

	// Get node
	node, err := s.nodes.Get(req.NodeID)
	if err != nil || node == nil {
		s.jsonError(w, "Node not found", http.StatusNotFound)
		return
	}

	// Node must have IP address for deployment
	if node.IPAddress == "" {
		s.jsonError(w, "Node has no IP address for deployment", http.StatusBadRequest)
		return
	}

	// Check SSH client
	if s.sshClient == nil {
		s.jsonError(w, "SSH client not initialized", http.StatusInternalServerError)
		return
	}

	// Get SSH key path from provider or settings
	sshKeyPath := ""
	sshUser := "root"
	if node.Provider != "" {
		providerAccounts, _ := s.providers.ListByProvider(store.ProviderType(node.Provider))
		for _, pa := range providerAccounts {
			if pa.SSHKeyPath != "" {
				sshKeyPath = pa.SSHKeyPath
				if pa.SSHUser != "" {
					sshUser = pa.SSHUser
				}
				break
			}
		}
	}
	if sshKeyPath == "" {
		sshSettings, _ := s.settings.GetSSHSettings()
		if sshSettings != nil && sshSettings.KeyPath != "" {
			sshKeyPath = sshSettings.KeyPath
			if sshSettings.DefaultUser != "" {
				sshUser = sshSettings.DefaultUser
			}
		}
	}

	// Step 1: Create enrollment artifact
	s.audit.LogSuccess(operator, "DEPLOY_STEP", "node", node.ID, "Step 1: Creating enrollment artifact")

	enrollReq := enrollment.EnrollmentRequest{
		NodeID:            node.ID,
		NodeName:          node.Name,
		Role:              node.Role,
		Platform:          node.Platform,
		Region:            node.Region,
		Country:           node.Country,
		Rationale:         req.Rationale,
		Operator:          operator,
		ProviderAccountID: node.ProviderAccountID,
		ProviderServerID:  node.ProviderID,
	}

	// Parse validity
	if req.Validity != "" {
		var duration time.Duration
		switch req.Validity {
		case "1h":
			duration = 1 * time.Hour
		case "24h":
			duration = 24 * time.Hour
		case "7d":
			duration = 7 * 24 * time.Hour
		case "30d":
			duration = 30 * 24 * time.Hour
		case "90d":
			duration = 90 * 24 * time.Hour
		case "365d":
			duration = 365 * 24 * time.Hour
		default:
			duration = 24 * time.Hour
		}
		expiresAt := time.Now().Add(duration)
		enrollReq.ExpiresAt = &expiresAt
	}

	artifact, err := s.enrollmentGenerator.CreateEnrollmentArtifact(enrollReq, req.PIN)
	if err != nil {
		s.jsonError(w, "Failed to create artifact: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Get artifact JSON
	artifactJSON, err := json.Marshal(artifact)
	if err != nil {
		s.jsonError(w, "Failed to serialize artifact", http.StatusInternalServerError)
		return
	}

	// Step 2: Copy artifact to node via SSH
	s.audit.LogSuccess(operator, "DEPLOY_STEP", "node", node.ID, "Step 2: Copying artifact to node")

	s.sshClient.SetKeyPath(sshKeyPath)

	// Auto-accept host key for cloud-provisioned nodes (we just created this VM)
	// This is safe because we provisioned the node ourselves via the cloud provider API
	if node.ProviderID != "" && node.ProviderAccountID != "" {
		hostKeyResult, err := s.sshClient.CheckHostKey(node.IPAddress, 22)
		if err != nil {
			s.audit.LogFailure(operator, "DEPLOY_HOST_KEY_CHECK", "node", node.ID, "Failed to check host key", err.Error())
			s.jsonError(w, "Failed to check host key: "+err.Error(), http.StatusInternalServerError)
			return
		}

		if hostKeyResult.Mismatch {
			s.audit.LogFailure(operator, "DEPLOY_HOST_KEY_MISMATCH", "node", node.ID,
				"Host key mismatch - possible security issue", hostKeyResult.Fingerprint)
			s.jsonError(w, "Host key mismatch - possible security issue. Please investigate.", http.StatusConflict)
			return
		}

		if !hostKeyResult.Known {
			// Auto-accept for cloud-provisioned nodes
			s.audit.LogSuccess(operator, "DEPLOY_HOST_KEY_AUTO_ACCEPT", "node", node.ID,
				fmt.Sprintf("Auto-accepting host key for cloud-provisioned node: %s", hostKeyResult.Fingerprint))
			if err := s.sshClient.ConfirmHostKey(node.IPAddress, hostKeyResult.Fingerprint, hostKeyResult.KeyType); err != nil {
				s.audit.LogFailure(operator, "DEPLOY_HOST_KEY_CONFIRM", "node", node.ID, "Failed to confirm host key", err.Error())
				s.jsonError(w, "Failed to confirm host key: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	// Create a deploy script that writes the artifact and starts the native binary service
	// The script waits for cloud-init to complete and handles missing files gracefully
	deployScript := fmt.Sprintf(`
set -e

echo "=== MESHX Deployment Script (Native Binary) ==="

# Wait for MESHX cloud-init to complete (max 3 minutes)
# Cloud-init creates /var/lib/meshx/.cloud-init-complete marker when done
echo "Step 1: Waiting for cloud-init to complete..."
for i in $(seq 1 36); do
    if [ -f /var/lib/meshx/.cloud-init-complete ]; then
        echo "MESHX cloud-init completed successfully."
        break
    fi
    # Also check for general cloud-init completion
    if [ -f /var/lib/cloud/instance/boot-finished ]; then
        echo "General cloud-init completed. Checking MESHX setup..."
        sleep 5
    fi
    if [ $i -eq 36 ]; then
        echo "Warning: MESHX cloud-init marker not found within timeout."
        echo "Checking if binary and service exist anyway..."
    fi
    sleep 5
done

# Check if MESHX binary exists
echo "Step 2: Checking MESHX binary..."
if [ -f /usr/local/bin/meshx-%s ]; then
    echo "MESHX %s binary found."
else
    echo "ERROR: MESHX binary not found at /usr/local/bin/meshx-%s"
    echo "Cloud-init may have failed. Checking cloud-init logs..."
    tail -50 /var/log/cloud-init-output.log 2>/dev/null || echo "Could not read cloud-init logs"
    exit 1
fi

# Check if MESHX directories exist
echo "Step 3: Checking MESHX directories..."
if [ ! -d /etc/meshx ]; then
    echo "Creating /etc/meshx directory..."
    sudo mkdir -p /etc/meshx
fi
sudo chmod 700 /etc/meshx

# Write enrollment artifact
echo "Step 4: Writing enrollment artifact..."
sudo tee /etc/meshx/enrollment.json > /dev/null << 'ARTIFACT_EOF'
%s
ARTIFACT_EOF
sudo chmod 600 /etc/meshx/enrollment.json
echo "Enrollment artifact written."

# Check if config exists, create minimal one if not
echo "Step 5: Configuring node..."
if [ ! -f /etc/meshx/config.yaml ]; then
    echo "Config file not found, creating minimal config..."
    sudo tee /etc/meshx/config.yaml > /dev/null << 'CONFIG_EOF'
node:
  name: "%s"
  role: "%s"
  region: "%s"

health:
  addr: 127.0.0.1:8080

metrics:
  addr: 127.0.0.1:9090

waiting_for_activation: false
enabled: true
CONFIG_EOF
else
    echo "Updating existing config..."
    sudo sed -i 's/waiting_for_activation: true/waiting_for_activation: false/' /etc/meshx/config.yaml || true
    sudo sed -i 's/enabled: false/enabled: true/' /etc/meshx/config.yaml || true
fi

# Check if systemd service exists
echo "Step 6: Checking systemd service..."
if [ ! -f /etc/systemd/system/meshx.service ]; then
    echo "Service file not found, creating it..."
    sudo tee /etc/systemd/system/meshx.service > /dev/null << 'SERVICE_EOF'
[Unit]
Description=MESHX %s Node
Documentation=https://github.com/iRavenIO/MESHX
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
ExecStart=/usr/local/bin/meshx-%s \
    --config /etc/meshx/config.yaml \
    --health 127.0.0.1:8080 \
    --metrics 127.0.0.1:9090
Restart=always
RestartSec=10

# Hardening
NoNewPrivileges=false
ProtectSystem=full
ProtectHome=true

# Logging
StandardOutput=journal
StandardError=journal
SyslogIdentifier=meshx

[Install]
WantedBy=multi-user.target
SERVICE_EOF
    sudo systemctl daemon-reload
fi

# Enable and start the service
echo "Step 7: Starting MESHX service..."
sudo systemctl enable meshx.service
sudo systemctl start meshx.service

# Wait a moment for service to start
sleep 3

# Check service status
echo "Step 8: Verifying service status..."
if sudo systemctl is-active --quiet meshx.service; then
    echo "SUCCESS: MESHX %s service is running"
else
    echo "Service status:"
    sudo systemctl status meshx.service --no-pager || true
    echo "Checking journal logs..."
    sudo journalctl -u meshx --no-pager -n 20 || true
    echo "WARNING: Service may not be running yet, but deployment completed"
fi

echo "=== Deployment Complete ==="
`, string(node.Role), string(node.Role), string(node.Role),
		string(artifactJSON),
		node.Name, string(node.Role), node.Region,
		strings.ToUpper(string(node.Role[:1]))+string(node.Role[1:]), string(node.Role),
		string(node.Role))

	deployCtx, deployCancel := context.WithTimeout(context.Background(), 7*time.Minute)
	defer deployCancel()

	deploySteps := []ssh.ExecStep{
		{
			Name:    "deploy_artifact",
			Command: deployScript,
			Timeout: 6 * time.Minute, // Allow time for cloud-init wait
		},
	}

	var lastOutput string
	var lastError string
	stepResults, err := s.sshClient.ExecuteSteps(deployCtx, node.IPAddress, 22, sshUser, deploySteps, func(sr ssh.StepResult) {
		// Log progress
		log.Printf("[DEPLOY] Step %s: success=%v, output=%s, error=%s", sr.Step, sr.Success, sr.Output, sr.Error)
		lastOutput = sr.Output
		lastError = sr.Error
	})
	if err != nil {
		// Include command output in error for debugging
		errorDetail := err.Error()
		if len(stepResults) > 0 {
			lastResult := stepResults[len(stepResults)-1]
			if lastResult.Output != "" {
				errorDetail += "\n\nCommand output:\n" + lastResult.Output
			}
			if lastResult.Error != "" {
				errorDetail += "\n\nCommand error:\n" + lastResult.Error
			}
		} else if lastOutput != "" || lastError != "" {
			if lastOutput != "" {
				errorDetail += "\n\nCommand output:\n" + lastOutput
			}
			if lastError != "" {
				errorDetail += "\n\nCommand error:\n" + lastError
			}
		}
		s.audit.LogFailure(operator, "DEPLOY_FAILED", "node", node.ID, "Failed to deploy artifact to node", errorDetail)
		s.jsonError(w, "Failed to deploy artifact: "+errorDetail, http.StatusInternalServerError)
		return
	}

	// Step 3: Update node status to active
	s.audit.LogSuccess(operator, "DEPLOY_STEP", "node", node.ID, "Step 3: Activating node")

	if err := s.nodes.TransitionStatus(node.ID, store.NodeStatusActivated); err != nil {
		s.audit.LogFailure(operator, "DEPLOY_ACTIVATION_FAILED", "node", node.ID, "Artifact deployed but failed to activate node", err.Error())
		// Don't fail the request - artifact was deployed successfully
	}

	s.audit.LogSuccess(operator, "DEPLOY_SUCCESS", "node", node.ID,
		fmt.Sprintf("Successfully deployed and activated node %s", node.Name))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":     true,
		"node_id":     node.ID,
		"node_name":   node.Name,
		"node_status": "active",
		"artifact_id": artifact.Certificate.NodeID,
		"message":     "Artifact created, deployed, and node activated successfully",
	})
}

// handleAPIEnrollmentDownload downloads an enrollment artifact.
func (s *Server) handleAPIEnrollmentDownload(w http.ResponseWriter, r *http.Request) {
	// Extract artifact ID from path: /api/enrollment/{id}/download
	path := strings.TrimPrefix(r.URL.Path, "/api/enrollment/")
	path = strings.TrimSuffix(path, "/download")
	artifactID := path

	if artifactID == "" {
		s.jsonError(w, "Artifact ID is required", http.StatusBadRequest)
		return
	}

	jsonBytes, err := s.enrollmentGenerator.GetArtifactJSON(artifactID)
	if err != nil {
		s.jsonError(w, "Artifact not found: "+err.Error(), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"meshx-enrollment-%s.json\"", artifactID[:8]))
	w.Write(jsonBytes)
}

// handleAPINodeArtifacts lists artifacts for a node.
func (s *Server) handleAPINodeArtifacts(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from path: /api/nodes/{id}/artifacts
	path := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	path = strings.TrimSuffix(path, "/artifacts")
	nodeID := path

	if nodeID == "" {
		s.jsonError(w, "Node ID is required", http.StatusBadRequest)
		return
	}

	artifacts, err := s.artifacts.GetByNode(nodeID)
	if err != nil {
		s.jsonError(w, "Failed to get artifacts: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Build response (don't expose payload/signature)
	var result []map[string]interface{}
	for _, a := range artifacts {
		result = append(result, map[string]interface{}{
			"id":          a.ID,
			"type":        a.Type,
			"created_by":  a.CreatedBy,
			"created_at":  a.CreatedAt,
			"expires_at":  a.ExpiresAt,
			"consumed_at": a.ConsumedAt,
			"is_valid":    a.IsValid(),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// handleAPIClientBundleCreate creates an enrollment bundle for a desktop client.
func (s *Server) handleAPIClientBundleCreate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		NodeID         string   `json:"node_id"`
		PIN            string   `json:"pin"`
		Rationale      string   `json:"rationale"`
		ExpiresInDays  int      `json:"expires_in_days"`
		PreferredExits []string `json:"preferred_exits"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	if req.NodeID == "" || req.PIN == "" {
		s.jsonError(w, "node_id and pin are required", http.StatusBadRequest)
		return
	}

	// Get node
	node, err := s.nodes.Get(req.NodeID)
	if err != nil || node == nil {
		s.jsonError(w, "Node not found", http.StatusNotFound)
		return
	}

	// Verify this is a client node
	if node.Role != store.NodeRoleClient {
		s.jsonError(w, "Node is not a client - use regular enrollment for servers", http.StatusBadRequest)
		return
	}

	// Build bundle request
	bundleReq := enrollment.ClientBundleRequest{
		NodeID:         node.ID,
		NodeName:       node.Name,
		Platform:       node.Platform,
		Country:        node.Country,
		Rationale:      req.Rationale,
		Operator:       operator,
		PreferredExits: req.PreferredExits,
	}

	if req.ExpiresInDays > 0 {
		expiresAt := time.Now().AddDate(0, 0, req.ExpiresInDays)
		bundleReq.ExpiresAt = &expiresAt
	}

	// Use default rationale if empty
	if bundleReq.Rationale == "" {
		bundleReq.Rationale = fmt.Sprintf("Client enrollment for %s", node.Name)
	}

	// Create the bundle
	bundle, err := s.enrollmentGenerator.CreateClientBundle(bundleReq, req.PIN)
	if err != nil {
		s.jsonError(w, "Failed to create bundle: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":   true,
		"node_id":   node.ID,
		"node_name": node.Name,
		"seeds":     bundle.Seeds,
		"message":   "Client bundle created successfully. Download and import into the desktop client.",
	})
}

// handleAPIClientBundleDownload downloads a client bundle.
func (s *Server) handleAPIClientBundleDownload(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from path: /api/enrollment/client/{id}/download
	path := strings.TrimPrefix(r.URL.Path, "/api/enrollment/client/")
	path = strings.TrimSuffix(path, "/download")
	nodeID := path

	if nodeID == "" {
		s.jsonError(w, "Node ID is required", http.StatusBadRequest)
		return
	}

	jsonBytes, err := s.enrollmentGenerator.GetClientBundleJSON(nodeID)
	if err != nil {
		s.jsonError(w, "Bundle not found: "+err.Error(), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"meshx-client-%s.json\"", nodeID[:8]))
	w.Write(jsonBytes)
}

// handleAPIProvisionCloud handles the complete cloud provisioning flow.
func (s *Server) handleAPIProvisionCloud(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		ProviderAccountID string   `json:"provider_account_id"`
		Region            string   `json:"region"`
		Size              string   `json:"size"`
		Image             string   `json:"image"`
		Role              string   `json:"role"`
		SSHKeyIDs         []string `json:"ssh_key_ids,omitempty"`
		Tags              []string `json:"tags,omitempty"`
		UserData          string   `json:"user_data,omitempty"`
		BinaryVersion     string   `json:"binary_version,omitempty"` // "dev", "latest", "v1.0.0"
		AutoSeed          bool     `json:"auto_seed"`                // Include this node in client seeds
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Validate required fields
	if req.ProviderAccountID == "" {
		s.jsonError(w, "provider_account_id is required", http.StatusBadRequest)
		return
	}
	if req.Region == "" {
		s.jsonError(w, "region is required", http.StatusBadRequest)
		return
	}
	if req.Size == "" {
		s.jsonError(w, "size is required", http.StatusBadRequest)
		return
	}
	if req.Image == "" {
		s.jsonError(w, "image is required", http.StatusBadRequest)
		return
	}
	if req.Role != "relay" && req.Role != "exit" {
		s.jsonError(w, "role must be 'relay' or 'exit'", http.StatusBadRequest)
		return
	}

	// Get provider account
	account, err := s.providers.Get(req.ProviderAccountID)
	if err != nil || account == nil {
		s.jsonError(w, "Provider account not found", http.StatusNotFound)
		return
	}

	// Generate node name
	nodeName, err := s.namingAllocator.GenerateName(account.Provider, account.Slug, req.Region, store.NodeRole(req.Role))
	if err != nil {
		s.jsonError(w, "Failed to generate node name: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Get credentials
	token, err := s.credentials.GetToken(account.ID)
	if err != nil || token == "" {
		s.jsonError(w, "Provider credentials not found", http.StatusInternalServerError)
		return
	}

	// Create provider instance
	prov, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		s.jsonError(w, "Failed to create provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Generate cloud-init script for native binary deployment
	cloudInitCfg := provider.CloudInitConfig{
		NodeName:      nodeName,
		NodeRole:      req.Role,
		Region:        req.Region,
		BinaryVersion: req.BinaryVersion, // defaults to "latest" if empty
	}

	// If user provided custom cloud-init, merge it with our base script
	var userData string
	if req.UserData != "" {
		userData = provider.GenerateCloudInitWithCustomScript(cloudInitCfg, req.UserData)
	} else {
		userData = provider.GenerateCloudInit(cloudInitCfg)
	}

	// Build server spec
	spec := provider.ServerSpec{
		Name:      nodeName,
		Region:    req.Region,
		Size:      req.Size,
		Image:     req.Image,
		SSHKeyIDs: req.SSHKeyIDs,
		Tags:      append(req.Tags, "meshx", req.Role),
		UserData:  userData,
		IPv6:      true,
	}

	// Use a background context for the long-running operation so it doesn't get
	// cancelled if the HTTP client disconnects
	provisionCtx, provisionCancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer provisionCancel()

	// Create server
	server, err := prov.CreateServer(provisionCtx, spec)
	if err != nil {
		s.audit.LogFailure(operator, "PROVISION_CLOUD", "provider", account.ID,
			fmt.Sprintf("Failed to provision server"), err.Error())
		s.jsonError(w, "Failed to create server: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Wait for server to be active and get IP address (up to 2 minutes)
	activeServer, err := prov.WaitForActive(provisionCtx, server.ID, 2*time.Minute)
	if err != nil {
		s.audit.LogFailure(operator, "PROVISION_CLOUD", "provider", account.ID,
			fmt.Sprintf("Server created but failed to become active"), err.Error())
		s.jsonError(w, "Server created but failed to become active: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Create node registry entry with country enrichment
	countryCode := getCountryForRegion(string(account.Provider), req.Region)
	node := &store.Node{
		Name:              nodeName,
		Role:              store.NodeRole(req.Role),
		Platform:          "server",
		Region:            req.Region,
		Country:           countryCode,
		Provider:          string(account.Provider),
		ProviderID:        activeServer.ID,
		ProviderAccountID: account.ID,
		Status:            store.NodeStatusProvisioned, // Server created, awaiting installation
		IPAddress:         activeServer.IPv4,
		AutoSeed:          req.AutoSeed, // Include in client seeds if checked
	}

	if err := s.nodes.Create(node); err != nil {
		s.audit.LogFailure(operator, "PROVISION_CLOUD", "node", nodeName,
			"Server created but failed to create registry entry", err.Error())
		s.jsonError(w, "Server created but failed to create registry entry: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Log success
	s.audit.LogSuccess(operator, "PROVISION_CLOUD", "node", node.ID,
		fmt.Sprintf("Provisioned %s as %s in %s (auto_seed=%v)", nodeName, req.Role, req.Region, req.AutoSeed))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":   true,
		"node_id":   node.ID,
		"node_name": nodeName,
		"server_id": activeServer.ID,
		"ipv4":      activeServer.IPv4,
		"ipv6":      activeServer.IPv6,
		"status":    node.Status,
		"message":   "Server provisioned with native binary via cloud-init. Ready for enrollment.",
	})
}

// handleAPIProvisionCloudWithActivation handles complete cloud provisioning with auto-activation.
// The flow is:
// 1. FIRST: Create and sign enrollment artifact (YubiKey touch happens NOW)
// 2. Create node record in database
// 3. Provision VM on cloud provider
// 4. Wait for VM and cloud-init to complete
// 5. Deploy pre-signed artifact via SSH
// 6. Start service
// This ensures YubiKey touch happens immediately when user clicks, not after VM provisioning.
func (s *Server) handleAPIProvisionCloudWithActivation(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		ProviderAccountID string   `json:"provider_account_id"`
		Region            string   `json:"region"`
		Size              string   `json:"size"`
		Image             string   `json:"image"`
		Role              string   `json:"role"`
		SSHKeyIDs         []string `json:"ssh_key_ids,omitempty"`
		Tags              []string `json:"tags,omitempty"`
		BinaryVersion     string   `json:"binary_version,omitempty"`
		PIN               string   `json:"pin"`       // YubiKey PIN for signing
		AutoSeed          bool     `json:"auto_seed"` // Include this node in client seeds
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Log request details including binary_version
	log.Printf("[ProvisionWithActivation] Request received from %s (binary_version=%q, auto_seed=%v)", operator, req.BinaryVersion, req.AutoSeed)

	// Validate required fields
	if req.ProviderAccountID == "" || req.Region == "" || req.Size == "" || req.Image == "" {
		s.jsonError(w, "provider_account_id, region, size, and image are required", http.StatusBadRequest)
		return
	}
	if req.Role != "relay" && req.Role != "exit" {
		s.jsonError(w, "role must be 'relay' or 'exit'", http.StatusBadRequest)
		return
	}
	if req.PIN == "" {
		s.jsonError(w, "pin is required for auto-activation", http.StatusBadRequest)
		return
	}

	// Get provider account
	account, err := s.providers.Get(req.ProviderAccountID)
	if err != nil || account == nil {
		s.jsonError(w, "Provider account not found", http.StatusNotFound)
		return
	}

	// Generate node name
	nodeName, err := s.namingAllocator.GenerateName(account.Provider, account.Slug, req.Region, store.NodeRole(req.Role))
	if err != nil {
		s.jsonError(w, "Failed to generate node name: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Get country for region
	countryCode := getCountryForRegion(string(account.Provider), req.Region)

	// STEP 1: Create node record first (we need the ID for the artifact)
	log.Printf("[ProvisionWithActivation] Step 1: Creating node record for %s (auto_seed=%v, binary_version=%s)", nodeName, req.AutoSeed, req.BinaryVersion)
	node := &store.Node{
		Name:              nodeName,
		Role:              store.NodeRole(req.Role),
		Platform:          "server",
		Region:            req.Region,
		Country:           countryCode,
		Provider:          string(account.Provider),
		ProviderAccountID: account.ID,
		Status:            store.NodeStatusNotEnrolled, // Initial state until VM is provisioned
		AutoSeed:          req.AutoSeed,                // Include in client seeds if checked
	}

	if err := s.nodes.Create(node); err != nil {
		s.jsonError(w, "Failed to create node record: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// STEP 2: Create and sign enrollment artifact (YubiKey touch happens NOW)
	log.Printf("[ProvisionWithActivation] Step 2: Creating enrollment artifact - TOUCH YUBIKEY NOW")
	enrollReq := enrollment.EnrollmentRequest{
		NodeID:            node.ID,
		NodeName:          nodeName,
		Role:              node.Role,
		Platform:          "linux",
		Region:            req.Region,
		Country:           countryCode,
		Rationale:         fmt.Sprintf("Auto-activation for cloud-provisioned node %s", nodeName),
		Operator:          operator,
		ProviderAccountID: account.ID,
	}

	artifact, err := s.enrollmentGenerator.CreateEnrollmentArtifact(enrollReq, req.PIN)
	if err != nil {
		// Clean up: delete the node record since artifact creation failed
		s.nodes.Delete(node.ID)
		s.jsonError(w, "Failed to create/sign artifact (YubiKey touch may have timed out): "+err.Error(), http.StatusInternalServerError)
		return
	}
	log.Printf("[ProvisionWithActivation] Artifact created and signed successfully")

	// Serialize artifact for deployment
	artifactJSON, err := json.Marshal(artifact)
	if err != nil {
		s.nodes.Delete(node.ID)
		s.jsonError(w, "Failed to serialize artifact", http.StatusInternalServerError)
		return
	}

	// STEP 3: Get credentials and create provider instance
	log.Printf("[ProvisionWithActivation] Step 3: Provisioning VM on %s", account.Provider)
	token, err := s.credentials.GetToken(account.ID)
	if err != nil || token == "" {
		s.nodes.Delete(node.ID)
		s.jsonError(w, "Provider credentials not found", http.StatusInternalServerError)
		return
	}

	prov, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		s.nodes.Delete(node.ID)
		s.jsonError(w, "Failed to create provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Validate and log binary version
	binaryVersion := req.BinaryVersion
	if binaryVersion == "" {
		log.Printf("[ProvisionWithActivation] WARNING: binary_version was empty, defaulting to 'latest'")
		binaryVersion = "latest"
	}

	// Generate cloud-init script
	cloudInitCfg := provider.CloudInitConfig{
		NodeName:      nodeName,
		NodeRole:      req.Role,
		Region:        req.Region,
		BinaryVersion: binaryVersion, // Use validated version
	}
	userData := provider.GenerateCloudInit(cloudInitCfg)

	// Build server spec
	spec := provider.ServerSpec{
		Name:      nodeName,
		Region:    req.Region,
		Size:      req.Size,
		Image:     req.Image,
		SSHKeyIDs: req.SSHKeyIDs,
		Tags:      append(req.Tags, "meshx", req.Role),
		UserData:  userData,
		IPv6:      true,
	}

	// STEP 4: Create server (this can take 1-2 minutes)
	provisionCtx, provisionCancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer provisionCancel()

	server, err := prov.CreateServer(provisionCtx, spec)
	if err != nil {
		s.nodes.Delete(node.ID)
		s.audit.LogFailure(operator, "PROVISION_CLOUD_WITH_ACTIVATION", "provider", account.ID,
			"Failed to provision server", err.Error())
		s.jsonError(w, "Failed to create server: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Wait for server to be active
	activeServer, err := prov.WaitForActive(provisionCtx, server.ID, 2*time.Minute)
	if err != nil {
		s.nodes.Delete(node.ID)
		s.audit.LogFailure(operator, "PROVISION_CLOUD_WITH_ACTIVATION", "provider", account.ID,
			"Server created but failed to become active", err.Error())
		s.jsonError(w, "Server created but failed to become active: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Update node with server details
	node.ProviderID = activeServer.ID
	node.IPAddress = activeServer.IPv4
	node.Status = store.NodeStatusProvisioned
	if err := s.nodes.Update(node); err != nil {
		log.Printf("[ProvisionWithActivation] Warning: failed to update node: %v", err)
	}

	log.Printf("[ProvisionWithActivation] VM provisioned: %s (%s)", nodeName, activeServer.IPv4)

	// STEP 5: Start background deployment (SSH may take time for cloud-init)
	// We'll return success immediately and let activation continue in background
	go s.completeActivationInBackground(node, artifactJSON, account, operator)

	s.audit.LogSuccess(operator, "PROVISION_CLOUD_WITH_ACTIVATION", "node", node.ID,
		fmt.Sprintf("Provisioned and started activation for %s in %s", nodeName, req.Region))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":   true,
		"node_id":   node.ID,
		"node_name": nodeName,
		"server_id": activeServer.ID,
		"ipv4":      activeServer.IPv4,
		"ipv6":      activeServer.IPv6,
		"status":    "provisioned",
		"message":   "Server provisioned and artifact signed. Background activation in progress.",
	})
}

// completeActivationInBackground handles SSH deployment after VM provisioning.
func (s *Server) completeActivationInBackground(node *store.Node, artifactJSON []byte, account *store.ProviderAccount, operator string) {
	ctx := context.Background()
	log.Printf("[ActivationBG] Starting background activation for %s (%s)", node.Name, node.IPAddress)

	// Get SSH settings
	sshUser := "root"
	if account.SSHUser != "" {
		sshUser = account.SSHUser
	}

	// Set SSH key path from provider account
	if account.SSHKeyPath != "" {
		log.Printf("[ActivationBG] Using SSH key: %s", account.SSHKeyPath)
		s.sshClient.SetKeyPath(account.SSHKeyPath)
	}

	// Wait for SSH to be ready (cloud-init may still be running)
	log.Printf("[ActivationBG] Waiting for SSH on %s@%s", sshUser, node.IPAddress)
	deadline := time.Now().Add(5 * time.Minute)
	sshReady := false
	attempt := 0

	for time.Now().Before(deadline) {
		attempt++
		result, err := s.sshClient.Preflight(ctx, node.IPAddress, 22, sshUser)
		if err == nil && result.Success {
			log.Printf("[ActivationBG] SSH ready on attempt %d", attempt)
			sshReady = true
			break
		}

		// Log the failure reason
		if err != nil {
			log.Printf("[ActivationBG] SSH attempt %d failed: %v", attempt, err)
		} else if result != nil {
			log.Printf("[ActivationBG] SSH attempt %d: success=%v, error=%s", attempt, result.Success, result.Error)
		}

		// Auto-accept host key for new cloud-provisioned nodes
		if result != nil && result.HostKey != nil && !result.HostKey.Known {
			log.Printf("[ActivationBG] Confirming host key for %s", node.IPAddress)
			if err := s.sshClient.ConfirmHostKey(node.IPAddress, result.HostKey.Fingerprint, result.HostKey.KeyType); err == nil {
				log.Printf("[ActivationBG] Host key confirmed, retrying...")
				result2, err2 := s.sshClient.Preflight(ctx, node.IPAddress, 22, sshUser)
				if err2 == nil && result2.Success {
					log.Printf("[ActivationBG] SSH ready after host key confirmation")
					sshReady = true
					break
				}
				if err2 != nil {
					log.Printf("[ActivationBG] Retry after host key failed: %v", err2)
				} else if result2 != nil {
					log.Printf("[ActivationBG] Retry after host key: success=%v, error=%s", result2.Success, result2.Error)
				}
			} else {
				log.Printf("[ActivationBG] Failed to confirm host key: %v", err)
			}
		}

		time.Sleep(10 * time.Second)
	}

	if !sshReady {
		log.Printf("[ActivationBG] SSH timeout for %s", node.Name)
		s.audit.LogFailure(operator, "ACTIVATION_BG", "node", node.ID, "SSH not ready after timeout", "")
		return
	}

	log.Printf("[ActivationBG] SSH ready, waiting for cloud-init")

	// Wait for cloud-init to complete
	deadline = time.Now().Add(3 * time.Minute)
	cloudInitDone := false

	for time.Now().Before(deadline) {
		steps := []ssh.ExecStep{
			{Name: "check_marker", Command: "test -f /var/lib/meshx/.cloud-init-complete && echo 'ready'", Timeout: 10 * time.Second},
		}
		results, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
		if err == nil && len(results) > 0 && results[0].Success && strings.Contains(results[0].Output, "ready") {
			cloudInitDone = true
			break
		}
		time.Sleep(10 * time.Second)
	}

	if !cloudInitDone {
		log.Printf("[ActivationBG] Cloud-init timeout for %s", node.Name)
		s.audit.LogFailure(operator, "ACTIVATION_BG", "node", node.ID, "Cloud-init did not complete", "")
		return
	}

	log.Printf("[ActivationBG] Cloud-init complete, deploying artifact")

	// Get admin public key for node verification
	adminPubKeyHex := s.enrollmentGenerator.GetAdminPublicKeyHex()
	if adminPubKeyHex == "" {
		log.Printf("[ActivationBG] Warning: No admin public key available")
	}

	// Deploy the pre-signed artifact
	artifactStr := strings.ReplaceAll(string(artifactJSON), "'", "'\\''")
	deploySteps := []ssh.ExecStep{
		{
			Name:    "write_artifact",
			Command: fmt.Sprintf("echo '%s' | sudo tee /etc/meshx/enrollment.json > /dev/null", artifactStr),
			Timeout: 30 * time.Second,
		},
		{
			Name:    "set_permissions",
			Command: "sudo chmod 600 /etc/meshx/enrollment.json",
			Timeout: 10 * time.Second,
		},
	}

	// Add admin public key file creation if we have the key
	if adminPubKeyHex != "" {
		deploySteps = append(deploySteps, ssh.ExecStep{
			Name:    "write_admin_pubkey",
			Command: fmt.Sprintf("echo '%s' | sudo tee /etc/meshx/admin.pub > /dev/null && sudo chmod 644 /etc/meshx/admin.pub", adminPubKeyHex),
			Timeout: 10 * time.Second,
		})
	}

	// Continue with remaining steps
	deploySteps = append(deploySteps,
		ssh.ExecStep{
			Name:    "update_config",
			Command: "sudo sed -i 's/waiting_for_activation: true/waiting_for_activation: false/' /etc/meshx/config.yaml && sudo sed -i 's/enabled: false/enabled: true/' /etc/meshx/config.yaml",
			Timeout: 10 * time.Second,
		},
		ssh.ExecStep{
			Name:    "enable_service",
			Command: "sudo systemctl enable meshx",
			Timeout: 30 * time.Second,
		},
		ssh.ExecStep{
			Name:    "start_service",
			Command: "sudo systemctl start meshx",
			Timeout: 30 * time.Second,
		},
	)

	results, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, deploySteps, func(sr ssh.StepResult) {
		log.Printf("[ActivationBG] Step %s: success=%v", sr.Step, sr.Success)
	})

	if err != nil {
		log.Printf("[ActivationBG] Deploy failed: %v", err)
		s.audit.LogFailure(operator, "ACTIVATION_BG", "node", node.ID, "Deployment failed", err.Error())
		return
	}

	for _, r := range results {
		if !r.Success {
			log.Printf("[ActivationBG] Step %s failed: %s", r.Step, r.Error)
			s.audit.LogFailure(operator, "ACTIVATION_BG", "node", node.ID, fmt.Sprintf("Step %s failed", r.Step), r.Error)
			return
		}
	}

	// Update node status
	s.nodes.TransitionStatus(node.ID, store.NodeStatusActivated)
	log.Printf("[ActivationBG] Node %s activated successfully!", node.Name)
	s.audit.LogSuccess(operator, "ACTIVATION_BG", "node", node.ID, fmt.Sprintf("Activated node %s", node.Name))

	// STEP 6: Verify port 4433 is listening (post-start check)
	log.Printf("[ActivationBG] Verifying service is listening on port 4433...")
	time.Sleep(3 * time.Second) // Give service time to bind

	verifySteps := []ssh.ExecStep{
		{
			Name:    "verify_port",
			Command: "ss -tuln | grep ':4433' || echo 'PORT_NOT_LISTENING'",
			Timeout: 10 * time.Second,
		},
	}

	verifyResults, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, verifySteps, nil)
	if err != nil {
		log.Printf("[ActivationBG] Warning: Failed to verify port 4433: %v", err)
	} else if len(verifyResults) > 0 && verifyResults[0].Success {
		if strings.Contains(verifyResults[0].Output, "PORT_NOT_LISTENING") {
			log.Printf("[ActivationBG] WARNING: Port 4433 is NOT listening! Service may not be functioning correctly.")
			log.Printf("[ActivationBG] Check journalctl -u meshx for errors")
			s.audit.LogFailure(operator, "ACTIVATION_BG_VERIFY", "node", node.ID, "Port 4433 not listening after service start", "")
		} else {
			log.Printf("[ActivationBG] Port 4433 is listening: %s", strings.TrimSpace(verifyResults[0].Output))
		}
	}

	// STEP 7: Retrieve and store the node's public key
	// The node generates its own identity key on first start. We need to retrieve
	// the public key so it can be included in client enrollment bundles.
	log.Printf("[ActivationBG] Waiting for node to generate identity...")
	time.Sleep(5 * time.Second) // Give the service time to start and generate key

	// Read the identity key file (ed25519: 64 bytes = 32 byte seed + 32 byte public key)
	// The public key is the last 32 bytes, which we can extract with xxd
	pubKeySteps := []ssh.ExecStep{
		{
			Name:    "read_pubkey",
			Command: "xxd -p /var/lib/meshx/identity.key | tr -d '\\n' | tail -c 64",
			Timeout: 10 * time.Second,
		},
	}

	pubKeyResults, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, pubKeySteps, nil)
	if err != nil {
		log.Printf("[ActivationBG] Failed to read public key: %v", err)
		s.audit.LogFailure(operator, "ACTIVATION_BG_PUBKEY", "node", node.ID, "Failed to read public key", err.Error())
		return
	}

	if len(pubKeyResults) > 0 && pubKeyResults[0].Success {
		pubKeyHex := strings.TrimSpace(pubKeyResults[0].Output)
		if len(pubKeyHex) == 64 {
			log.Printf("[ActivationBG] Retrieved public key: %s...", pubKeyHex[:16])
			if err := s.nodes.UpdatePublicKey(node.ID, pubKeyHex); err != nil {
				log.Printf("[ActivationBG] Failed to store public key: %v", err)
				s.audit.LogFailure(operator, "ACTIVATION_BG_PUBKEY", "node", node.ID, "Failed to store public key", err.Error())
			} else {
				log.Printf("[ActivationBG] Public key stored successfully for node %s", node.Name)
				s.audit.LogSuccess(operator, "ACTIVATION_BG_PUBKEY", "node", node.ID, "Public key retrieved and stored")
			}
		} else {
			log.Printf("[ActivationBG] Invalid public key length: %d (expected 64)", len(pubKeyHex))
			s.audit.LogFailure(operator, "ACTIVATION_BG_PUBKEY", "node", node.ID,
				fmt.Sprintf("Invalid public key length: %d", len(pubKeyHex)), pubKeyHex)
		}
	} else {
		errMsg := ""
		if len(pubKeyResults) > 0 {
			errMsg = pubKeyResults[0].Error
		}
		log.Printf("[ActivationBG] Failed to read public key from node: %s", errMsg)
		s.audit.LogFailure(operator, "ACTIVATION_BG_PUBKEY", "node", node.ID, "Failed to read public key", errMsg)
	}
}

// handleAPINodeReplace creates a replacement node.
func (s *Server) handleAPINodeReplace(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path: /api/nodes/{id}/replace
	path := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	path = strings.TrimSuffix(path, "/replace")
	nodeID := path

	if nodeID == "" {
		s.jsonError(w, "Node ID is required", http.StatusBadRequest)
		return
	}

	// Get original node
	originalNode, err := s.nodes.Get(nodeID)
	if err != nil || originalNode == nil {
		s.jsonError(w, "Node not found", http.StatusNotFound)
		return
	}

	// Check if node has provider info (only cloud nodes can be replaced automatically)
	if originalNode.ProviderAccountID == "" {
		s.jsonError(w, "Only cloud-provisioned nodes can be replaced via API", http.StatusBadRequest)
		return
	}

	var req struct {
		OverrideRegion string `json:"override_region,omitempty"`
		Rationale      string `json:"rationale"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Get provider account
	account, err := s.providers.Get(originalNode.ProviderAccountID)
	if err != nil || account == nil {
		s.jsonError(w, "Provider account not found", http.StatusNotFound)
		return
	}

	// Determine region
	region := originalNode.Region
	if req.OverrideRegion != "" {
		region = req.OverrideRegion
	}

	// Generate new node name
	newName, err := s.namingAllocator.GenerateName(account.Provider, account.Slug, region, originalNode.Role)
	if err != nil {
		s.jsonError(w, "Failed to generate node name: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Get credentials
	token, err := s.credentials.GetToken(account.ID)
	if err != nil || token == "" {
		s.jsonError(w, "Provider credentials not found", http.StatusInternalServerError)
		return
	}

	// Create provider instance
	prov, err := provider.CreateProvider(string(account.Provider), token)
	if err != nil {
		s.jsonError(w, "Failed to create provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Get original server details to copy settings
	originalServer, err := prov.GetServer(r.Context(), originalNode.ProviderID)
	if err != nil {
		// Can't get original server, use defaults
		originalServer = &provider.Server{
			Size:  "s-1vcpu-1gb", // Default size
			Image: "ubuntu-22-04-x64",
		}
	}

	// Build server spec
	spec := provider.ServerSpec{
		Name:   newName,
		Region: region,
		Size:   originalServer.Size,
		Image:  originalServer.Image,
		Tags:   []string{"meshx", string(originalNode.Role), "replacement"},
		IPv6:   true,
	}

	// Create new server
	newServer, err := prov.CreateServer(r.Context(), spec)
	if err != nil {
		s.audit.LogFailure(operator, "NODE_REPLACE", "node", nodeID,
			"Failed to create replacement server", err.Error())
		s.jsonError(w, "Failed to create replacement server: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Create new node entry
	newNode := &store.Node{
		Name:              newName,
		Role:              originalNode.Role,
		Platform:          "server",
		Region:            region,
		Provider:          string(account.Provider),
		ProviderID:        newServer.ID,
		ProviderAccountID: account.ID,
		Status:            store.NodeStatusNotEnrolled,
		IPAddress:         newServer.IPv4,
		Replaces:          originalNode.ID,
	}

	if err := s.nodes.Create(newNode); err != nil {
		s.jsonError(w, "Failed to create replacement node registry entry: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Mark original node as replacement pending
	if err := s.nodes.MarkReplaced(originalNode.ID, newNode.ID); err != nil {
		s.audit.LogFailure(operator, "NODE_REPLACE", "node", originalNode.ID,
			"Failed to mark original node as replaced", err.Error())
	}

	// Log success
	s.audit.LogSuccess(operator, "NODE_REPLACE", "node", originalNode.ID,
		fmt.Sprintf("Created replacement node %s for %s. Rationale: %s", newName, originalNode.Name, req.Rationale))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":          true,
		"new_node_id":      newNode.ID,
		"new_node_name":    newName,
		"original_node_id": originalNode.ID,
		"original_status":  store.NodeStatusReplacementPending,
		"message":          "Replacement node created. Original node marked as replacement_pending. Create enrollment artifact and destroy old node separately.",
	})
}

// handleAPINodeDestroy destroys a cloud server and removes the node.
func (s *Server) handleAPINodeDestroy(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path: /api/nodes/{id}/destroy
	path := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	path = strings.TrimSuffix(path, "/destroy")
	nodeID := path

	if nodeID == "" {
		s.jsonError(w, "Node ID is required", http.StatusBadRequest)
		return
	}

	var req struct {
		Confirm   string `json:"confirm"`
		Rationale string `json:"rationale"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Require explicit confirmation
	if req.Confirm != "DESTROY" {
		s.jsonError(w, "Must confirm with 'DESTROY'", http.StatusBadRequest)
		return
	}

	// Get node
	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		s.jsonError(w, "Node not found", http.StatusNotFound)
		return
	}

	// If node has provider info, destroy the server
	if node.ProviderAccountID != "" && node.ProviderID != "" {
		account, err := s.providers.Get(node.ProviderAccountID)
		if err == nil && account != nil {
			token, err := s.credentials.GetToken(account.ID)
			if err == nil && token != "" {
				prov, err := provider.CreateProvider(string(account.Provider), token)
				if err == nil {
					if err := prov.DeleteServer(r.Context(), node.ProviderID); err != nil {
						s.audit.LogFailure(operator, "NODE_DESTROY", "node", nodeID,
							"Failed to delete cloud server", err.Error())
					}
				}
			}
		}
	}

	// Delete artifacts
	s.artifacts.DeleteByNode(nodeID)

	// Delete node
	if err := s.nodes.Delete(nodeID); err != nil {
		s.jsonError(w, "Failed to delete node: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Log success
	s.audit.LogSuccess(operator, "NODE_DESTROY", "node", nodeID,
		fmt.Sprintf("Destroyed node %s. Rationale: %s", node.Name, req.Rationale))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Node %s has been destroyed", node.Name),
	})
}

// handleAPINodeRevoke revokes a node's authorization.
func (s *Server) handleAPINodeRevoke(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path: /api/nodes/{id}/revoke
	path := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	path = strings.TrimSuffix(path, "/revoke")
	nodeID := path

	if nodeID == "" {
		s.jsonError(w, "Node ID is required", http.StatusBadRequest)
		return
	}

	// Get node
	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		s.jsonError(w, "Node not found", http.StatusNotFound)
		return
	}

	// Check if node can be revoked (must be in activated or connected state)
	if !store.CanTransition(node.Status, store.NodeStatusRevoked) {
		s.jsonError(w, fmt.Sprintf("Cannot revoke node in status '%s'", node.Status), http.StatusBadRequest)
		return
	}

	// Transition to revoked state
	if err := s.nodes.TransitionStatus(nodeID, store.NodeStatusRevoked); err != nil {
		s.jsonError(w, "Failed to revoke node: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Delete any valid artifacts for this node (they are no longer usable)
	s.artifacts.DeleteByNode(nodeID)

	// Log success
	s.audit.LogSuccess(operator, "NODE_REVOKE", "node", nodeID,
		fmt.Sprintf("Revoked node %s", node.Name))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Node %s has been revoked", node.Name),
	})
}

// handleAPINodeStatusUpdate updates a node's status.
func (s *Server) handleAPINodeStatusUpdate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract node ID from path: /api/nodes/{id}/status
	path := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	path = strings.TrimSuffix(path, "/status")
	nodeID := path

	if nodeID == "" {
		s.jsonError(w, "Node ID is required", http.StatusBadRequest)
		return
	}

	var req struct {
		Status string `json:"status"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	newStatus := store.NodeStatus(req.Status)

	// Get node
	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		s.jsonError(w, "Node not found", http.StatusNotFound)
		return
	}

	// Check if transition is valid
	if !store.CanTransition(node.Status, newStatus) {
		s.jsonError(w, fmt.Sprintf("Cannot transition from '%s' to '%s'", node.Status, newStatus), http.StatusBadRequest)
		return
	}

	// Update status
	if err := s.nodes.TransitionStatus(nodeID, newStatus); err != nil {
		s.jsonError(w, "Failed to update status: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Log success
	s.audit.LogSuccess(operator, "NODE_STATUS_UPDATE", "node", nodeID,
		fmt.Sprintf("Updated node %s status: %s -> %s", node.Name, node.Status, newStatus))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Node %s status updated to %s", node.Name, newStatus),
	})
}

// jsonError sends a JSON error response.
func (s *Server) jsonError(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": false,
		"error":   message,
	})
}

// handleNotFound handles 404 Not Found responses.
func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	if wantsJSON(r) {
		jsonResponse(w, http.StatusNotFound, map[string]interface{}{
			"success": false,
			"error":   "Not Found",
			"path":    r.URL.Path,
		})
		return
	}
	renderErrorPage(w, http.StatusNotFound, "Page Not Found",
		"The requested page could not be found.",
		"Path: "+r.URL.Path, "/")
}

// handleMethodNotAllowed handles 405 Method Not Allowed responses.
func (s *Server) handleMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	if wantsJSON(r) {
		jsonResponse(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"success": false,
			"error":   "Method Not Allowed",
			"method":  r.Method,
			"path":    r.URL.Path,
		})
		return
	}
	renderErrorPage(w, http.StatusMethodNotAllowed, "Method Not Allowed",
		"This action requires a different HTTP method.",
		"Method "+r.Method+" is not allowed for "+r.URL.Path+".\nThis route may require a form submission (POST) rather than direct URL access (GET).",
		"/")
}

// =============================================================================
// Map Handlers
// =============================================================================

// MapNode represents a node for the world map view.
type MapNode struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Role            string  `json:"role"`
	Status          string  `json:"status"`
	Provider        string  `json:"provider,omitempty"`
	Region          string  `json:"region,omitempty"`
	CountryISO      string  `json:"country_iso"`
	CountryName     string  `json:"country_name"`
	Lat             float64 `json:"lat"`
	Lng             float64 `json:"lng"`
	LocationUnknown bool    `json:"location_unknown"`
	IPAddress       string  `json:"ip_address,omitempty"`
	GroupID         string  `json:"group_id,omitempty"`
}

// handleAPIMapNodes returns nodes formatted for the world map.
func (s *Server) handleAPIMapNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		s.jsonError(w, "Failed to list nodes", http.StatusInternalServerError)
		return
	}

	mapNodes := make([]MapNode, 0, len(nodes))
	for _, n := range nodes {
		mn := MapNode{
			ID:        n.ID,
			Name:      n.Name,
			Role:      string(n.Role),
			Status:    string(n.Status),
			Provider:  n.Provider,
			Region:    n.Region,
			IPAddress: n.IPAddress,
			GroupID:   n.GroupID,
		}

		// Use region mapping to get country and coordinates
		if n.Provider != "" && n.Region != "" {
			info := region.GetRegionInfo(n.Provider, n.Region)
			if info != nil {
				mn.CountryISO = info.Country.Code
				mn.CountryName = info.Country.Name
				mn.Lat = info.Coordinates.Lat
				mn.Lng = info.Coordinates.Lng
				mn.LocationUnknown = false
			} else {
				mn.LocationUnknown = true
				mn.CountryISO = ""
				mn.CountryName = "Unknown"
			}
		} else if n.Country != "" {
			// Use stored country if available
			mn.CountryISO = n.Country
			mn.LocationUnknown = true // No precise coordinates
		} else {
			mn.LocationUnknown = true
			mn.CountryISO = ""
			mn.CountryName = "Unknown"
		}

		mapNodes = append(mapNodes, mn)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"nodes": mapNodes,
		"total": len(mapNodes),
	})
}

// =============================================================================
// Cleanup Handlers
// =============================================================================

// handleCleanupPage shows the cleanup and migration page.
func (s *Server) handleCleanupPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Perform initial scan
	result, err := s.cleanupScanner.Scan()
	if err != nil {
		log.Printf("Cleanup scan error: %v", err)
	}

	data := map[string]interface{}{
		"ScanResult": result,
	}

	s.renderPageWithFlash(w, r, "pages/cleanup", web.PageData{
		Title:     "Cleanup & Migration",
		Operator:  operator,
		ActiveNav: "settings",
		Theme:     "dark",
		Data:      data,
	})
}

// handleAPICleanupScan performs a fresh scan for legacy items.
func (s *Server) handleAPICleanupScan(w http.ResponseWriter, r *http.Request) {
	result, err := s.cleanupScanner.Scan()
	if err != nil {
		s.jsonError(w, "Scan failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"result":  result,
	})
}

// handleAPICleanupArchive creates a backup of an item.
func (s *Server) handleAPICleanupArchive(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		ItemID string `json:"item_id"`
		Path   string `json:"path"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Create backup directory
	backupDir := filepath.Join(s.config.DataDir, "backups")

	item := &cleanup.Item{
		ID:   req.ItemID,
		Path: req.Path,
	}

	archivePath, err := cleanup.Archive(item, backupDir)
	if err != nil {
		s.audit.LogFailure(operator, "cleanup_archive", "cleanup", req.Path, "failed to archive", err.Error())
		s.jsonError(w, "Archive failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	s.audit.LogSuccess(operator, "cleanup_archive", "cleanup", req.Path, "archived to "+archivePath)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":      true,
		"archive_path": archivePath,
	})
}

// handleAPICleanupDelete deletes an item.
func (s *Server) handleAPICleanupDelete(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		ItemID       string `json:"item_id"`
		Path         string `json:"path"`
		Type         string `json:"type"`
		Confirm      string `json:"confirm"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Require confirmation
	if req.Confirm != "DELETE" {
		s.jsonError(w, "Must confirm with 'DELETE'", http.StatusBadRequest)
		return
	}

	item := &cleanup.Item{
		ID:   req.ItemID,
		Path: req.Path,
		Type: cleanup.ItemType(req.Type),
	}

	if err := cleanup.Delete(item); err != nil {
		s.audit.LogFailure(operator, "cleanup_delete", "cleanup", req.Path, "failed to delete", err.Error())
		s.jsonError(w, "Delete failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	s.audit.LogSuccess(operator, "cleanup_delete", "cleanup", req.Path, "deleted legacy item")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Item deleted successfully",
	})
}

// =============================================================================
// Region Helpers
// =============================================================================

// getCountryForRegion returns the country code for a provider region.
func getCountryForRegion(providerType, regionSlug string) string {
	return region.GetCountryCode(providerType, regionSlug)
}
