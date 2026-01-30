package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	// TokenLength is the length of generated tokens in bytes (32 bytes = 64 hex chars).
	TokenLength = 32
)

// APIToken represents an API token for automation.
type APIToken struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	TokenHash   string    `json:"-"` // Never expose the hash
	Permissions []string  `json:"permissions"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	CreatedBy   string     `json:"created_by"`
}

// IsExpired returns true if the token has expired.
func (t *APIToken) IsExpired() bool {
	if t.ExpiresAt == nil {
		return false
	}
	return time.Now().After(*t.ExpiresAt)
}

// HasPermission returns true if the token has the given permission.
func (t *APIToken) HasPermission(perm string) bool {
	for _, p := range t.Permissions {
		if p == perm || p == "*" {
			return true
		}
	}
	return false
}

// APITokenStore provides operations for API tokens.
type APITokenStore struct {
	db *DB
}

// NewAPITokenStore creates a new APITokenStore.
func NewAPITokenStore(db *DB) *APITokenStore {
	return &APITokenStore{db: db}
}

// GenerateToken generates a new API token.
// Returns the plain token (only shown once) and the APIToken struct.
func (s *APITokenStore) GenerateToken(name, createdBy string, permissions []string, expiresAt *time.Time) (string, *APIToken, error) {
	// Generate random token
	tokenBytes := make([]byte, TokenLength)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", nil, fmt.Errorf("generate random bytes: %w", err)
	}
	plainToken := hex.EncodeToString(tokenBytes)

	// Hash token for storage
	hash := sha256.Sum256([]byte(plainToken))
	tokenHash := hex.EncodeToString(hash[:])

	// Serialize permissions
	permsJSON, err := json.Marshal(permissions)
	if err != nil {
		return "", nil, fmt.Errorf("marshal permissions: %w", err)
	}

	token := &APIToken{
		ID:          uuid.New().String(),
		Name:        name,
		TokenHash:   tokenHash,
		Permissions: permissions,
		ExpiresAt:   expiresAt,
		CreatedAt:   time.Now(),
		CreatedBy:   createdBy,
	}

	_, err = s.db.Exec(`
		INSERT INTO api_tokens (id, name, token_hash, permissions, expires_at, created_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, token.ID, token.Name, token.TokenHash, string(permsJSON), expiresAt, token.CreatedAt, token.CreatedBy)

	if err != nil {
		return "", nil, fmt.Errorf("create token: %w", err)
	}

	return plainToken, token, nil
}

// Validate validates a token and updates last_used_at.
// Returns the token if valid, nil if invalid or expired.
func (s *APITokenStore) Validate(plainToken string) (*APIToken, error) {
	// Hash the provided token
	hash := sha256.Sum256([]byte(plainToken))
	tokenHash := hex.EncodeToString(hash[:])

	token := &APIToken{}
	var permsJSON string
	var lastUsedAt, expiresAt sql.NullTime

	err := s.db.QueryRow(`
		SELECT id, name, token_hash, permissions, last_used_at, expires_at, created_at, created_by
		FROM api_tokens WHERE token_hash = ?
	`, tokenHash).Scan(
		&token.ID, &token.Name, &token.TokenHash, &permsJSON, &lastUsedAt, &expiresAt, &token.CreatedAt, &token.CreatedBy,
	)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get token: %w", err)
	}

	// Parse permissions
	if err := json.Unmarshal([]byte(permsJSON), &token.Permissions); err != nil {
		return nil, fmt.Errorf("unmarshal permissions: %w", err)
	}

	if lastUsedAt.Valid {
		token.LastUsedAt = &lastUsedAt.Time
	}
	if expiresAt.Valid {
		token.ExpiresAt = &expiresAt.Time
	}

	// Check expiration
	if token.IsExpired() {
		return nil, nil
	}

	// Update last_used_at
	now := time.Now()
	token.LastUsedAt = &now
	_, err = s.db.Exec("UPDATE api_tokens SET last_used_at = ? WHERE id = ?", now, token.ID)
	if err != nil {
		// Non-fatal error, token is still valid
	}

	return token, nil
}

// Get retrieves a token by ID.
func (s *APITokenStore) Get(id string) (*APIToken, error) {
	token := &APIToken{}
	var permsJSON string
	var lastUsedAt, expiresAt sql.NullTime

	err := s.db.QueryRow(`
		SELECT id, name, token_hash, permissions, last_used_at, expires_at, created_at, created_by
		FROM api_tokens WHERE id = ?
	`, id).Scan(
		&token.ID, &token.Name, &token.TokenHash, &permsJSON, &lastUsedAt, &expiresAt, &token.CreatedAt, &token.CreatedBy,
	)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get token: %w", err)
	}

	if err := json.Unmarshal([]byte(permsJSON), &token.Permissions); err != nil {
		return nil, fmt.Errorf("unmarshal permissions: %w", err)
	}

	if lastUsedAt.Valid {
		token.LastUsedAt = &lastUsedAt.Time
	}
	if expiresAt.Valid {
		token.ExpiresAt = &expiresAt.Time
	}

	return token, nil
}

// List retrieves all tokens (without hashes).
func (s *APITokenStore) List() ([]APIToken, error) {
	rows, err := s.db.Query(`
		SELECT id, name, permissions, last_used_at, expires_at, created_at, created_by
		FROM api_tokens ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	defer rows.Close()

	var tokens []APIToken
	for rows.Next() {
		var token APIToken
		var permsJSON string
		var lastUsedAt, expiresAt sql.NullTime

		if err := rows.Scan(&token.ID, &token.Name, &permsJSON, &lastUsedAt, &expiresAt, &token.CreatedAt, &token.CreatedBy); err != nil {
			return nil, fmt.Errorf("scan token: %w", err)
		}

		if err := json.Unmarshal([]byte(permsJSON), &token.Permissions); err != nil {
			return nil, fmt.Errorf("unmarshal permissions: %w", err)
		}

		if lastUsedAt.Valid {
			token.LastUsedAt = &lastUsedAt.Time
		}
		if expiresAt.Valid {
			token.ExpiresAt = &expiresAt.Time
		}

		tokens = append(tokens, token)
	}

	return tokens, nil
}

// Delete deletes a token by ID.
func (s *APITokenStore) Delete(id string) error {
	result, err := s.db.Exec("DELETE FROM api_tokens WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete token: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("token not found")
	}

	return nil
}

// DeleteExpired deletes all expired tokens.
func (s *APITokenStore) DeleteExpired() (int64, error) {
	result, err := s.db.Exec("DELETE FROM api_tokens WHERE expires_at IS NOT NULL AND expires_at < ?", time.Now())
	if err != nil {
		return 0, fmt.Errorf("delete expired tokens: %w", err)
	}

	count, _ := result.RowsAffected()
	return count, nil
}

// Count returns the total number of tokens.
func (s *APITokenStore) Count() (int, error) {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM api_tokens").Scan(&count); err != nil {
		return 0, fmt.Errorf("count tokens: %w", err)
	}
	return count, nil
}

// UpdatePermissions updates the permissions for a token.
func (s *APITokenStore) UpdatePermissions(id string, permissions []string) error {
	permsJSON, err := json.Marshal(permissions)
	if err != nil {
		return fmt.Errorf("marshal permissions: %w", err)
	}

	result, err := s.db.Exec("UPDATE api_tokens SET permissions = ? WHERE id = ?", string(permsJSON), id)
	if err != nil {
		return fmt.Errorf("update permissions: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("token not found")
	}

	return nil
}
