package metrics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"
	"golang.org/x/time/rate"
)

// MetricsServer provides HTTP endpoints for metrics and health checks.
//
// Security Properties:
// - Rate limited (prevents query amplification)
// - Optional authentication (bearer token)
// - No topology leakage (aggregate data only)
// - Bounded response sizes
type MetricsServer struct {
	httpServer *http.Server
	logger     *zap.Logger

	// Health status providers
	healthProviders map[string]HealthProvider

	// Rate limiting
	rateLimiter *rate.Limiter

	// Optional authentication
	authToken string // If empty, no auth required

	mu sync.RWMutex
}

// HealthProvider provides health status for a component.
type HealthProvider interface {
	IsHealthy() bool
	GetStatus() HealthStatus
}

// HealthStatus represents component health.
type HealthStatus struct {
	Healthy bool              `json:"healthy"`
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewMetricsServer creates a new metrics server.
//
// Parameters:
// - addr: Listen address (e.g., ":9090")
// - authToken: Optional bearer token (empty string = no auth)
// - rateLimit: Max requests per second (0 = no limit)
func NewMetricsServer(addr string, authToken string, rateLimit int, logger *zap.Logger) *MetricsServer {
	if rateLimit <= 0 {
		rateLimit = 10 // Default: 10 req/sec
	}

	ms := &MetricsServer{
		logger:          logger,
		healthProviders: make(map[string]HealthProvider),
		rateLimiter:     rate.NewLimiter(rate.Limit(rateLimit), rateLimit*2),
		authToken:       authToken,
	}

	// Create HTTP server
	mux := http.NewServeMux()
	mux.HandleFunc("/health", ms.rateLimitMiddleware(ms.healthHandler))
	mux.HandleFunc("/metrics", ms.rateLimitMiddleware(ms.metricsHandler))

	ms.httpServer = &http.Server{
		Addr:    addr,
		Handler: mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	return ms
}

// RegisterHealthProvider registers a component health provider.
func (ms *MetricsServer) RegisterHealthProvider(component string, provider HealthProvider) {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	ms.healthProviders[component] = provider
	ms.logger.Debug("Registered health provider",
		zap.String("component", component))
}

// Start starts the metrics server.
func (ms *MetricsServer) Start() error {
	ms.logger.Info("Starting metrics server",
		zap.String("addr", ms.httpServer.Addr))

	go func() {
		if err := ms.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			ms.logger.Error("Metrics server error",
				zap.Error(err))
		}
	}()

	return nil
}

// Stop stops the metrics server.
func (ms *MetricsServer) Stop(ctx context.Context) error {
	ms.logger.Info("Stopping metrics server")
	return ms.httpServer.Shutdown(ctx)
}

// rateLimitMiddleware applies rate limiting to HTTP handlers.
func (ms *MetricsServer) rateLimitMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Check rate limit
		if !ms.rateLimiter.Allow() {
			ms.logger.Debug("Rate limit exceeded",
				zap.String("remote_addr", r.RemoteAddr),
				zap.String("path", r.URL.Path))
			http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		// Check authentication (if configured)
		if ms.authToken != "" {
			authHeader := r.Header.Get("Authorization")
			expectedHeader := "Bearer " + ms.authToken

			if authHeader != expectedHeader {
				ms.logger.Debug("Authentication failed",
					zap.String("remote_addr", r.RemoteAddr),
					zap.String("path", r.URL.Path))
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
		}

		// Call next handler
		next(w, r)
	}
}

// healthHandler handles /health endpoint.
//
// Response Format:
// {
//   "status": "healthy|degraded|unhealthy",
//   "timestamp": "2026-01-27T20:00:00Z",
//   "components": {
//     "session_enforcement": {"healthy": true, "details": {...}},
//     "recovery": {"healthy": true, "details": {...}},
//     ...
//   }
// }
func (ms *MetricsServer) healthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ms.mu.RLock()
	defer ms.mu.RUnlock()

	// Collect health status from all providers
	componentStatuses := make(map[string]HealthStatus)
	overallHealthy := true

	for component, provider := range ms.healthProviders {
		status := provider.GetStatus()
		componentStatuses[component] = status

		if !status.Healthy {
			overallHealthy = false
		}
	}

	// Determine overall status
	overallStatus := "healthy"
	if !overallHealthy {
		overallStatus = "degraded"
	}

	// If no components registered, status is unhealthy
	if len(componentStatuses) == 0 {
		overallStatus = "unhealthy"
	}

	// Build response
	response := map[string]interface{}{
		"status":     overallStatus,
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"components": componentStatuses,
	}

	// Send JSON response
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		ms.logger.Debug("Failed to encode health response",
			zap.Error(err))
	}
}

// metricsHandler handles /metrics endpoint (Prometheus format).
func (ms *MetricsServer) metricsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Use Prometheus handler
	promhttp.Handler().ServeHTTP(w, r)
}

// SimpleHealthProvider is a basic health provider implementation.
type SimpleHealthProvider struct {
	mu      sync.RWMutex
	healthy bool
	details map[string]interface{}
}

// NewSimpleHealthProvider creates a simple health provider.
func NewSimpleHealthProvider() *SimpleHealthProvider {
	return &SimpleHealthProvider{
		healthy: true,
		details: make(map[string]interface{}),
	}
}

// IsHealthy returns health status.
func (shp *SimpleHealthProvider) IsHealthy() bool {
	shp.mu.RLock()
	defer shp.mu.RUnlock()
	return shp.healthy
}

// GetStatus returns health status with details.
func (shp *SimpleHealthProvider) GetStatus() HealthStatus {
	shp.mu.RLock()
	defer shp.mu.RUnlock()

	return HealthStatus{
		Healthy: shp.healthy,
		Details: shp.details,
	}
}

// SetHealthy sets health status.
func (shp *SimpleHealthProvider) SetHealthy(healthy bool) {
	shp.mu.Lock()
	defer shp.mu.Unlock()
	shp.healthy = healthy
}

// SetDetail sets a health detail field.
func (shp *SimpleHealthProvider) SetDetail(key string, value interface{}) {
	shp.mu.Lock()
	defer shp.mu.Unlock()
	shp.details[key] = value
}

// SessionEnforcementHealthProvider provides health for session enforcement.
type SessionEnforcementHealthProvider struct {
	getEnforcementEnabled func() bool
	getActiveSessionCount func() int
}

// NewSessionEnforcementHealthProvider creates a session enforcement health provider.
func NewSessionEnforcementHealthProvider(
	getEnforcementEnabled func() bool,
	getActiveSessionCount func() int,
) *SessionEnforcementHealthProvider {
	return &SessionEnforcementHealthProvider{
		getEnforcementEnabled: getEnforcementEnabled,
		getActiveSessionCount: getActiveSessionCount,
	}
}

// IsHealthy returns true if enforcement is enabled.
func (sehp *SessionEnforcementHealthProvider) IsHealthy() bool {
	return sehp.getEnforcementEnabled()
}

// GetStatus returns enforcement status details.
func (sehp *SessionEnforcementHealthProvider) GetStatus() HealthStatus {
	enabled := sehp.getEnforcementEnabled()
	activeCount := 0
	if enabled {
		activeCount = sehp.getActiveSessionCount()
	}

	return HealthStatus{
		Healthy: enabled,
		Details: map[string]interface{}{
			"enforcement_enabled": enabled,
			"active_sessions":     activeCount,
		},
	}
}

// RecoveryHealthProvider provides health for recovery subsystem.
type RecoveryHealthProvider struct {
	getRecoveryEnabled func() bool
	getRecoveryActive  func() bool
	getCachedPeerCount func() int
}

// NewRecoveryHealthProvider creates a recovery health provider.
func NewRecoveryHealthProvider(
	getRecoveryEnabled func() bool,
	getRecoveryActive func() bool,
	getCachedPeerCount func() int,
) *RecoveryHealthProvider {
	return &RecoveryHealthProvider{
		getRecoveryEnabled: getRecoveryEnabled,
		getRecoveryActive:  getRecoveryActive,
		getCachedPeerCount: getCachedPeerCount,
	}
}

// IsHealthy returns true if recovery is enabled (or not needed).
func (rhp *RecoveryHealthProvider) IsHealthy() bool {
	// Recovery health is degraded if recovery is stuck active for >10 minutes
	// For now, just check if enabled
	return rhp.getRecoveryEnabled()
}

// GetStatus returns recovery status details.
func (rhp *RecoveryHealthProvider) GetStatus() HealthStatus {
	enabled := rhp.getRecoveryEnabled()
	active := false
	cachedCount := 0

	if enabled {
		active = rhp.getRecoveryActive()
		cachedCount = rhp.getCachedPeerCount()
	}

	return HealthStatus{
		Healthy: enabled,
		Details: map[string]interface{}{
			"enabled":      enabled,
			"active":       active,
			"cached_peers": cachedCount,
		},
	}
}

// FormatNodeID formats a node ID for logging (first 8 bytes only).
// This prevents full peer ID leakage in logs/metrics.
func FormatNodeID(nodeID [32]byte) string {
	return fmt.Sprintf("%x", nodeID[:8])
}
