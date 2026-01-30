// Package auth provides authentication and authorization for the MESHX Manager.
package auth

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/yubikey"
)

// Common errors
var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrSessionExpired     = errors.New("session expired")
	ErrRateLimited        = errors.New("too many login attempts")
	ErrNotAuthenticated   = errors.New("not authenticated")
	ErrInvalidToken       = errors.New("invalid API token")
	ErrTokenExpired       = errors.New("API token expired")
	ErrInsufficientPerms  = errors.New("insufficient permissions")
	ErrYubiKeyRequired    = errors.New("YubiKey authentication required")
	ErrInvalidPIN         = errors.New("invalid PIN")
	ErrTouchTimeout       = errors.New("touch timeout")
)

// Audit event types (never log secrets)
const (
	AuditLoginAttempt   = "LOGIN_ATTEMPT"
	AuditLoginSuccess   = "LOGIN_SUCCESS"
	AuditLoginFailed    = "LOGIN_FAILED"
	AuditLogout         = "LOGOUT"
	AuditSessionExpired = "SESSION_EXPIRED"
	AuditAuthorityACK   = "AUTHORITY_ACK"
)

// Login failure reasons (machine-readable)
const (
	FailureReasonNoDevice      = "NO_DEVICE"
	FailureReasonNoKey         = "NO_KEY"
	FailureReasonPINInvalid    = "PIN_INVALID"
	FailureReasonPINLocked     = "PIN_LOCKED"
	FailureReasonTouchTimeout  = "TOUCH_TIMEOUT"
	FailureReasonRateLimited   = "RATE_LIMITED"
	FailureReasonEmptyOperator = "EMPTY_OPERATOR"
	FailureReasonVerifyFailed  = "VERIFY_FAILED"
	FailureReasonInvalidToken  = "INVALID_TOKEN"
)

const (
	// SessionCookieName is the name of the session cookie.
	SessionCookieName = "meshx_session"

	// APITokenHeader is the header for API token authentication.
	APITokenHeader = "Authorization"

	// APITokenPrefix is the prefix for bearer tokens.
	APITokenPrefix = "Bearer "

	// SessionTTL is the session duration (15 minutes).
	SessionTTL = 15 * time.Minute
)

// Authenticator handles authentication operations.
type Authenticator struct {
	sessions    *store.SessionStore
	tokens      *store.APITokenStore
	audit       *store.AuditStore
	rateLimiter *store.RateLimiter
	pivAuth     *yubikey.PIVAuth

	// YubiKeyEnabled controls whether YubiKey is required for login.
	YubiKeyEnabled bool
}

// NewAuthenticator creates a new Authenticator.
func NewAuthenticator(sessions *store.SessionStore, tokens *store.APITokenStore, audit *store.AuditStore, maxAttempts int, lockoutDuration time.Duration) *Authenticator {
	return &Authenticator{
		sessions:       sessions,
		tokens:         tokens,
		audit:          audit,
		rateLimiter:    store.NewRateLimiter(maxAttempts, lockoutDuration),
		pivAuth:        yubikey.NewPIVAuth(),
		YubiKeyEnabled: true, // Enable YubiKey by default
	}
}

// DetectYubiKey checks if a YubiKey is present and has a signing key.
func (a *Authenticator) DetectYubiKey() (yubikey.DeviceStatus, *yubikey.KeyInfo, error) {
	return a.pivAuth.DetectDevice()
}

// GenerateChallenge creates a new challenge for YubiKey authentication.
func (a *Authenticator) GenerateChallenge() (token string, challenge []byte, err error) {
	return a.pivAuth.GenerateChallenge()
}

// LoginWithYubiKey authenticates an operator using YubiKey PIV.
// This requires: operator name + PIV PIN + YubiKey touch.
func (a *Authenticator) LoginWithYubiKey(operatorName, pin, challengeToken, ipAddress string) (*store.Session, error) {
	// Log attempt (without secrets)
	a.audit.LogWithOutcome(AuditLoginAttempt, operatorName, "session", "", "login attempt from "+ipAddress, store.AuditOutcomeInfo)

	// Check rate limiting
	if a.rateLimiter.IsLocked(ipAddress) {
		a.audit.LogWithOutcome(AuditLoginFailed, operatorName, "session", "", FailureReasonRateLimited, store.AuditOutcomeFailure)
		return nil, ErrRateLimited
	}

	// Validate operator name
	operatorName = strings.TrimSpace(operatorName)
	if operatorName == "" {
		a.rateLimiter.RecordAttempt(ipAddress)
		a.audit.LogWithOutcome(AuditLoginFailed, "anonymous", "session", "", FailureReasonEmptyOperator, store.AuditOutcomeFailure)
		return nil, ErrInvalidCredentials
	}

	// Verify YubiKey challenge
	result, err := a.pivAuth.VerifyChallenge(challengeToken, pin)
	if err != nil {
		a.rateLimiter.RecordAttempt(ipAddress)
		a.audit.LogWithOutcome(AuditLoginFailed, operatorName, "session", "", "internal error", store.AuditOutcomeFailure)
		return nil, err
	}

	if !result.Success {
		a.rateLimiter.RecordAttempt(ipAddress)
		a.audit.LogWithOutcome(AuditLoginFailed, operatorName, "session", "", result.FailureReason, store.AuditOutcomeFailure)

		switch result.FailureReason {
		case "PIN_INVALID", "PIN_LOCKED":
			return nil, ErrInvalidPIN
		case "TOUCH_TIMEOUT":
			return nil, ErrTouchTimeout
		case "NO_DEVICE":
			return nil, yubikey.ErrNoYubiKey
		case "NO_KEY":
			return nil, yubikey.ErrNoSigningKey
		default:
			return nil, errors.New(result.Error)
		}
	}

	// Create session with key fingerprint
	session, err := a.sessions.Create(operatorName, ipAddress)
	if err != nil {
		a.audit.LogWithOutcome(AuditLoginFailed, operatorName, "session", "", "session creation failed", store.AuditOutcomeFailure)
		return nil, err
	}

	// Store key fingerprint in session metadata
	if result.KeyInfo != nil {
		session.KeyFingerprint = result.KeyInfo.Fingerprint
	}

	// Clear rate limiter on success
	a.rateLimiter.Clear(ipAddress)

	// Log success (with key fingerprint for audit, but no secrets)
	details := "login successful"
	if result.KeyInfo != nil {
		details = "login successful, key=" + result.KeyInfo.Algorithm + ", fp=" + result.KeyInfo.Fingerprint[:16] + "..."
	}
	a.audit.LogWithOutcome(AuditLoginSuccess, operatorName, "session", session.ID, details, store.AuditOutcomeSuccess)

	return session, nil
}

// Login authenticates an operator (legacy simple login without YubiKey).
// Used as fallback when YubiKey is not available or disabled.
func (a *Authenticator) Login(operatorName, ipAddress string) (*store.Session, error) {
	// If YubiKey is enabled, reject simple login
	if a.YubiKeyEnabled {
		return nil, ErrYubiKeyRequired
	}

	// Log attempt
	a.audit.LogWithOutcome(AuditLoginAttempt, operatorName, "session", "", "simple login from "+ipAddress, store.AuditOutcomeInfo)

	// Check rate limiting
	if a.rateLimiter.IsLocked(ipAddress) {
		a.audit.LogWithOutcome(AuditLoginFailed, operatorName, "session", "", FailureReasonRateLimited, store.AuditOutcomeFailure)
		return nil, ErrRateLimited
	}

	// Validate operator name
	operatorName = strings.TrimSpace(operatorName)
	if operatorName == "" {
		a.rateLimiter.RecordAttempt(ipAddress)
		a.audit.LogWithOutcome(AuditLoginFailed, "anonymous", "session", "", FailureReasonEmptyOperator, store.AuditOutcomeFailure)
		return nil, ErrInvalidCredentials
	}

	// Create session
	session, err := a.sessions.Create(operatorName, ipAddress)
	if err != nil {
		a.audit.LogWithOutcome(AuditLoginFailed, operatorName, "session", "", "session creation failed", store.AuditOutcomeFailure)
		return nil, err
	}

	// Clear rate limiter on success
	a.rateLimiter.Clear(ipAddress)

	// Log successful login
	a.audit.LogWithOutcome(AuditLoginSuccess, operatorName, "session", session.ID, "simple login successful", store.AuditOutcomeSuccess)

	return session, nil
}

// Logout destroys a session.
func (a *Authenticator) Logout(sessionID, operatorName string) error {
	if err := a.sessions.Delete(sessionID); err != nil {
		return err
	}

	a.audit.LogWithOutcome(AuditLogout, operatorName, "session", sessionID, "session destroyed", store.AuditOutcomeSuccess)
	return nil
}

// ValidateSession validates a session from a request.
// Returns the session if valid, or an error if not.
func (a *Authenticator) ValidateSession(r *http.Request) (*store.Session, error) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		return nil, ErrNotAuthenticated
	}

	session, err := a.sessions.Validate(cookie.Value, true)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, ErrSessionExpired
	}

	return session, nil
}

// ValidateAPIToken validates an API token from a request.
// Returns the token if valid, or an error if not.
func (a *Authenticator) ValidateAPIToken(r *http.Request) (*store.APIToken, error) {
	authHeader := r.Header.Get(APITokenHeader)
	if authHeader == "" {
		return nil, ErrNotAuthenticated
	}

	if !strings.HasPrefix(authHeader, APITokenPrefix) {
		return nil, ErrInvalidToken
	}

	plainToken := strings.TrimPrefix(authHeader, APITokenPrefix)
	if plainToken == "" {
		return nil, ErrInvalidToken
	}

	token, err := a.tokens.Validate(plainToken)
	if err != nil {
		return nil, err
	}
	if token == nil {
		return nil, ErrInvalidToken
	}

	return token, nil
}

// ValidateRequest validates either session or API token from a request.
// Returns the operator name if authenticated.
func (a *Authenticator) ValidateRequest(r *http.Request) (string, error) {
	// Try session first
	session, err := a.ValidateSession(r)
	if err == nil && session != nil {
		return session.OperatorName, nil
	}

	// Try API token
	token, err := a.ValidateAPIToken(r)
	if err == nil && token != nil {
		return "api:" + token.Name, nil
	}

	return "", ErrNotAuthenticated
}

// AuthorityACK performs a YubiKey challenge for authority actions.
// This is used for sensitive operations like artifact issuance, revocation, etc.
func (a *Authenticator) AuthorityACK(operatorName, pin string) error {
	result, err := a.pivAuth.AuthorityChallenge(pin)
	if err != nil {
		a.audit.LogWithOutcome(AuditAuthorityACK, operatorName, "authority", "", "internal error", store.AuditOutcomeFailure)
		return err
	}

	if !result.Success {
		a.audit.LogWithOutcome(AuditAuthorityACK, operatorName, "authority", "", result.FailureReason, store.AuditOutcomeFailure)
		return errors.New(result.Error)
	}

	a.audit.LogWithOutcome(AuditAuthorityACK, operatorName, "authority", "", "authority action acknowledged", store.AuditOutcomeSuccess)
	return nil
}

// SetSessionCookie sets the session cookie on a response.
func SetSessionCookie(w http.ResponseWriter, session *store.Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    session.ID,
		Path:     "/",
		Expires:  session.ExpiresAt,
		HttpOnly: true,
		Secure:   false, // Local-only, no HTTPS
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearSessionCookie clears the session cookie.
func ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	})
}

// GetClientIP extracts the client IP from a request.
func GetClientIP(r *http.Request) string {
	// For local-only server, RemoteAddr is sufficient
	ip := r.RemoteAddr
	if idx := strings.LastIndex(ip, ":"); idx != -1 {
		ip = ip[:idx]
	}
	return ip
}

// RemainingAttempts returns the number of remaining login attempts for an IP.
func (a *Authenticator) RemainingAttempts(ip string) int {
	return a.rateLimiter.RemainingAttempts(ip)
}

// GetPINRetries returns the number of YubiKey PIN retries remaining.
func (a *Authenticator) GetPINRetries() (int, error) {
	return a.pivAuth.GetPINRetries()
}
