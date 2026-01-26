package observability

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

// EndpointConfig configures the observability endpoint
type EndpointConfig struct {
	Enabled bool
	Address string // e.g., "0.0.0.0:9443"

	// Authentication
	AuthType           string   // "mtls" or "bearer"
	AllowedAdminKeys   []string // SHA256 fingerprints or bearer tokens
	TLSCert            string   // Path to TLS cert
	TLSKey             string   // Path to TLS key
	RequireClientCerts bool     // For mTLS

	// Rate limiting
	RateLimitPerAdmin time.Duration // Default 1 minute

	// Report generation
	MaxWindowDuration time.Duration // Default 10 minutes
}

// DefaultEndpointConfig returns default configuration
func DefaultEndpointConfig() EndpointConfig {
	return EndpointConfig{
		Enabled:            false, // Disabled by default
		Address:            "0.0.0.0:9443",
		AuthType:           "mtls",
		AllowedAdminKeys:   []string{},
		RequireClientCerts: true,
		RateLimitPerAdmin:  1 * time.Minute,
		MaxWindowDuration:  10 * time.Minute,
	}
}

// ObservabilityEndpoint serves presence reports to authenticated Admins
type ObservabilityEndpoint struct {
	cfg       EndpointConfig
	store     *PresenceStore
	generator *ReportGenerator

	// Rate limiting
	rateLimiter map[string]time.Time // adminID -> last request time
	rateMu      sync.Mutex

	server *http.Server
	stopCh chan struct{}
	wg     sync.WaitGroup
}

// NewObservabilityEndpoint creates a new endpoint
func NewObservabilityEndpoint(cfg EndpointConfig, store *PresenceStore, exitID [32]byte, privateKey ed25519.PrivateKey) *ObservabilityEndpoint {
	generatorCfg := DefaultReportGeneratorConfig()
	generatorCfg.MaxWindowDuration = cfg.MaxWindowDuration

	return &ObservabilityEndpoint{
		cfg:         cfg,
		store:       store,
		generator:   NewReportGenerator(exitID, privateKey, generatorCfg),
		rateLimiter: make(map[string]time.Time),
		stopCh:      make(chan struct{}),
	}
}

// Start starts the HTTPS server
func (oe *ObservabilityEndpoint) Start() error {
	if !oe.cfg.Enabled {
		return fmt.Errorf("observability endpoint is disabled")
	}

	// Set up TLS config
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS13,
	}

	if oe.cfg.AuthType == "mtls" && oe.cfg.RequireClientCerts {
		tlsConfig.ClientAuth = tls.RequireAndVerifyClientCert
	}

	// Create HTTP handler
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/observability/presence", oe.handlePresenceRequest)
	mux.HandleFunc("/health", oe.handleHealth)

	// Create server
	oe.server = &http.Server{
		Addr:      oe.cfg.Address,
		Handler:   oe.authMiddleware(mux),
		TLSConfig: tlsConfig,
		// Timeouts to prevent resource exhaustion
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Start server in background
	oe.wg.Add(1)
	go func() {
		defer oe.wg.Done()

		if err := oe.server.ListenAndServeTLS(oe.cfg.TLSCert, oe.cfg.TLSKey); err != nil && err != http.ErrServerClosed {
			// Log error (in production, use proper logger)
			fmt.Printf("observability endpoint error: %v\n", err)
		}
	}()

	return nil
}

// Stop gracefully shuts down the endpoint
func (oe *ObservabilityEndpoint) Stop() error {
	if oe.server == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := oe.server.Shutdown(ctx); err != nil {
		return fmt.Errorf("failed to shutdown endpoint: %w", err)
	}

	close(oe.stopCh)
	oe.wg.Wait()

	return nil
}

// authMiddleware enforces authentication
func (oe *ObservabilityEndpoint) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Health check endpoint is unauthenticated
		if r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}

		var adminID string
		var authenticated bool

		switch oe.cfg.AuthType {
		case "mtls":
			adminID, authenticated = oe.authenticateMTLS(r)
		case "bearer":
			adminID, authenticated = oe.authenticateBearer(r)
		default:
			oe.errorResponse(w, http.StatusInternalServerError, "INVALID_CONFIG", "unknown auth type")
			return
		}

		if !authenticated {
			oe.errorResponse(w, http.StatusForbidden, "UNAUTHORIZED", "admin not authorized")
			return
		}

		// Check rate limit
		if !oe.checkRateLimit(adminID) {
			oe.errorResponse(w, http.StatusTooManyRequests, "RATE_LIMITED", "rate limit exceeded")
			return
		}

		// Store adminID in context
		ctx := context.WithValue(r.Context(), "adminID", adminID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// authenticateMTLS authenticates via mTLS certificate fingerprint
func (oe *ObservabilityEndpoint) authenticateMTLS(r *http.Request) (string, bool) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return "", false
	}

	// Get client cert fingerprint (SHA-256)
	cert := r.TLS.PeerCertificates[0]
	fingerprint := sha256.Sum256(cert.Raw)
	fpHex := "sha256:" + hex.EncodeToString(fingerprint[:])

	// Check if fingerprint is in allowed list
	for _, allowed := range oe.cfg.AllowedAdminKeys {
		if allowed == fpHex {
			return fpHex, true
		}
	}

	return "", false
}

// authenticateBearer authenticates via bearer token
func (oe *ObservabilityEndpoint) authenticateBearer(r *http.Request) (string, bool) {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		return "", false
	}

	// Extract bearer token
	const prefix = "Bearer "
	if len(authHeader) < len(prefix) || authHeader[:len(prefix)] != prefix {
		return "", false
	}

	token := authHeader[len(prefix):]

	// Check if token is in allowed list (constant-time comparison)
	for _, allowed := range oe.cfg.AllowedAdminKeys {
		if subtle.ConstantTimeCompare([]byte(token), []byte(allowed)) == 1 {
			// Use SHA256 of token as adminID
			hash := sha256.Sum256([]byte(token))
			return hex.EncodeToString(hash[:]), true
		}
	}

	return "", false
}

// checkRateLimit enforces rate limiting per admin
func (oe *ObservabilityEndpoint) checkRateLimit(adminID string) bool {
	oe.rateMu.Lock()
	defer oe.rateMu.Unlock()

	now := time.Now()

	// Check last request time
	if lastReq, exists := oe.rateLimiter[adminID]; exists {
		if now.Sub(lastReq) < oe.cfg.RateLimitPerAdmin {
			return false // Rate limited
		}
	}

	// Update last request time
	oe.rateLimiter[adminID] = now

	// Cleanup old entries (older than 2x rate limit window)
	cutoff := now.Add(-2 * oe.cfg.RateLimitPerAdmin)
	for id, lastReq := range oe.rateLimiter {
		if lastReq.Before(cutoff) {
			delete(oe.rateLimiter, id)
		}
	}

	return true
}

// handlePresenceRequest handles presence report requests
func (oe *ObservabilityEndpoint) handlePresenceRequest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		oe.errorResponse(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "only GET is supported")
		return
	}

	// Generate report from store
	report, err := oe.generator.GenerateReport(oe.store)
	if err != nil {
		oe.errorResponse(w, http.StatusInternalServerError, "GENERATION_FAILED", fmt.Sprintf("failed to generate report: %v", err))
		return
	}

	// Create response
	response := &proto.PresenceReportResponse{
		Result: &proto.PresenceReportResponse_Report{
			Report: report,
		},
	}

	// Marshal to JSON
	opts := protojson.MarshalOptions{
		UseProtoNames:   true,
		EmitUnpopulated: false,
		Indent:          "  ",
	}

	jsonData, err := opts.Marshal(response)
	if err != nil {
		oe.errorResponse(w, http.StatusInternalServerError, "MARSHAL_FAILED", "failed to marshal response")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(jsonData)
}

// handleHealth handles health check requests (unauthenticated)
func (oe *ObservabilityEndpoint) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !oe.cfg.Enabled {
		oe.errorResponse(w, http.StatusServiceUnavailable, "DISABLED", "observability is disabled")
		return
	}

	// Get stats from store
	stats := oe.store.GetStats()

	health := map[string]interface{}{
		"status":         "healthy",
		"enabled":        true,
		"total_entries":  stats.TotalEntries,
		"within_window":  stats.WithinWindow,
		"memory_estimate": stats.MemoryEstimate,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(health)
}

// errorResponse sends an error response
func (oe *ObservabilityEndpoint) errorResponse(w http.ResponseWriter, statusCode int, errorCode, message string) {
	response := &proto.PresenceReportResponse{
		Result: &proto.PresenceReportResponse_Error{
			Error: &proto.ErrorResponse{
				ErrorCode: errorCode,
				Message:   message,
			},
		},
	}

	opts := protojson.MarshalOptions{
		UseProtoNames:   true,
		EmitUnpopulated: false,
	}

	jsonData, _ := opts.Marshal(response)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	w.Write(jsonData)
}
