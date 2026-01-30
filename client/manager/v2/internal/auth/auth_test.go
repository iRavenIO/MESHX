package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/yubikey"
)

// setupTestAuth creates an authenticator for testing.
func setupTestAuth(t *testing.T) (*Authenticator, *store.DB) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("Failed to open test database: %v", err)
	}

	sessions := store.NewSessionStore(db)
	tokens := store.NewAPITokenStore(db)
	audit := store.NewAuditStore(db)

	auth := NewAuthenticator(sessions, tokens, audit, 5, 5*time.Minute)
	return auth, db
}

// TestAuditEventTypes tests that audit event type constants are correct.
func TestAuditEventTypes(t *testing.T) {
	tests := []struct {
		name     string
		constant string
		expected string
	}{
		{"LoginAttempt", AuditLoginAttempt, "LOGIN_ATTEMPT"},
		{"LoginSuccess", AuditLoginSuccess, "LOGIN_SUCCESS"},
		{"LoginFailed", AuditLoginFailed, "LOGIN_FAILED"},
		{"Logout", AuditLogout, "LOGOUT"},
		{"SessionExpired", AuditSessionExpired, "SESSION_EXPIRED"},
		{"AuthorityACK", AuditAuthorityACK, "AUTHORITY_ACK"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.constant != tt.expected {
				t.Errorf("%s = %v, want %v", tt.name, tt.constant, tt.expected)
			}
		})
	}
}

// TestFailureReasons tests that failure reason constants are correct.
func TestFailureReasons(t *testing.T) {
	tests := []struct {
		name     string
		constant string
		expected string
	}{
		{"NoDevice", FailureReasonNoDevice, "NO_DEVICE"},
		{"NoKey", FailureReasonNoKey, "NO_KEY"},
		{"PINInvalid", FailureReasonPINInvalid, "PIN_INVALID"},
		{"PINLocked", FailureReasonPINLocked, "PIN_LOCKED"},
		{"TouchTimeout", FailureReasonTouchTimeout, "TOUCH_TIMEOUT"},
		{"RateLimited", FailureReasonRateLimited, "RATE_LIMITED"},
		{"EmptyOperator", FailureReasonEmptyOperator, "EMPTY_OPERATOR"},
		{"VerifyFailed", FailureReasonVerifyFailed, "VERIFY_FAILED"},
		{"InvalidToken", FailureReasonInvalidToken, "INVALID_TOKEN"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.constant != tt.expected {
				t.Errorf("%s = %v, want %v", tt.name, tt.constant, tt.expected)
			}
		})
	}
}

// TestYubiKeyEnabledByDefault tests that YubiKey is enabled by default.
func TestYubiKeyEnabledByDefault(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	if !auth.YubiKeyEnabled {
		t.Error("YubiKeyEnabled should be true by default")
	}
}

// TestSimpleLoginRejectedWhenYubiKeyEnabled tests that simple login fails when YubiKey is required.
func TestSimpleLoginRejectedWhenYubiKeyEnabled(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	// YubiKey is enabled by default
	_, err := auth.Login("testuser", "127.0.0.1")
	if err != ErrYubiKeyRequired {
		t.Errorf("Login() error = %v, want ErrYubiKeyRequired", err)
	}
}

// TestSimpleLoginAllowedWhenYubiKeyDisabled tests that simple login works when YubiKey is disabled.
func TestSimpleLoginAllowedWhenYubiKeyDisabled(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	auth.YubiKeyEnabled = false

	session, err := auth.Login("testuser", "127.0.0.1")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if session == nil {
		t.Fatal("Login() returned nil session")
	}
	if session.OperatorName != "testuser" {
		t.Errorf("session.OperatorName = %v, want testuser", session.OperatorName)
	}
}

// TestEmptyOperatorRejected tests that empty operator name is rejected.
func TestEmptyOperatorRejected(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	auth.YubiKeyEnabled = false

	_, err := auth.Login("", "127.0.0.1")
	if err != ErrInvalidCredentials {
		t.Errorf("Login() error = %v, want ErrInvalidCredentials", err)
	}

	_, err = auth.Login("   ", "127.0.0.1")
	if err != ErrInvalidCredentials {
		t.Errorf("Login() with whitespace error = %v, want ErrInvalidCredentials", err)
	}
}

// TestRateLimiting tests that rate limiting works.
func TestRateLimiting(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	auth.YubiKeyEnabled = false
	ip := "192.168.1.1"

	// Make 5 failed attempts (empty operator)
	for i := 0; i < 5; i++ {
		auth.Login("", ip)
	}

	// Next attempt should be rate limited
	_, err := auth.Login("testuser", ip)
	if err != ErrRateLimited {
		t.Errorf("Login() after rate limit error = %v, want ErrRateLimited", err)
	}
}

// TestSessionValidation tests session validation.
func TestSessionValidation(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	auth.YubiKeyEnabled = false

	// Create a session
	session, err := auth.Login("testuser", "127.0.0.1")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	// Create a request with the session cookie
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{
		Name:  SessionCookieName,
		Value: session.ID,
	})

	// Validate the session
	validatedSession, err := auth.ValidateSession(req)
	if err != nil {
		t.Fatalf("ValidateSession() error = %v", err)
	}
	if validatedSession == nil {
		t.Fatal("ValidateSession() returned nil session")
	}
	if validatedSession.OperatorName != "testuser" {
		t.Errorf("validated session.OperatorName = %v, want testuser", validatedSession.OperatorName)
	}
}

// TestSessionValidationNoSession tests validation without a session.
func TestSessionValidationNoSession(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	req := httptest.NewRequest("GET", "/", nil)

	_, err := auth.ValidateSession(req)
	if err != ErrNotAuthenticated {
		t.Errorf("ValidateSession() without cookie error = %v, want ErrNotAuthenticated", err)
	}
}

// TestSessionValidationInvalidSession tests validation with invalid session.
func TestSessionValidationInvalidSession(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{
		Name:  SessionCookieName,
		Value: "invalid-session-id",
	})

	_, err := auth.ValidateSession(req)
	if err != ErrSessionExpired {
		t.Errorf("ValidateSession() with invalid session error = %v, want ErrSessionExpired", err)
	}
}

// TestLogout tests session destruction.
func TestLogout(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	auth.YubiKeyEnabled = false

	// Create a session
	session, err := auth.Login("testuser", "127.0.0.1")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	// Logout
	err = auth.Logout(session.ID, "testuser")
	if err != nil {
		t.Fatalf("Logout() error = %v", err)
	}

	// Verify session is gone
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{
		Name:  SessionCookieName,
		Value: session.ID,
	})

	_, err = auth.ValidateSession(req)
	if err != ErrSessionExpired {
		t.Errorf("ValidateSession() after logout error = %v, want ErrSessionExpired", err)
	}
}

// TestSetSessionCookie tests cookie setting.
func TestSetSessionCookie(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	auth.YubiKeyEnabled = false

	session, _ := auth.Login("testuser", "127.0.0.1")

	rec := httptest.NewRecorder()
	SetSessionCookie(rec, session)

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("Expected 1 cookie, got %d", len(cookies))
	}

	cookie := cookies[0]
	if cookie.Name != SessionCookieName {
		t.Errorf("Cookie name = %v, want %v", cookie.Name, SessionCookieName)
	}
	if !cookie.HttpOnly {
		t.Error("Cookie should be HttpOnly")
	}
	if cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("Cookie SameSite = %v, want Strict", cookie.SameSite)
	}
}

// TestClearSessionCookie tests cookie clearing.
func TestClearSessionCookie(t *testing.T) {
	rec := httptest.NewRecorder()
	ClearSessionCookie(rec)

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("Expected 1 cookie, got %d", len(cookies))
	}

	cookie := cookies[0]
	if cookie.Name != SessionCookieName {
		t.Errorf("Cookie name = %v, want %v", cookie.Name, SessionCookieName)
	}
	if cookie.MaxAge != -1 {
		t.Errorf("Cookie MaxAge = %v, want -1 (delete)", cookie.MaxAge)
	}
}

// TestGetClientIP tests IP extraction.
func TestGetClientIP(t *testing.T) {
	tests := []struct {
		remoteAddr string
		expected   string
	}{
		{"127.0.0.1:12345", "127.0.0.1"},
		{"192.168.1.1:8080", "192.168.1.1"},
		{"[::1]:8080", "[::1]"},
	}

	for _, tt := range tests {
		t.Run(tt.remoteAddr, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = tt.remoteAddr

			if got := GetClientIP(req); got != tt.expected {
				t.Errorf("GetClientIP() = %v, want %v", got, tt.expected)
			}
		})
	}
}

// TestYubiKeyDetection tests YubiKey detection API.
func TestYubiKeyDetection(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	// Without hardware, this should return absent or error
	status, _, err := auth.DetectYubiKey()

	// We expect either an error (no pcscd) or absent status
	if err == nil && status != yubikey.DeviceStatusAbsent {
		t.Logf("Detection returned status: %v (this may vary based on hardware)", status)
	}
}

// TestChallengeGeneration tests challenge generation.
func TestChallengeGeneration(t *testing.T) {
	auth, db := setupTestAuth(t)
	defer db.Close()

	token, challenge, err := auth.GenerateChallenge()
	if err != nil {
		t.Fatalf("GenerateChallenge() error = %v", err)
	}

	if token == "" {
		t.Error("GenerateChallenge() returned empty token")
	}
	if len(challenge) == 0 {
		t.Error("GenerateChallenge() returned empty challenge")
	}
}

// TestErrorTypes tests that error types are distinct.
func TestErrorTypes(t *testing.T) {
	errors := []error{
		ErrInvalidCredentials,
		ErrSessionExpired,
		ErrRateLimited,
		ErrNotAuthenticated,
		ErrInvalidToken,
		ErrTokenExpired,
		ErrInsufficientPerms,
		ErrYubiKeyRequired,
		ErrInvalidPIN,
		ErrTouchTimeout,
	}

	for i, err1 := range errors {
		for j, err2 := range errors {
			if i != j && err1 == err2 {
				t.Errorf("Errors should be distinct: %v == %v", err1, err2)
			}
		}
	}
}
