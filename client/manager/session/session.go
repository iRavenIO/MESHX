// Package session provides server-side session management for meshx-manager.
//
// Sessions are created after successful YubiKey challenge-response authentication.
// Each session is short-lived (15 minutes), stored in memory only, and referenced
// via an HttpOnly SameSite=Strict cookie. No session data is ever serialized to disk.
//
// Security properties:
//   - Tokens are cryptographically random (128 bits, hex-encoded).
//   - Sessions expire after SessionDuration. Expired entries are reaped lazily on lookup.
//   - The store is safe for concurrent use.
//   - No session data leaks via error messages, logs, or response bodies.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

const (
	// SessionDuration is the maximum lifetime of a session after creation.
	SessionDuration = 15 * time.Minute

	// TokenBytes is the number of random bytes used for session tokens.
	TokenBytes = 16

	// RateLimitWindow is the time window for login attempt rate limiting.
	RateLimitWindow = 5 * time.Minute

	// RateLimitMax is the maximum login attempts within RateLimitWindow.
	RateLimitMax = 5

	// CookieName is the name of the session cookie.
	CookieName = "meshx_session"
)

// ErrSessionNotFound is returned when no valid session matches the given token.
var ErrSessionNotFound = errors.New("session not found or expired")

// ErrRateLimited is returned when too many login attempts have been made.
var ErrRateLimited = errors.New("too many login attempts — try again later")

// Session represents an authenticated operator session.
type Session struct {
	Token     string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// IsValid returns true if the session has not expired.
func (s *Session) IsValid() bool {
	return time.Now().Before(s.ExpiresAt)
}

// loginAttempt tracks a single login attempt for rate limiting.
type loginAttempt struct {
	timestamp time.Time
}

// Store is a thread-safe in-memory session store with rate limiting.
type Store struct {
	mu       sync.Mutex
	sessions map[string]*Session       // token → session
	attempts map[string][]loginAttempt // clientIP → attempts
}

// NewStore creates a new session store.
func NewStore() *Store {
	return &Store{
		sessions: make(map[string]*Session),
		attempts: make(map[string][]loginAttempt),
	}
}

// CheckRateLimit checks whether the given client IP has exceeded the login
// attempt limit. Returns ErrRateLimited if the limit is exceeded.
func (st *Store) CheckRateLimit(clientIP string) error {
	st.mu.Lock()
	defer st.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-RateLimitWindow)

	// Filter to only recent attempts.
	recent := st.recentAttempts(clientIP, cutoff)

	if len(recent) >= RateLimitMax {
		return ErrRateLimited
	}
	return nil
}

// RecordAttempt records a login attempt for the given client IP.
func (st *Store) RecordAttempt(clientIP string) {
	st.mu.Lock()
	defer st.mu.Unlock()

	st.attempts[clientIP] = append(st.attempts[clientIP], loginAttempt{
		timestamp: time.Now(),
	})
}

// Create generates a new session with a random token.
func (st *Store) Create() (*Session, error) {
	tokenBytes := make([]byte, TokenBytes)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	s := &Session{
		Token:     hex.EncodeToString(tokenBytes),
		CreatedAt: now,
		ExpiresAt: now.Add(SessionDuration),
	}

	st.mu.Lock()
	st.sessions[s.Token] = s
	st.mu.Unlock()

	return s, nil
}

// Lookup returns the session for the given token, or ErrSessionNotFound if
// the token is unknown or the session has expired. Expired sessions are reaped.
func (st *Store) Lookup(token string) (*Session, error) {
	st.mu.Lock()
	defer st.mu.Unlock()

	s, ok := st.sessions[token]
	if !ok {
		return nil, ErrSessionNotFound
	}

	if !s.IsValid() {
		delete(st.sessions, token)
		return nil, ErrSessionNotFound
	}

	return s, nil
}

// Invalidate removes the session for the given token.
func (st *Store) Invalidate(token string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.sessions, token)
}

// recentAttempts returns attempts within the given window. Caller must hold mu.
func (st *Store) recentAttempts(clientIP string, cutoff time.Time) []loginAttempt {
	all := st.attempts[clientIP]
	var recent []loginAttempt
	for _, a := range all {
		if a.timestamp.After(cutoff) {
			recent = append(recent, a)
		}
	}
	// Compact the list to avoid unbounded growth.
	st.attempts[clientIP] = recent
	return recent
}
