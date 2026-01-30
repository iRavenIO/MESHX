package store

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ProviderType represents a cloud provider.
type ProviderType string

const (
	ProviderDigitalOcean ProviderType = "digitalocean"
	ProviderAWS          ProviderType = "aws"
	ProviderGCP          ProviderType = "gcp"
	ProviderHetzner      ProviderType = "hetzner"
)

// ProviderAccount represents a cloud provider account.
type ProviderAccount struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Slug           string       `json:"slug"` // URL-safe identifier for naming
	Provider       ProviderType `json:"provider"`
	IsDefault      bool         `json:"is_default"`
	KeychainKey    string       `json:"keychain_key"` // Key in OS keychain for credentials
	SSHKeyPath     string       `json:"ssh_key_path"` // Path to SSH private key for remote install
	SSHUser        string       `json:"ssh_user"`     // SSH user for connections (default: root)
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
	LastVerifiedAt *time.Time   `json:"last_verified_at,omitempty"`
}

// ProviderAccountStore provides operations for provider accounts.
type ProviderAccountStore struct {
	db *DB
}

// NewProviderAccountStore creates a new ProviderAccountStore.
func NewProviderAccountStore(db *DB) *ProviderAccountStore {
	return &ProviderAccountStore{db: db}
}

// Create creates a new provider account.
func (s *ProviderAccountStore) Create(account *ProviderAccount) error {
	if account.ID == "" {
		account.ID = uuid.New().String()
	}
	if account.KeychainKey == "" {
		account.KeychainKey = fmt.Sprintf("meshx:provider:%s:%s", account.Provider, account.ID)
	}
	if account.Slug == "" {
		account.Slug = GenerateSlug(account.Name)
	}

	// If this is set as default, clear other defaults for this provider
	if account.IsDefault {
		_, err := s.db.Exec("UPDATE provider_accounts SET is_default = 0 WHERE provider = ?", account.Provider)
		if err != nil {
			return fmt.Errorf("clear default: %w", err)
		}
	}

	// Set default SSH user if not specified
	if account.SSHUser == "" {
		account.SSHUser = "root"
	}

	_, err := s.db.Exec(`
		INSERT INTO provider_accounts (id, name, slug, provider, is_default, keychain_key, ssh_key_path, ssh_user)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, account.ID, account.Name, account.Slug, account.Provider, account.IsDefault, account.KeychainKey, account.SSHKeyPath, account.SSHUser)

	if err != nil {
		return fmt.Errorf("create provider account: %w", err)
	}

	return nil
}

// Get retrieves a provider account by ID.
func (s *ProviderAccountStore) Get(id string) (*ProviderAccount, error) {
	account := &ProviderAccount{}
	var isDefault int
	var lastVerifiedAt sql.NullTime
	var slug, sshKeyPath, sshUser sql.NullString

	err := s.db.QueryRow(`
		SELECT id, name, slug, provider, is_default, keychain_key, ssh_key_path, ssh_user, created_at, updated_at, last_verified_at
		FROM provider_accounts WHERE id = ?
	`, id).Scan(&account.ID, &account.Name, &slug, &account.Provider, &isDefault, &account.KeychainKey, &sshKeyPath, &sshUser, &account.CreatedAt, &account.UpdatedAt, &lastVerifiedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get provider account: %w", err)
	}

	account.Slug = slug.String
	account.SSHKeyPath = sshKeyPath.String
	account.SSHUser = sshUser.String
	if account.SSHUser == "" {
		account.SSHUser = "root"
	}
	account.IsDefault = isDefault == 1
	if lastVerifiedAt.Valid {
		account.LastVerifiedAt = &lastVerifiedAt.Time
	}

	return account, nil
}

// GetDefault retrieves the default account for a provider.
func (s *ProviderAccountStore) GetDefault(provider ProviderType) (*ProviderAccount, error) {
	account := &ProviderAccount{}
	var isDefault int
	var lastVerifiedAt sql.NullTime
	var slug, sshKeyPath, sshUser sql.NullString

	err := s.db.QueryRow(`
		SELECT id, name, slug, provider, is_default, keychain_key, ssh_key_path, ssh_user, created_at, updated_at, last_verified_at
		FROM provider_accounts WHERE provider = ? AND is_default = 1
	`, provider).Scan(&account.ID, &account.Name, &slug, &account.Provider, &isDefault, &account.KeychainKey, &sshKeyPath, &sshUser, &account.CreatedAt, &account.UpdatedAt, &lastVerifiedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get default provider account: %w", err)
	}

	account.Slug = slug.String
	account.SSHKeyPath = sshKeyPath.String
	account.SSHUser = sshUser.String
	if account.SSHUser == "" {
		account.SSHUser = "root"
	}
	account.IsDefault = isDefault == 1
	if lastVerifiedAt.Valid {
		account.LastVerifiedAt = &lastVerifiedAt.Time
	}

	return account, nil
}

// List retrieves all provider accounts.
func (s *ProviderAccountStore) List() ([]ProviderAccount, error) {
	rows, err := s.db.Query(`
		SELECT id, name, slug, provider, is_default, keychain_key, ssh_key_path, ssh_user, created_at, updated_at, last_verified_at
		FROM provider_accounts ORDER BY provider, name
	`)
	if err != nil {
		return nil, fmt.Errorf("list provider accounts: %w", err)
	}
	defer rows.Close()

	var accounts []ProviderAccount
	for rows.Next() {
		var account ProviderAccount
		var isDefault int
		var lastVerifiedAt sql.NullTime
		var slug, sshKeyPath, sshUser sql.NullString

		if err := rows.Scan(&account.ID, &account.Name, &slug, &account.Provider, &isDefault, &account.KeychainKey, &sshKeyPath, &sshUser, &account.CreatedAt, &account.UpdatedAt, &lastVerifiedAt); err != nil {
			return nil, fmt.Errorf("scan provider account: %w", err)
		}

		account.Slug = slug.String
		account.SSHKeyPath = sshKeyPath.String
		account.SSHUser = sshUser.String
		if account.SSHUser == "" {
			account.SSHUser = "root"
		}
		account.IsDefault = isDefault == 1
		if lastVerifiedAt.Valid {
			account.LastVerifiedAt = &lastVerifiedAt.Time
		}

		accounts = append(accounts, account)
	}

	return accounts, nil
}

// ListByProvider retrieves all accounts for a specific provider.
func (s *ProviderAccountStore) ListByProvider(provider ProviderType) ([]ProviderAccount, error) {
	rows, err := s.db.Query(`
		SELECT id, name, slug, provider, is_default, keychain_key, ssh_key_path, ssh_user, created_at, updated_at, last_verified_at
		FROM provider_accounts WHERE provider = ? ORDER BY name
	`, provider)
	if err != nil {
		return nil, fmt.Errorf("list provider accounts by provider: %w", err)
	}
	defer rows.Close()

	var accounts []ProviderAccount
	for rows.Next() {
		var account ProviderAccount
		var isDefault int
		var lastVerifiedAt sql.NullTime
		var slug, sshKeyPath, sshUser sql.NullString

		if err := rows.Scan(&account.ID, &account.Name, &slug, &account.Provider, &isDefault, &account.KeychainKey, &sshKeyPath, &sshUser, &account.CreatedAt, &account.UpdatedAt, &lastVerifiedAt); err != nil {
			return nil, fmt.Errorf("scan provider account: %w", err)
		}

		account.Slug = slug.String
		account.SSHKeyPath = sshKeyPath.String
		account.SSHUser = sshUser.String
		if account.SSHUser == "" {
			account.SSHUser = "root"
		}
		account.IsDefault = isDefault == 1
		if lastVerifiedAt.Valid {
			account.LastVerifiedAt = &lastVerifiedAt.Time
		}

		accounts = append(accounts, account)
	}

	return accounts, nil
}

// Update updates a provider account.
func (s *ProviderAccountStore) Update(account *ProviderAccount) error {
	// If setting as default, clear other defaults
	if account.IsDefault {
		_, err := s.db.Exec("UPDATE provider_accounts SET is_default = 0 WHERE provider = ? AND id != ?", account.Provider, account.ID)
		if err != nil {
			return fmt.Errorf("clear default: %w", err)
		}
	}

	result, err := s.db.Exec(`
		UPDATE provider_accounts SET name = ?, is_default = ?, ssh_key_path = ?, ssh_user = ?
		WHERE id = ?
	`, account.Name, account.IsDefault, account.SSHKeyPath, account.SSHUser, account.ID)

	if err != nil {
		return fmt.Errorf("update provider account: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("provider account not found")
	}

	return nil
}

// SetDefault sets an account as the default for its provider.
func (s *ProviderAccountStore) SetDefault(id string) error {
	account, err := s.Get(id)
	if err != nil {
		return err
	}
	if account == nil {
		return errors.New("provider account not found")
	}

	// Clear other defaults
	_, err = s.db.Exec("UPDATE provider_accounts SET is_default = 0 WHERE provider = ?", account.Provider)
	if err != nil {
		return fmt.Errorf("clear defaults: %w", err)
	}

	// Set this one as default
	_, err = s.db.Exec("UPDATE provider_accounts SET is_default = 1 WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("set default: %w", err)
	}

	return nil
}

// UpdateLastVerified updates the last_verified_at timestamp.
func (s *ProviderAccountStore) UpdateLastVerified(id string, t time.Time) error {
	_, err := s.db.Exec("UPDATE provider_accounts SET last_verified_at = ? WHERE id = ?", t, id)
	if err != nil {
		return fmt.Errorf("update last verified: %w", err)
	}
	return nil
}

// Delete deletes a provider account by ID.
func (s *ProviderAccountStore) Delete(id string) error {
	result, err := s.db.Exec("DELETE FROM provider_accounts WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete provider account: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("provider account not found")
	}

	return nil
}

// Count returns the total number of provider accounts.
func (s *ProviderAccountStore) Count() (int, error) {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM provider_accounts").Scan(&count); err != nil {
		return 0, fmt.Errorf("count provider accounts: %w", err)
	}
	return count, nil
}

// CountByProvider returns a map of provider to count.
func (s *ProviderAccountStore) CountByProvider() (map[ProviderType]int, error) {
	rows, err := s.db.Query("SELECT provider, COUNT(*) FROM provider_accounts GROUP BY provider")
	if err != nil {
		return nil, fmt.Errorf("count by provider: %w", err)
	}
	defer rows.Close()

	result := make(map[ProviderType]int)
	for rows.Next() {
		var provider ProviderType
		var count int
		if err := rows.Scan(&provider, &count); err != nil {
			return nil, fmt.Errorf("scan count: %w", err)
		}
		result[provider] = count
	}

	return result, nil
}

// GenerateSlug creates a URL-safe slug from a name.
// Converts to lowercase, replaces spaces/underscores with dashes,
// removes non-alphanumeric chars (except dash), and collapses multiple dashes.
func GenerateSlug(name string) string {
	// Convert to lowercase
	slug := strings.ToLower(name)

	// Replace spaces and underscores with dashes
	slug = strings.ReplaceAll(slug, " ", "-")
	slug = strings.ReplaceAll(slug, "_", "-")

	// Remove non-alphanumeric characters (except dash)
	reg := regexp.MustCompile(`[^a-z0-9-]`)
	slug = reg.ReplaceAllString(slug, "")

	// Collapse multiple dashes
	reg = regexp.MustCompile(`-+`)
	slug = reg.ReplaceAllString(slug, "-")

	// Trim leading/trailing dashes
	slug = strings.Trim(slug, "-")

	// Limit length
	if len(slug) > 20 {
		slug = slug[:20]
	}

	return slug
}

// ProviderShortName returns a short identifier for the provider.
func ProviderShortName(p ProviderType) string {
	switch p {
	case ProviderDigitalOcean:
		return "do"
	case ProviderAWS:
		return "aws"
	case ProviderGCP:
		return "gcp"
	case ProviderHetzner:
		return "hz"
	default:
		return string(p)[:2]
	}
}
