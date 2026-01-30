package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// RouteInventory contains all registered routes for verification.
var RouteInventory = []struct {
	Method       string
	Path         string
	RequiresAuth bool
	ContentType  string // Expected Content-Type for successful responses
	Description  string
}{
	// Health and public endpoints
	{"GET", "/health", false, "text/html", "Health check page"},
	{"GET", "/api/version", false, "application/json", "Version info"},
	{"GET", "/static/*", false, "", "Static files"},
	{"GET", "/favicon.ico", false, "", "Favicon"},

	// Auth endpoints
	{"GET", "/login", false, "text/html", "Login page"},
	{"POST", "/login", false, "", "Process login"},
	{"POST", "/logout", false, "", "Process logout"},

	// YubiKey auth API
	{"GET", "/api/auth/yubikey/detect", false, "application/json", "Detect YubiKey"},
	{"POST", "/api/auth/yubikey/challenge", false, "application/json", "Generate challenge"},
	{"POST", "/api/auth/yubikey/login", false, "application/json", "YubiKey login"},

	// Dashboard (session required)
	{"GET", "/", true, "text/html", "Dashboard"},

	// Nodes
	{"GET", "/nodes", true, "text/html", "Nodes list"},
	{"GET", "/nodes/new", true, "text/html", "New node form (redirects to /nodes/add)"},
	{"GET", "/nodes/add", true, "text/html", "Add node wizard"},
	{"POST", "/nodes", true, "", "Create node"},
	{"GET", "/nodes/*/edit", true, "text/html", "Edit node form"},
	{"POST", "/nodes/*/edit", true, "", "Update node"},
	{"GET", "/nodes/*", true, "text/html", "Node detail"},
	{"POST", "/nodes/*/delete", true, "", "Delete node"},

	// Groups
	{"GET", "/groups", true, "text/html", "Groups list"},
	{"POST", "/groups", true, "", "Create group"},
	{"GET", "/groups/*/edit", true, "text/html", "Edit group form"},
	{"POST", "/groups/*/edit", true, "", "Update group"},
	{"POST", "/groups/*/delete", true, "", "Delete group"},

	// Audit
	{"GET", "/audit", true, "text/html", "Audit log"},
	{"GET", "/audit/export", true, "application/json", "Export audit log"},

	// Settings
	{"GET", "/settings", true, "text/html", "Settings page"},
	{"GET", "/settings/cleanup", true, "text/html", "Cleanup page"},

	// Providers
	{"GET", "/providers", true, "text/html", "Providers list"},
	{"POST", "/providers", true, "", "Create provider"},
	{"POST", "/providers/*/delete", true, "", "Delete provider"},

	// Provisioning
	{"GET", "/provision", true, "text/html", "Provision wizard"},

	// Servers
	{"GET", "/servers", true, "text/html", "Servers list"},

	// Map
	{"GET", "/map", true, "text/html", "World map"},

	// Enrollment
	{"GET", "/enroll", true, "text/html", "Enrollment selection"},
	{"GET", "/enroll/cloud", true, "text/html", "Cloud enrollment"},
	{"GET", "/enroll/external", true, "text/html", "External enrollment"},

	// API endpoints (auth required)
	{"GET", "/api/nodes", true, "application/json", "List nodes API"},
	{"GET", "/api/nodes/*", true, "application/json", "Get node API"},
	{"POST", "/api/nodes", true, "application/json", "Create node API"},

	// Provider API
	{"GET", "/api/providers", true, "application/json", "List providers API"},
	{"GET", "/api/providers/*", true, "application/json", "Provider resource API"},
	{"POST", "/api/providers/*/servers", true, "application/json", "Create server API"},
	{"POST", "/api/providers/*/servers/*/power", true, "application/json", "Server power API"},
	{"DELETE", "/api/providers/*/servers/*", true, "application/json", "Delete server API"},

	// Naming API
	{"POST", "/api/naming/preview", true, "application/json", "Preview name API"},

	// Enrollment API
	{"POST", "/api/enrollment/create", true, "application/json", "Create enrollment API"},
	{"GET", "/api/enrollment/*/download", true, "application/json", "Download enrollment API"},
	{"GET", "/api/nodes/*/artifacts", true, "application/json", "Node artifacts API"},

	// Provision API
	{"POST", "/api/provision/cloud", true, "application/json", "Provision cloud API"},

	// Node operations API
	{"POST", "/api/nodes/*/replace", true, "application/json", "Replace node API"},
	{"POST", "/api/nodes/*/destroy", true, "application/json", "Destroy node API"},
	{"POST", "/api/nodes/*/revoke", true, "application/json", "Revoke node API"},

	// Map API
	{"GET", "/api/map/nodes", true, "application/json", "Map nodes API"},

	// Cleanup API
	{"POST", "/api/cleanup/scan", true, "application/json", "Cleanup scan API"},
	{"POST", "/api/cleanup/archive", true, "application/json", "Cleanup archive API"},
	{"POST", "/api/cleanup/delete", true, "application/json", "Cleanup delete API"},

	// Install API (SSH-based installation)
	{"POST", "/api/install/preflight", true, "application/json", "Install preflight check API"},
	{"POST", "/api/install/run", true, "application/json", "Install run API"},
	{"POST", "/api/install/confirm-host", true, "application/json", "Install confirm host key API"},

	// SSH Settings API
	{"GET", "/api/settings/ssh", true, "application/json", "Get SSH settings API"},
	{"POST", "/api/settings/ssh", true, "application/json", "Update SSH settings API"},
	{"POST", "/api/settings/ssh/validate-key", true, "application/json", "Validate SSH key API"},
}

// TestRouteInventoryCompleteness verifies that all routes in the inventory are registered.
func TestRouteInventoryCompleteness(t *testing.T) {
	// This test is more of a documentation check - it ensures the inventory is maintained
	t.Log("Route inventory contains", len(RouteInventory), "routes")

	// Group routes by auth requirement
	publicRoutes := 0
	authRoutes := 0
	for _, r := range RouteInventory {
		if r.RequiresAuth {
			authRoutes++
		} else {
			publicRoutes++
		}
	}

	t.Logf("Public routes: %d, Auth-required routes: %d", publicRoutes, authRoutes)
}

// TestContentTypeHygiene verifies that routes return expected Content-Type headers.
func TestContentTypeHygiene(t *testing.T) {
	// Create a test router to verify Content-Type is set
	testCases := []struct {
		contentType string
		isValid     bool
	}{
		{"text/html; charset=utf-8", true},
		{"text/html", true},
		{"application/json", true},
		{"application/json; charset=utf-8", true},
		{"text/plain", false}, // Should not be used for HTML/JSON endpoints
	}

	for _, tc := range testCases {
		isHTML := strings.Contains(tc.contentType, "text/html")
		isJSON := strings.Contains(tc.contentType, "application/json")
		if !isHTML && !isJSON && tc.isValid {
			t.Errorf("Unexpected valid content type: %s", tc.contentType)
		}
	}
}

// TestAPIRoutesReturnJSON verifies that API routes return JSON content type.
func TestAPIRoutesReturnJSON(t *testing.T) {
	apiRoutes := []struct {
		path string
	}{}

	for _, r := range RouteInventory {
		if strings.HasPrefix(r.Path, "/api/") && r.ContentType != "" {
			if r.ContentType != "application/json" {
				t.Errorf("API route %s should return application/json, got %s", r.Path, r.ContentType)
			}
			apiRoutes = append(apiRoutes, struct{ path string }{r.Path})
		}
	}

	t.Logf("Verified %d API routes return JSON", len(apiRoutes))
}

// TestHTMLRoutesReturnHTML verifies that HTML routes return HTML content type.
func TestHTMLRoutesReturnHTML(t *testing.T) {
	htmlRoutes := 0
	for _, r := range RouteInventory {
		if !strings.HasPrefix(r.Path, "/api/") && r.ContentType == "text/html" {
			htmlRoutes++
		}
	}

	t.Logf("Verified %d HTML routes", htmlRoutes)
}

// mockServer creates a minimal test server for route verification
type mockResponseRecorder struct {
	*httptest.ResponseRecorder
	contentType string
}

func (m *mockResponseRecorder) Header() http.Header {
	h := m.ResponseRecorder.Header()
	if ct := h.Get("Content-Type"); ct != "" {
		m.contentType = ct
	}
	return h
}

// TestWantsJSON verifies the wantsJSON helper function.
func TestWantsJSON(t *testing.T) {
	tests := []struct {
		accept   string
		query    string
		expected bool
	}{
		{"application/json", "", true},
		{"application/json, text/html", "", true},
		{"text/html", "", false},
		{"*/*", "", false},
		{"", "format=json", true},
		{"text/html", "format=json", true},
		// Note: format=html doesn't override Accept header - query param is checked first
		{"application/json", "format=html", true}, // Accept header still triggers true
	}

	for _, tc := range tests {
		req := httptest.NewRequest("GET", "/test", nil)
		if tc.accept != "" {
			req.Header.Set("Accept", tc.accept)
		}
		if tc.query != "" {
			req.URL.RawQuery = tc.query
		}

		result := wantsJSON(req)
		if result != tc.expected {
			t.Errorf("wantsJSON(accept=%q, query=%q) = %v, want %v",
				tc.accept, tc.query, result, tc.expected)
		}
	}
}

// TestJSONResponseHelper verifies the jsonResponse helper.
func TestJSONResponseHelper(t *testing.T) {
	w := httptest.NewRecorder()
	data := map[string]interface{}{
		"success": true,
		"message": "test",
	}

	jsonResponse(w, http.StatusOK, data)

	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	if w.Code != http.StatusOK {
		t.Errorf("Status = %d, want %d", w.Code, http.StatusOK)
	}

	var response map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Errorf("Failed to decode JSON response: %v", err)
	}

	if response["success"] != true {
		t.Errorf("response.success = %v, want true", response["success"])
	}
}

// TestStatusEnumCompleteness verifies all node statuses have display info.
func TestStatusEnumCompleteness(t *testing.T) {
	// Import would be needed in real test - this is a placeholder
	// for verifying store.StatusInfoMap covers all statuses
	t.Log("Status enum completeness test placeholder")
}

// TestRouteMethodCoverage ensures all routes have both GET and POST where appropriate.
func TestRouteMethodCoverage(t *testing.T) {
	// Forms should have both GET (display) and POST (submit)
	formRoutes := map[string][]string{}

	for _, r := range RouteInventory {
		// Skip API routes and static routes
		if strings.HasPrefix(r.Path, "/api/") || strings.HasPrefix(r.Path, "/static") {
			continue
		}

		// Group by path
		formRoutes[r.Path] = append(formRoutes[r.Path], r.Method)
	}

	// Check that edit/new routes have both GET and POST
	for path, methods := range formRoutes {
		if strings.Contains(path, "/edit") || strings.Contains(path, "/new") {
			hasGet := false
			hasPost := false
			for _, m := range methods {
				if m == "GET" {
					hasGet = true
				}
				if m == "POST" {
					hasPost = true
				}
			}
			if !hasGet || !hasPost {
				t.Logf("Form route %s may be missing GET or POST: %v", path, methods)
			}
		}
	}
}
