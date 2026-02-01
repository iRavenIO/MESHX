package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ProviderAccount represents a cloud provider account with credentials
// stored securely in the system keychain.
type ProviderAccount struct {
	ID             string    `json:"id"`
	ProviderType   string    `json:"provider_type"`
	Name           string    `json:"name"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	LastVerifiedAt *time.Time `json:"last_verified_at,omitempty"`
}

// ProviderAccountStatus constants.
const (
	ProviderStatusActive   = "ACTIVE"
	ProviderStatusInvalid  = "INVALID"
	ProviderStatusDisabled = "DISABLED"
)

// ProviderType constants.
const (
	ProviderTypeDigitalOcean = "digitalocean"
	ProviderTypeAWS          = "aws"
	ProviderTypeGCP          = "gcp"
)

// ProviderAccountStore manages provider account metadata in SQLite.
// SECURITY: Credentials are stored separately in macOS Keychain, never in this database.
type ProviderAccountStore struct {
	db *sql.DB
}

// NewProviderAccountStore creates a new provider account store.
func NewProviderAccountStore(db *sql.DB) *ProviderAccountStore {
	return &ProviderAccountStore{db: db}
}

// Create adds a new provider account.
func (s *ProviderAccountStore) Create(account ProviderAccount) error {
	if account.ID == "" {
		account.ID = uuid.New().String()
	}
	if account.Status == "" {
		account.Status = ProviderStatusActive
	}

	_, err := s.db.Exec(`
		INSERT INTO provider_accounts (id, provider_type, name, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, account.ID, account.ProviderType, account.Name, account.Status, time.Now(), time.Now())

	if err != nil {
		return fmt.Errorf("failed to create provider account: %w", err)
	}

	return nil
}

// Get retrieves a provider account by ID.
func (s *ProviderAccountStore) Get(id string) (ProviderAccount, error) {
	var account ProviderAccount
	var lastVerified sql.NullTime

	err := s.db.QueryRow(`
		SELECT id, provider_type, name, status, created_at, updated_at, last_verified_at
		FROM provider_accounts
		WHERE id = ?
	`, id).Scan(&account.ID, &account.ProviderType, &account.Name, &account.Status,
		&account.CreatedAt, &account.UpdatedAt, &lastVerified)

	if err == sql.ErrNoRows {
		return ProviderAccount{}, fmt.Errorf("provider account not found: %s", id)
	}
	if err != nil {
		return ProviderAccount{}, fmt.Errorf("failed to get provider account: %w", err)
	}

	if lastVerified.Valid {
		account.LastVerifiedAt = &lastVerified.Time
	}

	return account, nil
}

// GetByTypeAndName retrieves a provider account by type and name.
func (s *ProviderAccountStore) GetByTypeAndName(providerType, name string) (ProviderAccount, error) {
	var account ProviderAccount
	var lastVerified sql.NullTime

	err := s.db.QueryRow(`
		SELECT id, provider_type, name, status, created_at, updated_at, last_verified_at
		FROM provider_accounts
		WHERE provider_type = ? AND name = ?
	`, providerType, name).Scan(&account.ID, &account.ProviderType, &account.Name, &account.Status,
		&account.CreatedAt, &account.UpdatedAt, &lastVerified)

	if err == sql.ErrNoRows {
		return ProviderAccount{}, fmt.Errorf("provider account not found: %s/%s", providerType, name)
	}
	if err != nil {
		return ProviderAccount{}, fmt.Errorf("failed to get provider account: %w", err)
	}

	if lastVerified.Valid {
		account.LastVerifiedAt = &lastVerified.Time
	}

	return account, nil
}

// List returns all provider accounts, optionally filtered by type or status.
func (s *ProviderAccountStore) List(providerType, status string) ([]ProviderAccount, error) {
	query := `
		SELECT id, provider_type, name, status, created_at, updated_at, last_verified_at
		FROM provider_accounts
		WHERE 1=1
	`
	args := []interface{}{}

	if providerType != "" {
		query += " AND provider_type = ?"
		args = append(args, providerType)
	}

	if status != "" {
		query += " AND status = ?"
		args = append(args, status)
	}

	query += " ORDER BY created_at DESC"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list provider accounts: %w", err)
	}
	defer rows.Close()

	var accounts []ProviderAccount
	for rows.Next() {
		var account ProviderAccount
		var lastVerified sql.NullTime

		if err := rows.Scan(&account.ID, &account.ProviderType, &account.Name, &account.Status,
			&account.CreatedAt, &account.UpdatedAt, &lastVerified); err != nil {
			return nil, fmt.Errorf("failed to scan provider account: %w", err)
		}

		if lastVerified.Valid {
			account.LastVerifiedAt = &lastVerified.Time
		}

		accounts = append(accounts, account)
	}

	return accounts, nil
}

// UpdateStatus updates the status and last_verified_at timestamp.
func (s *ProviderAccountStore) UpdateStatus(id, status string) error {
	now := time.Now()
	_, err := s.db.Exec(`
		UPDATE provider_accounts
		SET status = ?, last_verified_at = ?, updated_at = ?
		WHERE id = ?
	`, status, now, now, id)

	if err != nil {
		return fmt.Errorf("failed to update provider account status: %w", err)
	}

	return nil
}

// Delete removes a provider account.
// SECURITY: Caller must also delete credentials from keychain.
func (s *ProviderAccountStore) Delete(id string) error {
	_, err := s.db.Exec(`DELETE FROM provider_accounts WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("failed to delete provider account: %w", err)
	}
	return nil
}
