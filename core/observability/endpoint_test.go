package observability

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestEndpoint_HandlePresenceRequest_Success(t *testing.T) {
	// Generate test keys
	exitPub, exitPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	var exitID [32]byte
	copy(exitID[:], exitPub[:32])

	// Create store with test data
	cfg := DefaultPresenceStoreConfig()
	ps := NewPresenceStore(cfg)
	defer ps.Close()

	nodeID := NodeID{0x01}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	// Create endpoint
	endpointCfg := EndpointConfig{
		Enabled:            true,
		AuthType:           "bearer",
		AllowedAdminKeys:   []string{"test-token"},
		RateLimitPerAdmin:  1 * time.Minute,
		MaxWindowDuration:  10 * time.Minute,
	}

	endpoint := NewObservabilityEndpoint(endpointCfg, ps, exitID, exitPriv)

	// Create test request
	req := httptest.NewRequest(http.MethodGet, "/api/v1/observability/presence", nil)
	req.Header.Set("Authorization", "Bearer test-token")

	// Create response recorder
	w := httptest.NewRecorder()

	// Handle request
	endpoint.handlePresenceRequest(w, req)

	// Check response
	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Parse response
	var response proto.PresenceReportResponse
	body, _ := io.ReadAll(w.Body)
	if err := protojson.Unmarshal(body, &response); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	report := response.GetReport()
	if report == nil {
		t.Fatal("expected report, got error")
	}

	if len(report.Nodes) != 1 {
		t.Errorf("expected 1 node, got %d", len(report.Nodes))
	}

	// Verify signature
	if err := VerifyReport(report, exitPub); err != nil {
		t.Errorf("signature verification failed: %v", err)
	}
}

func TestEndpoint_AuthMiddleware_BearerSuccess(t *testing.T) {
	cfg := EndpointConfig{
		Enabled:           true,
		AuthType:          "bearer",
		AllowedAdminKeys:  []string{"valid-token"},
		RateLimitPerAdmin: 1 * time.Minute,
	}

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	var exitID [32]byte
	_, exitPriv, _ := ed25519.GenerateKey(nil)

	endpoint := NewObservabilityEndpoint(cfg, ps, exitID, exitPriv)

	// Create test handler
	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("authenticated"))
	})

	// Wrap with auth middleware
	handler := endpoint.authMiddleware(testHandler)

	// Test valid token
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer valid-token")

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
}

func TestEndpoint_AuthMiddleware_BearerFailure(t *testing.T) {
	cfg := EndpointConfig{
		Enabled:           true,
		AuthType:          "bearer",
		AllowedAdminKeys:  []string{"valid-token"},
		RateLimitPerAdmin: 1 * time.Minute,
	}

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	var exitID [32]byte
	_, exitPriv, _ := ed25519.GenerateKey(nil)

	endpoint := NewObservabilityEndpoint(cfg, ps, exitID, exitPriv)

	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := endpoint.authMiddleware(testHandler)

	// Test invalid token
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer invalid-token")

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403, got %d", w.Code)
	}
}

func TestEndpoint_AuthMiddleware_NoToken(t *testing.T) {
	cfg := EndpointConfig{
		Enabled:           true,
		AuthType:          "bearer",
		AllowedAdminKeys:  []string{"valid-token"},
		RateLimitPerAdmin: 1 * time.Minute,
	}

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	var exitID [32]byte
	_, exitPriv, _ := ed25519.GenerateKey(nil)

	endpoint := NewObservabilityEndpoint(cfg, ps, exitID, exitPriv)

	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := endpoint.authMiddleware(testHandler)

	// Test no auth header
	req := httptest.NewRequest(http.MethodGet, "/test", nil)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403, got %d", w.Code)
	}
}

func TestEndpoint_RateLimit(t *testing.T) {
	cfg := EndpointConfig{
		Enabled:           true,
		AuthType:          "bearer",
		AllowedAdminKeys:  []string{"test-token"},
		RateLimitPerAdmin: 100 * time.Millisecond, // Short for testing
	}

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	var exitID [32]byte
	_, exitPriv, _ := ed25519.GenerateKey(nil)

	endpoint := NewObservabilityEndpoint(cfg, ps, exitID, exitPriv)

	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := endpoint.authMiddleware(testHandler)

	// First request should succeed
	req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req1.Header.Set("Authorization", "Bearer test-token")

	w1 := httptest.NewRecorder()
	handler.ServeHTTP(w1, req1)

	if w1.Code != http.StatusOK {
		t.Errorf("first request: expected status 200, got %d", w1.Code)
	}

	// Second request immediately should be rate limited
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.Header.Set("Authorization", "Bearer test-token")

	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)

	if w2.Code != http.StatusTooManyRequests {
		t.Errorf("second request: expected status 429, got %d", w2.Code)
	}

	// Wait for rate limit window
	time.Sleep(150 * time.Millisecond)

	// Third request should succeed
	req3 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req3.Header.Set("Authorization", "Bearer test-token")

	w3 := httptest.NewRecorder()
	handler.ServeHTTP(w3, req3)

	if w3.Code != http.StatusOK {
		t.Errorf("third request: expected status 200, got %d", w3.Code)
	}
}

func TestEndpoint_HandleHealth(t *testing.T) {
	cfg := EndpointConfig{
		Enabled: true,
	}

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	// Add some test data
	nodeID := NodeID{0x01}
	ps.RecordPresence(nodeID, RoleClient, "us-west", 50, 0.5)

	var exitID [32]byte
	_, exitPriv, _ := ed25519.GenerateKey(nil)

	endpoint := NewObservabilityEndpoint(cfg, ps, exitID, exitPriv)

	// Create test request (no auth required for health)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()

	endpoint.handleHealth(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Parse response
	var health map[string]interface{}
	body, _ := io.ReadAll(w.Body)
	if err := json.Unmarshal(body, &health); err != nil {
		t.Fatalf("failed to unmarshal health response: %v", err)
	}

	if status := health["status"]; status != "healthy" {
		t.Errorf("expected status 'healthy', got %v", status)
	}

	if enabled := health["enabled"]; enabled != true {
		t.Errorf("expected enabled true, got %v", enabled)
	}
}

func TestEndpoint_HandleHealth_Disabled(t *testing.T) {
	cfg := EndpointConfig{
		Enabled: false, // Disabled
	}

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	var exitID [32]byte
	_, exitPriv, _ := ed25519.GenerateKey(nil)

	endpoint := NewObservabilityEndpoint(cfg, ps, exitID, exitPriv)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()

	endpoint.handleHealth(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503, got %d", w.Code)
	}
}

func TestEndpoint_AuthenticateMTLS(t *testing.T) {
	// Generate test certificate
	cert, err := tls.LoadX509KeyPair("testdata/test-cert.pem", "testdata/test-key.pem")
	if err != nil {
		// Skip test if test cert not available
		t.Skipf("test cert not available: %v", err)
	}

	x509Cert, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatalf("failed to parse cert: %v", err)
	}

	// Compute fingerprint
	fingerprint := "sha256:" + fingerprintSHA256(x509Cert.Raw)

	cfg := EndpointConfig{
		Enabled:           true,
		AuthType:          "mtls",
		AllowedAdminKeys:  []string{fingerprint},
		RateLimitPerAdmin: 1 * time.Minute,
	}

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	var exitID [32]byte
	_, exitPriv, _ := ed25519.GenerateKey(nil)

	endpoint := NewObservabilityEndpoint(cfg, ps, exitID, exitPriv)

	// Create mock request with TLS peer cert
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{x509Cert},
	}

	adminID, authenticated := endpoint.authenticateMTLS(req)
	if !authenticated {
		t.Error("expected authentication to succeed")
	}

	if adminID != fingerprint {
		t.Errorf("expected adminID %s, got %s", fingerprint, adminID)
	}
}

func TestEndpoint_MethodNotAllowed(t *testing.T) {
	cfg := EndpointConfig{
		Enabled:           true,
		AuthType:          "bearer",
		AllowedAdminKeys:  []string{"test-token"},
		RateLimitPerAdmin: 1 * time.Minute,
	}

	ps := NewPresenceStore(DefaultPresenceStoreConfig())
	defer ps.Close()

	var exitID [32]byte
	_, exitPriv, _ := ed25519.GenerateKey(nil)

	endpoint := NewObservabilityEndpoint(cfg, ps, exitID, exitPriv)

	// POST should not be allowed
	req := httptest.NewRequest(http.MethodPost, "/api/v1/observability/presence", nil)
	req.Header.Set("Authorization", "Bearer test-token")

	w := httptest.NewRecorder()
	endpoint.handlePresenceRequest(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected status 405, got %d", w.Code)
	}
}

// Helper function to compute SHA256 fingerprint (used for testing)
func fingerprintSHA256(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
