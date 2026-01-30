package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	// DefaultSessionDuration is the default session lifetime.
	DefaultSessionDuration = 15 * time.Minute
)

// Session represents an operator session.
type Session struct {
	ID             string    `json:"id"`
	OperatorName   string    `json:"operator_name"`
	CreatedAt      time.Time `json:"created_at"`
	ExpiresAt      time.Time `json:"expires_at"`
	LastActivityAt time.Time `json:"last_activity_at"`
	IPAddress      string    `json:"ip_address,omitempty"`
	KeyFingerprint string    `json:"key_fingerprint,omitempty"` // YubiKey public key fingerprint
}

// IsExpired returns true if the session has expired.
func (s *Session) IsExpired() bool {
	return time.Now().After(s.ExpiresAt)
}

// SessionStore provides operations for sessions.
type SessionStore struct {
	db       *DB
	duration time.Duration
}

// NewSessionStore creates a new SessionStore.
func NewSessionStore(db *DB) *SessionStore {
	return &SessionStore{
		db:       db,
		duration: DefaultSessionDuration,
	}
}

// SetDuration sets the session duration.
func (s *SessionStore) SetDuration(d time.Duration) {
	s.duration = d
}

// Create creates a new session for an operator.
func (s *SessionStore) Create(operatorName, ipAddress string) (*Session, error) {
	session := &Session{
		ID:             generateSessionID(),
		OperatorName:   operatorName,
		CreatedAt:      time.Now(),
		ExpiresAt:      time.Now().Add(s.duration),
		LastActivityAt: time.Now(),
		IPAddress:      ipAddress,
	}

	_, err := s.db.Exec(`
		INSERT INTO sessions (id, operator_name, created_at, expires_at, last_activity_at, ip_address)
		VALUES (?, ?, ?, ?, ?, ?)
	`, session.ID, session.OperatorName, session.CreatedAt, session.ExpiresAt, session.LastActivityAt, session.IPAddress)

	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	return session, nil
}

// Get retrieves a session by ID.
func (s *SessionStore) Get(id string) (*Session, error) {
	session := &Session{}
	var ipAddress sql.NullString

	err := s.db.QueryRow(`
		SELECT id, operator_name, created_at, expires_at, last_activity_at, ip_address
		FROM sessions WHERE id = ?
	`, id).Scan(&session.ID, &session.OperatorName, &session.CreatedAt, &session.ExpiresAt, &session.LastActivityAt, &ipAddress)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get session: %w", err)
	}

	session.IPAddress = ipAddress.String

	return session, nil
}

// Validate validates a session and optionally extends it.
// Returns the session if valid, nil if invalid or expired.
func (s *SessionStore) Validate(id string, extend bool) (*Session, error) {
	session, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, nil
	}

	if session.IsExpired() {
		// Clean up expired session
		s.Delete(id)
		return nil, nil
	}

	if extend {
		// Extend session
		session.ExpiresAt = time.Now().Add(s.duration)
		session.LastActivityAt = time.Now()
		_, err = s.db.Exec(`
			UPDATE sessions SET expires_at = ?, last_activity_at = ?
			WHERE id = ?
		`, session.ExpiresAt, session.LastActivityAt, session.ID)
		if err != nil {
			return nil, fmt.Errorf("extend session: %w", err)
		}
	}

	return session, nil
}

// Delete deletes a session.
func (s *SessionStore) Delete(id string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteExpired deletes all expired sessions.
func (s *SessionStore) DeleteExpired() (int64, error) {
	result, err := s.db.Exec("DELETE FROM sessions WHERE expires_at < ?", time.Now())
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}

	count, _ := result.RowsAffected()
	return count, nil
}

// DeleteByOperator deletes all sessions for an operator.
func (s *SessionStore) DeleteByOperator(operatorName string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE operator_name = ?", operatorName)
	if err != nil {
		return fmt.Errorf("delete sessions by operator: %w", err)
	}
	return nil
}

// List retrieves all active sessions.
func (s *SessionStore) List() ([]Session, error) {
	rows, err := s.db.Query(`
		SELECT id, operator_name, created_at, expires_at, last_activity_at, ip_address
		FROM sessions WHERE expires_at > ?
		ORDER BY created_at DESC
	`, time.Now())
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	var sessions []Session
	for rows.Next() {
		var session Session
		var ipAddress sql.NullString

		if err := rows.Scan(&session.ID, &session.OperatorName, &session.CreatedAt, &session.ExpiresAt, &session.LastActivityAt, &ipAddress); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}

		session.IPAddress = ipAddress.String
		sessions = append(sessions, session)
	}

	return sessions, nil
}

// Count returns the number of active sessions.
func (s *SessionStore) Count() (int, error) {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sessions WHERE expires_at > ?", time.Now()).Scan(&count); err != nil {
		return 0, fmt.Errorf("count sessions: %w", err)
	}
	return count, nil
}

// generateSessionID generates a secure session ID.
func generateSessionID() string {
	// Use UUID for uniqueness
	id := uuid.New().String()

	// Add random bytes for extra entropy
	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		return id
	}

	return id + "-" + hex.EncodeToString(randomBytes)
}

// RateLimiter tracks login attempts for rate limiting.
type RateLimiter struct {
	db              *DB
	maxAttempts     int
	lockoutDuration time.Duration
	attempts        map[string][]time.Time // IP -> timestamps
}

// NewRateLimiter creates a new RateLimiter.
func NewRateLimiter(maxAttempts int, lockoutDuration time.Duration) *RateLimiter {
	return &RateLimiter{
		maxAttempts:     maxAttempts,
		lockoutDuration: lockoutDuration,
		attempts:        make(map[string][]time.Time),
	}
}

// RecordAttempt records a login attempt.
func (r *RateLimiter) RecordAttempt(ip string) {
	now := time.Now()

	// Clean old attempts
	var recent []time.Time
	for _, t := range r.attempts[ip] {
		if now.Sub(t) < r.lockoutDuration {
			recent = append(recent, t)
		}
	}

	r.attempts[ip] = append(recent, now)
}

// IsLocked returns true if the IP is locked out.
func (r *RateLimiter) IsLocked(ip string) bool {
	now := time.Now()

	var recent []time.Time
	for _, t := range r.attempts[ip] {
		if now.Sub(t) < r.lockoutDuration {
			recent = append(recent, t)
		}
	}

	r.attempts[ip] = recent
	return len(recent) >= r.maxAttempts
}

// RemainingAttempts returns the number of remaining attempts.
func (r *RateLimiter) RemainingAttempts(ip string) int {
	now := time.Now()

	var count int
	for _, t := range r.attempts[ip] {
		if now.Sub(t) < r.lockoutDuration {
			count++
		}
	}

	remaining := r.maxAttempts - count
	if remaining < 0 {
		return 0
	}
	return remaining
}

// Clear clears attempts for an IP (after successful login).
func (r *RateLimiter) Clear(ip string) {
	delete(r.attempts, ip)
}

// ErrRateLimited is returned when too many login attempts have been made.
var ErrRateLimited = errors.New("too many login attempts, please try again later")
