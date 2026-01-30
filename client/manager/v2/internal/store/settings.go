package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

// SettingsStore provides operations for key-value settings.
type SettingsStore struct {
	db *DB
}

// NewSettingsStore creates a new SettingsStore.
func NewSettingsStore(db *DB) *SettingsStore {
	return &SettingsStore{db: db}
}

// Get retrieves a setting by key.
// Returns nil if the key doesn't exist.
func (s *SettingsStore) Get(key string) (interface{}, error) {
	var valueJSON string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&valueJSON)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get setting: %w", err)
	}

	var value interface{}
	if err := json.Unmarshal([]byte(valueJSON), &value); err != nil {
		return nil, fmt.Errorf("unmarshal setting: %w", err)
	}

	return value, nil
}

// GetString retrieves a string setting.
func (s *SettingsStore) GetString(key string) (string, error) {
	value, err := s.Get(key)
	if err != nil {
		return "", err
	}
	if value == nil {
		return "", nil
	}
	if str, ok := value.(string); ok {
		return str, nil
	}
	return "", fmt.Errorf("setting %s is not a string", key)
}

// GetInt retrieves an integer setting.
func (s *SettingsStore) GetInt(key string) (int, error) {
	value, err := s.Get(key)
	if err != nil {
		return 0, err
	}
	if value == nil {
		return 0, nil
	}
	// JSON numbers are float64
	if f, ok := value.(float64); ok {
		return int(f), nil
	}
	return 0, fmt.Errorf("setting %s is not an integer", key)
}

// GetBool retrieves a boolean setting.
func (s *SettingsStore) GetBool(key string) (bool, error) {
	value, err := s.Get(key)
	if err != nil {
		return false, err
	}
	if value == nil {
		return false, nil
	}
	if b, ok := value.(bool); ok {
		return b, nil
	}
	return false, fmt.Errorf("setting %s is not a boolean", key)
}

// Set stores a setting.
func (s *SettingsStore) Set(key string, value interface{}) error {
	valueJSON, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("marshal setting: %w", err)
	}

	_, err = s.db.Exec(`
		INSERT INTO settings (key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, key, string(valueJSON))

	if err != nil {
		return fmt.Errorf("set setting: %w", err)
	}

	return nil
}

// Delete deletes a setting.
func (s *SettingsStore) Delete(key string) error {
	_, err := s.db.Exec("DELETE FROM settings WHERE key = ?", key)
	if err != nil {
		return fmt.Errorf("delete setting: %w", err)
	}
	return nil
}

// All retrieves all settings as a map.
func (s *SettingsStore) All() (map[string]interface{}, error) {
	rows, err := s.db.Query("SELECT key, value FROM settings")
	if err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	defer rows.Close()

	settings := make(map[string]interface{})
	for rows.Next() {
		var key, valueJSON string
		if err := rows.Scan(&key, &valueJSON); err != nil {
			return nil, fmt.Errorf("scan setting: %w", err)
		}

		var value interface{}
		if err := json.Unmarshal([]byte(valueJSON), &value); err != nil {
			return nil, fmt.Errorf("unmarshal setting %s: %w", key, err)
		}

		settings[key] = value
	}

	return settings, nil
}

// Common setting keys
const (
	SettingTheme                = "theme"
	SettingSessionTimeoutMins   = "session_timeout_minutes"
	SettingMaxLoginAttempts     = "max_login_attempts"
	SettingLockoutDurationMins  = "lockout_duration_minutes"
	SettingSSHKeyPath           = "ssh_key_path"
	SettingSSHDefaultUser       = "ssh_default_user"
	SettingInstallGitRef        = "install_git_ref"
	SettingInstallGitToken      = "install_git_token"
)

// AppSettings contains all application settings.
type AppSettings struct {
	Theme                string `json:"theme"`
	SessionTimeoutMins   int    `json:"session_timeout_minutes"`
	MaxLoginAttempts     int    `json:"max_login_attempts"`
	LockoutDurationMins  int    `json:"lockout_duration_minutes"`
}

// GetAppSettings retrieves all application settings.
func (s *SettingsStore) GetAppSettings() (*AppSettings, error) {
	settings := &AppSettings{
		Theme:                "dark",
		SessionTimeoutMins:   15,
		MaxLoginAttempts:     5,
		LockoutDurationMins:  5,
	}

	if theme, err := s.GetString(SettingTheme); err == nil && theme != "" {
		settings.Theme = theme
	}
	if timeout, err := s.GetInt(SettingSessionTimeoutMins); err == nil && timeout > 0 {
		settings.SessionTimeoutMins = timeout
	}
	if attempts, err := s.GetInt(SettingMaxLoginAttempts); err == nil && attempts > 0 {
		settings.MaxLoginAttempts = attempts
	}
	if lockout, err := s.GetInt(SettingLockoutDurationMins); err == nil && lockout > 0 {
		settings.LockoutDurationMins = lockout
	}

	return settings, nil
}

// SetAppSettings saves all application settings.
func (s *SettingsStore) SetAppSettings(settings *AppSettings) error {
	if err := s.Set(SettingTheme, settings.Theme); err != nil {
		return err
	}
	if err := s.Set(SettingSessionTimeoutMins, settings.SessionTimeoutMins); err != nil {
		return err
	}
	if err := s.Set(SettingMaxLoginAttempts, settings.MaxLoginAttempts); err != nil {
		return err
	}
	if err := s.Set(SettingLockoutDurationMins, settings.LockoutDurationMins); err != nil {
		return err
	}
	return nil
}

// SSHSettings contains SSH-related settings.
type SSHSettings struct {
	KeyPath     string `json:"key_path"`
	DefaultUser string `json:"default_user"`
	GitRef      string `json:"git_ref"`
	GitToken    string `json:"git_token,omitempty"` // GitHub token for private repos
}

// GetSSHSettings retrieves SSH settings.
func (s *SettingsStore) GetSSHSettings() (*SSHSettings, error) {
	settings := &SSHSettings{
		KeyPath:     "~/.ssh/id_ed25519",
		DefaultUser: "root",
		GitRef:      "main",
	}

	if keyPath, err := s.GetString(SettingSSHKeyPath); err == nil && keyPath != "" {
		settings.KeyPath = keyPath
	}
	if user, err := s.GetString(SettingSSHDefaultUser); err == nil && user != "" {
		settings.DefaultUser = user
	}
	if gitRef, err := s.GetString(SettingInstallGitRef); err == nil && gitRef != "" {
		settings.GitRef = gitRef
	}
	if gitToken, err := s.GetString(SettingInstallGitToken); err == nil && gitToken != "" {
		settings.GitToken = gitToken
	}

	return settings, nil
}

// SetSSHSettings saves SSH settings.
func (s *SettingsStore) SetSSHSettings(settings *SSHSettings) error {
	if err := s.Set(SettingSSHKeyPath, settings.KeyPath); err != nil {
		return err
	}
	if err := s.Set(SettingSSHDefaultUser, settings.DefaultUser); err != nil {
		return err
	}
	if err := s.Set(SettingInstallGitRef, settings.GitRef); err != nil {
		return err
	}
	if settings.GitToken != "" {
		if err := s.Set(SettingInstallGitToken, settings.GitToken); err != nil {
			return err
		}
	}
	return nil
}
