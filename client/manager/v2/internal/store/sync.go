package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// SyncOperationType represents the type of sync operation.
type SyncOperationType string

const (
	SyncTypeFullSync           SyncOperationType = "full_sync"
	SyncTypeAddNodeBroadcast   SyncOperationType = "add_node_broadcast"
	SyncTypeRemoveNodeBroadcast SyncOperationType = "remove_node_broadcast"
	SyncTypeKeyRotation        SyncOperationType = "key_rotation"
)

// SyncOperationStatus represents the status of a sync operation.
type SyncOperationStatus string

const (
	SyncStatusPending    SyncOperationStatus = "pending"
	SyncStatusInProgress SyncOperationStatus = "in_progress"
	SyncStatusCompleted  SyncOperationStatus = "completed"
	SyncStatusFailed     SyncOperationStatus = "failed"
	SyncStatusPartial    SyncOperationStatus = "partial"
)

// SyncOperation represents a network synchronization operation.
type SyncOperation struct {
	ID              string              `json:"id"`
	Type            SyncOperationType   `json:"type"`
	Status          SyncOperationStatus `json:"status"`
	InitiatedBy     string              `json:"initiated_by"`
	InitiatedAt     time.Time           `json:"initiated_at"`
	CompletedAt     *time.Time          `json:"completed_at,omitempty"`
	TargetNodes     []string            `json:"target_nodes"`
	SuccessfulNodes []string            `json:"successful_nodes"`
	FailedNodes     []FailedNode        `json:"failed_nodes"`
	Payload         json.RawMessage     `json:"payload,omitempty"`
	ErrorMessage    string              `json:"error_message,omitempty"`
	Metadata        map[string]string   `json:"metadata,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
}

// FailedNode represents a node that failed during sync with the reason.
type FailedNode struct {
	NodeID string `json:"node_id"`
	Reason string `json:"reason"`
}

// SyncStore provides operations for sync_operations table.
type SyncStore struct {
	db *DB
}

// NewSyncStore creates a new SyncStore.
func NewSyncStore(db *DB) *SyncStore {
	return &SyncStore{db: db}
}

// Create creates a new sync operation.
func (s *SyncStore) Create(op *SyncOperation) error {
	if op.ID == "" {
		op.ID = uuid.New().String()
	}

	if op.Status == "" {
		op.Status = SyncStatusPending
	}

	targetNodesJSON, _ := json.Marshal(op.TargetNodes)
	successfulNodesJSON, _ := json.Marshal(op.SuccessfulNodes)
	failedNodesJSON, _ := json.Marshal(op.FailedNodes)
	metadataJSON, _ := json.Marshal(op.Metadata)

	_, err := s.db.Exec(`
		INSERT INTO sync_operations (id, type, status, initiated_by, initiated_at, target_nodes, successful_nodes, failed_nodes, payload, error_message, metadata)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, op.ID, op.Type, op.Status, op.InitiatedBy, op.InitiatedAt, string(targetNodesJSON), string(successfulNodesJSON), string(failedNodesJSON), string(op.Payload), op.ErrorMessage, string(metadataJSON))

	if err != nil {
		return fmt.Errorf("create sync operation: %w", err)
	}

	return nil
}

// Get retrieves a sync operation by ID.
func (s *SyncStore) Get(id string) (*SyncOperation, error) {
	op := &SyncOperation{}
	var completedAt sql.NullTime
	var targetNodesJSON, successfulNodesJSON, failedNodesJSON, payloadJSON, metadataJSON, errorMessage sql.NullString

	err := s.db.QueryRow(`
		SELECT id, type, status, initiated_by, initiated_at, completed_at, target_nodes, successful_nodes, failed_nodes, payload, error_message, metadata, created_at, updated_at
		FROM sync_operations WHERE id = ?
	`, id).Scan(
		&op.ID, &op.Type, &op.Status, &op.InitiatedBy, &op.InitiatedAt, &completedAt,
		&targetNodesJSON, &successfulNodesJSON, &failedNodesJSON, &payloadJSON, &errorMessage, &metadataJSON,
		&op.CreatedAt, &op.UpdatedAt,
	)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get sync operation: %w", err)
	}

	if completedAt.Valid {
		op.CompletedAt = &completedAt.Time
	}
	op.ErrorMessage = errorMessage.String

	// Parse JSON fields
	if targetNodesJSON.Valid && targetNodesJSON.String != "" {
		json.Unmarshal([]byte(targetNodesJSON.String), &op.TargetNodes)
	}
	if successfulNodesJSON.Valid && successfulNodesJSON.String != "" {
		json.Unmarshal([]byte(successfulNodesJSON.String), &op.SuccessfulNodes)
	}
	if failedNodesJSON.Valid && failedNodesJSON.String != "" {
		json.Unmarshal([]byte(failedNodesJSON.String), &op.FailedNodes)
	}
	if payloadJSON.Valid && payloadJSON.String != "" {
		op.Payload = json.RawMessage(payloadJSON.String)
	}
	if metadataJSON.Valid && metadataJSON.String != "" {
		json.Unmarshal([]byte(metadataJSON.String), &op.Metadata)
	}

	return op, nil
}

// Update updates a sync operation.
func (s *SyncStore) Update(op *SyncOperation) error {
	targetNodesJSON, _ := json.Marshal(op.TargetNodes)
	successfulNodesJSON, _ := json.Marshal(op.SuccessfulNodes)
	failedNodesJSON, _ := json.Marshal(op.FailedNodes)
	metadataJSON, _ := json.Marshal(op.Metadata)

	result, err := s.db.Exec(`
		UPDATE sync_operations SET
			status = ?, completed_at = ?, target_nodes = ?, successful_nodes = ?, failed_nodes = ?,
			payload = ?, error_message = ?, metadata = ?, updated_at = ?
		WHERE id = ?
	`, op.Status, op.CompletedAt, string(targetNodesJSON), string(successfulNodesJSON), string(failedNodesJSON),
		string(op.Payload), op.ErrorMessage, string(metadataJSON), time.Now(), op.ID)

	if err != nil {
		return fmt.Errorf("update sync operation: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("sync operation not found")
	}

	return nil
}

// MarkCompleted marks a sync operation as completed with results.
func (s *SyncStore) MarkCompleted(id string, successful []string, failed []FailedNode) error {
	now := time.Now()
	status := SyncStatusCompleted
	if len(failed) > 0 && len(successful) > 0 {
		status = SyncStatusPartial
	} else if len(failed) > 0 && len(successful) == 0 {
		status = SyncStatusFailed
	}

	successfulJSON, _ := json.Marshal(successful)
	failedJSON, _ := json.Marshal(failed)

	result, err := s.db.Exec(`
		UPDATE sync_operations SET status = ?, completed_at = ?, successful_nodes = ?, failed_nodes = ?, updated_at = ?
		WHERE id = ?
	`, status, now, string(successfulJSON), string(failedJSON), now, id)

	if err != nil {
		return fmt.Errorf("mark completed: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("sync operation not found")
	}

	return nil
}

// MarkFailed marks a sync operation as failed with an error message.
func (s *SyncStore) MarkFailed(id string, errorMsg string) error {
	now := time.Now()
	result, err := s.db.Exec(`
		UPDATE sync_operations SET status = ?, completed_at = ?, error_message = ?, updated_at = ?
		WHERE id = ?
	`, SyncStatusFailed, now, errorMsg, now, id)

	if err != nil {
		return fmt.Errorf("mark failed: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("sync operation not found")
	}

	return nil
}

// List retrieves sync operations with optional filtering.
func (s *SyncStore) List(filter SyncFilter) ([]SyncOperation, error) {
	query := `
		SELECT id, type, status, initiated_by, initiated_at, completed_at, target_nodes, successful_nodes, failed_nodes, payload, error_message, metadata, created_at, updated_at
		FROM sync_operations WHERE 1=1
	`
	var args []interface{}

	if filter.Type != "" {
		query += " AND type = ?"
		args = append(args, filter.Type)
	}
	if filter.Status != "" {
		query += " AND status = ?"
		args = append(args, filter.Status)
	}
	if filter.InitiatedBy != "" {
		query += " AND initiated_by = ?"
		args = append(args, filter.InitiatedBy)
	}

	query += " ORDER BY initiated_at DESC"

	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", filter.Limit)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list sync operations: %w", err)
	}
	defer rows.Close()

	var ops []SyncOperation
	for rows.Next() {
		var op SyncOperation
		var completedAt sql.NullTime
		var targetNodesJSON, successfulNodesJSON, failedNodesJSON, payloadJSON, metadataJSON, errorMessage sql.NullString

		if err := rows.Scan(
			&op.ID, &op.Type, &op.Status, &op.InitiatedBy, &op.InitiatedAt, &completedAt,
			&targetNodesJSON, &successfulNodesJSON, &failedNodesJSON, &payloadJSON, &errorMessage, &metadataJSON,
			&op.CreatedAt, &op.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan sync operation: %w", err)
		}

		if completedAt.Valid {
			op.CompletedAt = &completedAt.Time
		}
		op.ErrorMessage = errorMessage.String

		// Parse JSON fields
		if targetNodesJSON.Valid && targetNodesJSON.String != "" {
			json.Unmarshal([]byte(targetNodesJSON.String), &op.TargetNodes)
		}
		if successfulNodesJSON.Valid && successfulNodesJSON.String != "" {
			json.Unmarshal([]byte(successfulNodesJSON.String), &op.SuccessfulNodes)
		}
		if failedNodesJSON.Valid && failedNodesJSON.String != "" {
			json.Unmarshal([]byte(failedNodesJSON.String), &op.FailedNodes)
		}
		if payloadJSON.Valid && payloadJSON.String != "" {
			op.Payload = json.RawMessage(payloadJSON.String)
		}
		if metadataJSON.Valid && metadataJSON.String != "" {
			json.Unmarshal([]byte(metadataJSON.String), &op.Metadata)
		}

		ops = append(ops, op)
	}

	return ops, nil
}

// GetLatestByType retrieves the most recent sync operation of a given type.
func (s *SyncStore) GetLatestByType(opType SyncOperationType) (*SyncOperation, error) {
	ops, err := s.List(SyncFilter{Type: opType, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(ops) == 0 {
		return nil, nil
	}
	return &ops[0], nil
}

// Delete deletes a sync operation by ID.
func (s *SyncStore) Delete(id string) error {
	result, err := s.db.Exec("DELETE FROM sync_operations WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete sync operation: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("sync operation not found")
	}

	return nil
}

// SyncFilter contains filtering options for listing sync operations.
type SyncFilter struct {
	Type        SyncOperationType
	Status      SyncOperationStatus
	InitiatedBy string
	Limit       int
}
