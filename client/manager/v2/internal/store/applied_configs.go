// Package store provides database access for applied configurations.
package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// AppliedConfigStatus represents the status of an applied configuration.
type AppliedConfigStatus string

const (
	AppliedConfigPending      AppliedConfigStatus = "pending"
	AppliedConfigDistributing AppliedConfigStatus = "distributing"
	AppliedConfigActive       AppliedConfigStatus = "active"
	AppliedConfigExpired      AppliedConfigStatus = "expired"
	AppliedConfigRevoked      AppliedConfigStatus = "revoked"
	AppliedConfigRolledBack   AppliedConfigStatus = "rolled_back"
)

// ConfigTargets defines which nodes should receive the configuration.
type ConfigTargets struct {
	Roles   []string `json:"roles,omitempty"`
	Regions []string `json:"regions,omitempty"`
	NodeIDs []string `json:"node_ids,omitempty"`
}

// ConfigAction represents a single configuration action.
type ConfigAction struct {
	Action string      `json:"action"`
	Value  interface{} `json:"value"`
}

// AppliedConfig represents a crisis response configuration.
type AppliedConfig struct {
	ID              string              `json:"id"`
	FromTestplan    *string             `json:"from_testplan,omitempty"`
	Targets         ConfigTargets       `json:"targets"`
	Actions         []ConfigAction      `json:"actions"`
	DurationSeconds int                 `json:"duration_seconds"`
	Rationale       string              `json:"rationale"`
	Status          AppliedConfigStatus `json:"status"`
	SignerKeyID     string              `json:"signer_key_id"`
	Signature       []byte              `json:"signature"`
	ExpectedNodes   int                 `json:"expected_nodes"`
	AppliedNodes    int                 `json:"applied_nodes"`
	RollbackOf      *string             `json:"rollback_of,omitempty"`
	RolledBackBy    *string             `json:"rolled_back_by,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	ExpiresAt       time.Time           `json:"expires_at"`
}

// ConfigApplication tracks the application of a config to a specific node.
type ConfigApplication struct {
	ID               string     `json:"id"`
	ConfigID         string     `json:"config_id"`
	NodeID           string     `json:"node_id"`
	Status           string     `json:"status"` // pending, applied, failed, rolled_back
	AppliedAt        *time.Time `json:"applied_at,omitempty"`
	Error            string     `json:"error,omitempty"`
	NodeAckSignature []byte     `json:"node_ack_signature,omitempty"`
}

// AppliedConfigStore provides operations for applied configurations.
type AppliedConfigStore struct {
	db *DB
}

// NewAppliedConfigStore creates a new AppliedConfigStore.
func NewAppliedConfigStore(db *DB) *AppliedConfigStore {
	return &AppliedConfigStore{db: db}
}

// Create creates a new applied configuration.
func (s *AppliedConfigStore) Create(config *AppliedConfig) error {
	if config.ID == "" {
		config.ID = uuid.New().String()
	}
	if config.CreatedAt.IsZero() {
		config.CreatedAt = time.Now()
	}
	if config.ExpiresAt.IsZero() {
		config.ExpiresAt = config.CreatedAt.Add(time.Duration(config.DurationSeconds) * time.Second)
	}

	targetsJSON, err := json.Marshal(config.Targets)
	if err != nil {
		return fmt.Errorf("marshal targets: %w", err)
	}

	actionsJSON, err := json.Marshal(config.Actions)
	if err != nil {
		return fmt.Errorf("marshal actions: %w", err)
	}

	_, err = s.db.Exec(`
		INSERT INTO applied_configs (
			id, from_testplan, targets_json, actions_json, duration_seconds, rationale,
			status, signer_key_id, signature, expected_nodes, applied_nodes,
			rollback_of, rolled_back_by, created_at, expires_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, config.ID, config.FromTestplan, string(targetsJSON), string(actionsJSON),
		config.DurationSeconds, config.Rationale, config.Status, config.SignerKeyID,
		config.Signature, config.ExpectedNodes, config.AppliedNodes,
		config.RollbackOf, config.RolledBackBy, config.CreatedAt, config.ExpiresAt)

	if err != nil {
		return fmt.Errorf("create applied config: %w", err)
	}

	return nil
}

// Get retrieves an applied configuration by ID.
func (s *AppliedConfigStore) Get(id string) (*AppliedConfig, error) {
	config := &AppliedConfig{}
	var targetsJSON, actionsJSON string
	var fromTestplan, rollbackOf, rolledBackBy sql.NullString

	err := s.db.QueryRow(`
		SELECT id, from_testplan, targets_json, actions_json, duration_seconds, rationale,
		       status, signer_key_id, signature, expected_nodes, applied_nodes,
		       rollback_of, rolled_back_by, created_at, expires_at
		FROM applied_configs WHERE id = ?
	`, id).Scan(&config.ID, &fromTestplan, &targetsJSON, &actionsJSON,
		&config.DurationSeconds, &config.Rationale, &config.Status, &config.SignerKeyID,
		&config.Signature, &config.ExpectedNodes, &config.AppliedNodes,
		&rollbackOf, &rolledBackBy, &config.CreatedAt, &config.ExpiresAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get applied config: %w", err)
	}

	if fromTestplan.Valid {
		config.FromTestplan = &fromTestplan.String
	}
	if rollbackOf.Valid {
		config.RollbackOf = &rollbackOf.String
	}
	if rolledBackBy.Valid {
		config.RolledBackBy = &rolledBackBy.String
	}

	if err := json.Unmarshal([]byte(targetsJSON), &config.Targets); err != nil {
		return nil, fmt.Errorf("unmarshal targets: %w", err)
	}
	if err := json.Unmarshal([]byte(actionsJSON), &config.Actions); err != nil {
		return nil, fmt.Errorf("unmarshal actions: %w", err)
	}

	return config, nil
}

// List retrieves applied configurations with optional filtering.
func (s *AppliedConfigStore) List(filter AppliedConfigFilter) ([]AppliedConfig, error) {
	query := `
		SELECT id, from_testplan, targets_json, actions_json, duration_seconds, rationale,
		       status, signer_key_id, signature, expected_nodes, applied_nodes,
		       rollback_of, rolled_back_by, created_at, expires_at
		FROM applied_configs WHERE 1=1
	`
	var args []interface{}

	if filter.Status != "" {
		query += " AND status = ?"
		args = append(args, filter.Status)
	}
	if filter.SignerKeyID != "" {
		query += " AND signer_key_id = ?"
		args = append(args, filter.SignerKeyID)
	}
	if filter.ActiveOnly {
		query += " AND status IN ('pending', 'distributing', 'active')"
	}

	query += " ORDER BY created_at DESC"

	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", filter.Limit)
	}
	if filter.Offset > 0 {
		query += fmt.Sprintf(" OFFSET %d", filter.Offset)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list applied configs: %w", err)
	}
	defer rows.Close()

	var configs []AppliedConfig
	for rows.Next() {
		var config AppliedConfig
		var targetsJSON, actionsJSON string
		var fromTestplan, rollbackOf, rolledBackBy sql.NullString

		if err := rows.Scan(&config.ID, &fromTestplan, &targetsJSON, &actionsJSON,
			&config.DurationSeconds, &config.Rationale, &config.Status, &config.SignerKeyID,
			&config.Signature, &config.ExpectedNodes, &config.AppliedNodes,
			&rollbackOf, &rolledBackBy, &config.CreatedAt, &config.ExpiresAt); err != nil {
			return nil, fmt.Errorf("scan applied config: %w", err)
		}

		if fromTestplan.Valid {
			config.FromTestplan = &fromTestplan.String
		}
		if rollbackOf.Valid {
			config.RollbackOf = &rollbackOf.String
		}
		if rolledBackBy.Valid {
			config.RolledBackBy = &rolledBackBy.String
		}

		if err := json.Unmarshal([]byte(targetsJSON), &config.Targets); err != nil {
			return nil, fmt.Errorf("unmarshal targets: %w", err)
		}
		if err := json.Unmarshal([]byte(actionsJSON), &config.Actions); err != nil {
			return nil, fmt.Errorf("unmarshal actions: %w", err)
		}

		configs = append(configs, config)
	}

	return configs, nil
}

// UpdateStatus updates the status of an applied configuration.
func (s *AppliedConfigStore) UpdateStatus(id string, status AppliedConfigStatus) error {
	result, err := s.db.Exec("UPDATE applied_configs SET status = ? WHERE id = ?", status, id)
	if err != nil {
		return fmt.Errorf("update status: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("applied config not found")
	}

	return nil
}

// Revoke revokes an applied configuration.
func (s *AppliedConfigStore) Revoke(id string) error {
	return s.UpdateStatus(id, AppliedConfigRevoked)
}

// SetRolledBackBy marks a config as rolled back by another config.
func (s *AppliedConfigStore) SetRolledBackBy(id, rolledBackByID string) error {
	result, err := s.db.Exec(`
		UPDATE applied_configs SET status = 'rolled_back', rolled_back_by = ?
		WHERE id = ? AND status = 'active'
	`, rolledBackByID, id)
	if err != nil {
		return fmt.Errorf("set rolled back by: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("applied config not found or not active")
	}

	return nil
}

// CreateApplication creates a config application record.
func (s *AppliedConfigStore) CreateApplication(app *ConfigApplication) error {
	if app.ID == "" {
		app.ID = uuid.New().String()
	}

	_, err := s.db.Exec(`
		INSERT INTO config_applications (id, config_id, node_id, status, applied_at, error, node_ack_signature)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, app.ID, app.ConfigID, app.NodeID, app.Status, app.AppliedAt, app.Error, app.NodeAckSignature)

	if err != nil {
		return fmt.Errorf("create config application: %w", err)
	}

	return nil
}

// UpdateApplication updates a config application record.
func (s *AppliedConfigStore) UpdateApplication(configID, nodeID, status string, appliedAt *time.Time, errMsg string) error {
	_, err := s.db.Exec(`
		UPDATE config_applications SET status = ?, applied_at = ?, error = ?
		WHERE config_id = ? AND node_id = ?
	`, status, appliedAt, errMsg, configID, nodeID)

	if err != nil {
		return fmt.Errorf("update config application: %w", err)
	}

	return nil
}

// ListApplications retrieves config applications for a config.
func (s *AppliedConfigStore) ListApplications(configID string) ([]ConfigApplication, error) {
	rows, err := s.db.Query(`
		SELECT id, config_id, node_id, status, applied_at, error, node_ack_signature
		FROM config_applications WHERE config_id = ?
		ORDER BY node_id
	`, configID)
	if err != nil {
		return nil, fmt.Errorf("list config applications: %w", err)
	}
	defer rows.Close()

	var apps []ConfigApplication
	for rows.Next() {
		var app ConfigApplication
		var appliedAt sql.NullTime
		var errMsg sql.NullString
		var ackSig []byte

		if err := rows.Scan(&app.ID, &app.ConfigID, &app.NodeID, &app.Status, &appliedAt, &errMsg, &ackSig); err != nil {
			return nil, fmt.Errorf("scan config application: %w", err)
		}

		if appliedAt.Valid {
			app.AppliedAt = &appliedAt.Time
		}
		if errMsg.Valid {
			app.Error = errMsg.String
		}
		app.NodeAckSignature = ackSig

		apps = append(apps, app)
	}

	return apps, nil
}

// AppliedConfigFilter contains filtering options for listing applied configs.
type AppliedConfigFilter struct {
	Status      AppliedConfigStatus
	SignerKeyID string
	ActiveOnly  bool
	Limit       int
	Offset      int
}
