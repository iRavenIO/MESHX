package store

import (
	"database/sql"
	"fmt"
	"time"
)

// AuditOutcome represents the outcome of an audited action.
type AuditOutcome string

const (
	AuditOutcomeSuccess AuditOutcome = "success"
	AuditOutcomeFailure AuditOutcome = "failure"
	AuditOutcomePending AuditOutcome = "pending"
	AuditOutcomeInfo    AuditOutcome = "info"
)

// AuditEntry represents an entry in the audit log.
type AuditEntry struct {
	ID           int64        `json:"id"`
	Timestamp    time.Time    `json:"timestamp"`
	Actor        string       `json:"actor"`
	Action       string       `json:"action"`
	ResourceType string       `json:"resource_type,omitempty"`
	ResourceID   string       `json:"resource_id,omitempty"`
	Detail       string       `json:"detail,omitempty"`
	Outcome      AuditOutcome `json:"outcome"`
	Error        string       `json:"error,omitempty"`
	IPAddress    string       `json:"ip_address,omitempty"`
}

// AuditStore provides operations for the audit log.
// Note: This is append-only by design. No update or delete operations.
type AuditStore struct {
	db *DB
}

// NewAuditStore creates a new AuditStore.
func NewAuditStore(db *DB) *AuditStore {
	return &AuditStore{db: db}
}

// Log creates a new audit entry.
func (s *AuditStore) Log(entry *AuditEntry) error {
	result, err := s.db.Exec(`
		INSERT INTO audit_log (actor, action, resource_type, resource_id, detail, outcome, error, ip_address)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, entry.Actor, entry.Action, entry.ResourceType, entry.ResourceID, entry.Detail, entry.Outcome, entry.Error, entry.IPAddress)

	if err != nil {
		return fmt.Errorf("log audit entry: %w", err)
	}

	id, _ := result.LastInsertId()
	entry.ID = id

	return nil
}

// LogSuccess is a convenience method for logging successful actions.
func (s *AuditStore) LogSuccess(actor, action, resourceType, resourceID, detail string) error {
	return s.Log(&AuditEntry{
		Actor:        actor,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Detail:       detail,
		Outcome:      AuditOutcomeSuccess,
	})
}

// Log is a convenience method for logging with explicit outcome.
// This is the preferred method for auth events.
func (s *AuditStore) LogWithOutcome(action, actor, resourceType, resourceID, detail string, outcome AuditOutcome) error {
	return s.Log(&AuditEntry{
		Actor:        actor,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Detail:       detail,
		Outcome:      outcome,
	})
}

// LogFailure is a convenience method for logging failed actions.
func (s *AuditStore) LogFailure(actor, action, resourceType, resourceID, detail, errMsg string) error {
	return s.Log(&AuditEntry{
		Actor:        actor,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Detail:       detail,
		Outcome:      AuditOutcomeFailure,
		Error:        errMsg,
	})
}

// List retrieves audit entries with filtering.
func (s *AuditStore) List(filter AuditFilter) ([]AuditEntry, error) {
	query := `
		SELECT id, timestamp, actor, action, resource_type, resource_id, detail, outcome, error, ip_address
		FROM audit_log WHERE 1=1
	`
	var args []interface{}

	if filter.Actor != "" {
		query += " AND actor = ?"
		args = append(args, filter.Actor)
	}
	if filter.Action != "" {
		query += " AND action = ?"
		args = append(args, filter.Action)
	}
	if filter.ResourceType != "" {
		query += " AND resource_type = ?"
		args = append(args, filter.ResourceType)
	}
	if filter.ResourceID != "" {
		query += " AND resource_id = ?"
		args = append(args, filter.ResourceID)
	}
	if filter.Outcome != "" {
		query += " AND outcome = ?"
		args = append(args, filter.Outcome)
	}
	if !filter.Since.IsZero() {
		query += " AND timestamp >= ?"
		args = append(args, filter.Since)
	}
	if !filter.Until.IsZero() {
		query += " AND timestamp <= ?"
		args = append(args, filter.Until)
	}
	if filter.Search != "" {
		query += " AND (action LIKE ? OR detail LIKE ? OR actor LIKE ?)"
		searchTerm := "%" + filter.Search + "%"
		args = append(args, searchTerm, searchTerm, searchTerm)
	}

	query += " ORDER BY timestamp DESC"

	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", filter.Limit)
	}
	if filter.Offset > 0 {
		query += fmt.Sprintf(" OFFSET %d", filter.Offset)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list audit entries: %w", err)
	}
	defer rows.Close()

	var entries []AuditEntry
	for rows.Next() {
		var entry AuditEntry
		var resourceType, resourceID, detail, errStr, ipAddress sql.NullString

		if err := rows.Scan(
			&entry.ID, &entry.Timestamp, &entry.Actor, &entry.Action,
			&resourceType, &resourceID, &detail, &entry.Outcome, &errStr, &ipAddress,
		); err != nil {
			return nil, fmt.Errorf("scan audit entry: %w", err)
		}

		entry.ResourceType = resourceType.String
		entry.ResourceID = resourceID.String
		entry.Detail = detail.String
		entry.Error = errStr.String
		entry.IPAddress = ipAddress.String

		entries = append(entries, entry)
	}

	return entries, nil
}

// Count returns the total number of audit entries matching the filter.
func (s *AuditStore) Count(filter AuditFilter) (int, error) {
	query := "SELECT COUNT(*) FROM audit_log WHERE 1=1"
	var args []interface{}

	if filter.Actor != "" {
		query += " AND actor = ?"
		args = append(args, filter.Actor)
	}
	if filter.Action != "" {
		query += " AND action = ?"
		args = append(args, filter.Action)
	}
	if filter.ResourceType != "" {
		query += " AND resource_type = ?"
		args = append(args, filter.ResourceType)
	}
	if filter.Outcome != "" {
		query += " AND outcome = ?"
		args = append(args, filter.Outcome)
	}
	if !filter.Since.IsZero() {
		query += " AND timestamp >= ?"
		args = append(args, filter.Since)
	}
	if !filter.Until.IsZero() {
		query += " AND timestamp <= ?"
		args = append(args, filter.Until)
	}

	var count int
	if err := s.db.QueryRow(query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("count audit entries: %w", err)
	}

	return count, nil
}

// Recent retrieves the most recent audit entries.
func (s *AuditStore) Recent(limit int) ([]AuditEntry, error) {
	return s.List(AuditFilter{Limit: limit})
}

// GetDistinctActions returns all distinct action types in the audit log.
func (s *AuditStore) GetDistinctActions() ([]string, error) {
	rows, err := s.db.Query("SELECT DISTINCT action FROM audit_log ORDER BY action")
	if err != nil {
		return nil, fmt.Errorf("get distinct actions: %w", err)
	}
	defer rows.Close()

	var actions []string
	for rows.Next() {
		var action string
		if err := rows.Scan(&action); err != nil {
			return nil, fmt.Errorf("scan action: %w", err)
		}
		actions = append(actions, action)
	}

	return actions, nil
}

// GetDistinctActors returns all distinct actors in the audit log.
func (s *AuditStore) GetDistinctActors() ([]string, error) {
	rows, err := s.db.Query("SELECT DISTINCT actor FROM audit_log ORDER BY actor")
	if err != nil {
		return nil, fmt.Errorf("get distinct actors: %w", err)
	}
	defer rows.Close()

	var actors []string
	for rows.Next() {
		var actor string
		if err := rows.Scan(&actor); err != nil {
			return nil, fmt.Errorf("scan actor: %w", err)
		}
		actors = append(actors, actor)
	}

	return actors, nil
}

// AuditFilter contains filtering options for listing audit entries.
type AuditFilter struct {
	Actor        string
	Action       string
	ResourceType string
	ResourceID   string
	Outcome      AuditOutcome
	Since        time.Time
	Until        time.Time
	Search       string
	Limit        int
	Offset       int
}
