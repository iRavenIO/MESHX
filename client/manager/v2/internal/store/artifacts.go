package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ArtifactType represents the type of artifact.
type ArtifactType string

const (
	ArtifactTypeEnrollment   ArtifactType = "enrollment"
	ArtifactTypeClientBundle ArtifactType = "client_bundle"
	ArtifactTypeRevocation   ArtifactType = "revocation"
	ArtifactTypeRotation     ArtifactType = "rotation"
)

// Artifact represents a cryptographic artifact (enrollment key, revocation cert, etc.).
type Artifact struct {
	ID         string       `json:"id"`
	NodeID     string       `json:"node_id"`
	Type       ArtifactType `json:"type"`
	Payload    []byte       `json:"-"` // Binary payload, not exposed in JSON
	Signature  []byte       `json:"-"` // Binary signature
	CreatedBy  string       `json:"created_by"`
	CreatedAt  time.Time    `json:"created_at"`
	ExpiresAt  *time.Time   `json:"expires_at,omitempty"`
	ConsumedAt *time.Time   `json:"consumed_at,omitempty"`
}

// IsExpired returns true if the artifact has expired.
func (a *Artifact) IsExpired() bool {
	if a.ExpiresAt == nil {
		return false
	}
	return time.Now().After(*a.ExpiresAt)
}

// IsConsumed returns true if the artifact has been consumed.
func (a *Artifact) IsConsumed() bool {
	return a.ConsumedAt != nil
}

// IsValid returns true if the artifact is valid (not expired and not consumed).
func (a *Artifact) IsValid() bool {
	return !a.IsExpired() && !a.IsConsumed()
}

// ArtifactStore provides operations for artifacts.
type ArtifactStore struct {
	db *DB
}

// NewArtifactStore creates a new ArtifactStore.
func NewArtifactStore(db *DB) *ArtifactStore {
	return &ArtifactStore{db: db}
}

// Create creates a new artifact.
func (s *ArtifactStore) Create(artifact *Artifact) error {
	if artifact.ID == "" {
		artifact.ID = uuid.New().String()
	}

	_, err := s.db.Exec(`
		INSERT INTO artifacts (id, node_id, type, payload, signature, created_by, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, artifact.ID, artifact.NodeID, artifact.Type, artifact.Payload, artifact.Signature, artifact.CreatedBy, artifact.ExpiresAt)

	if err != nil {
		return fmt.Errorf("create artifact: %w", err)
	}

	return nil
}

// Get retrieves an artifact by ID.
func (s *ArtifactStore) Get(id string) (*Artifact, error) {
	artifact := &Artifact{}
	var expiresAt, consumedAt sql.NullTime
	var signature []byte

	err := s.db.QueryRow(`
		SELECT id, node_id, type, payload, signature, created_by, created_at, expires_at, consumed_at
		FROM artifacts WHERE id = ?
	`, id).Scan(&artifact.ID, &artifact.NodeID, &artifact.Type, &artifact.Payload, &signature, &artifact.CreatedBy, &artifact.CreatedAt, &expiresAt, &consumedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get artifact: %w", err)
	}

	artifact.Signature = signature
	if expiresAt.Valid {
		artifact.ExpiresAt = &expiresAt.Time
	}
	if consumedAt.Valid {
		artifact.ConsumedAt = &consumedAt.Time
	}

	return artifact, nil
}

// GetByNode retrieves all artifacts for a node.
func (s *ArtifactStore) GetByNode(nodeID string) ([]Artifact, error) {
	rows, err := s.db.Query(`
		SELECT id, node_id, type, payload, signature, created_by, created_at, expires_at, consumed_at
		FROM artifacts WHERE node_id = ? ORDER BY created_at DESC
	`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("get artifacts by node: %w", err)
	}
	defer rows.Close()

	var artifacts []Artifact
	for rows.Next() {
		var artifact Artifact
		var expiresAt, consumedAt sql.NullTime
		var signature []byte

		if err := rows.Scan(&artifact.ID, &artifact.NodeID, &artifact.Type, &artifact.Payload, &signature, &artifact.CreatedBy, &artifact.CreatedAt, &expiresAt, &consumedAt); err != nil {
			return nil, fmt.Errorf("scan artifact: %w", err)
		}

		artifact.Signature = signature
		if expiresAt.Valid {
			artifact.ExpiresAt = &expiresAt.Time
		}
		if consumedAt.Valid {
			artifact.ConsumedAt = &consumedAt.Time
		}

		artifacts = append(artifacts, artifact)
	}

	return artifacts, nil
}

// GetLatestByNodeAndType retrieves the most recent artifact of a type for a node.
func (s *ArtifactStore) GetLatestByNodeAndType(nodeID string, artifactType ArtifactType) (*Artifact, error) {
	artifact := &Artifact{}
	var expiresAt, consumedAt sql.NullTime
	var signature []byte

	err := s.db.QueryRow(`
		SELECT id, node_id, type, payload, signature, created_by, created_at, expires_at, consumed_at
		FROM artifacts WHERE node_id = ? AND type = ?
		ORDER BY created_at DESC LIMIT 1
	`, nodeID, artifactType).Scan(&artifact.ID, &artifact.NodeID, &artifact.Type, &artifact.Payload, &signature, &artifact.CreatedBy, &artifact.CreatedAt, &expiresAt, &consumedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest artifact: %w", err)
	}

	artifact.Signature = signature
	if expiresAt.Valid {
		artifact.ExpiresAt = &expiresAt.Time
	}
	if consumedAt.Valid {
		artifact.ConsumedAt = &consumedAt.Time
	}

	return artifact, nil
}

// GetLatestForNode retrieves the most recent artifact for a node (any type).
func (s *ArtifactStore) GetLatestForNode(nodeID string) (*Artifact, error) {
	artifact := &Artifact{}
	var expiresAt, consumedAt sql.NullTime
	var signature []byte

	err := s.db.QueryRow(`
		SELECT id, node_id, type, payload, signature, created_by, created_at, expires_at, consumed_at
		FROM artifacts WHERE node_id = ?
		ORDER BY created_at DESC LIMIT 1
	`, nodeID).Scan(&artifact.ID, &artifact.NodeID, &artifact.Type, &artifact.Payload, &signature, &artifact.CreatedBy, &artifact.CreatedAt, &expiresAt, &consumedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest artifact: %w", err)
	}

	artifact.Signature = signature
	if expiresAt.Valid {
		artifact.ExpiresAt = &expiresAt.Time
	}
	if consumedAt.Valid {
		artifact.ConsumedAt = &consumedAt.Time
	}

	return artifact, nil
}

// MarkConsumed marks an artifact as consumed.
func (s *ArtifactStore) MarkConsumed(id string) error {
	result, err := s.db.Exec("UPDATE artifacts SET consumed_at = ? WHERE id = ?", time.Now(), id)
	if err != nil {
		return fmt.Errorf("mark consumed: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("artifact not found")
	}

	return nil
}

// Delete deletes an artifact by ID.
func (s *ArtifactStore) Delete(id string) error {
	result, err := s.db.Exec("DELETE FROM artifacts WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete artifact: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("artifact not found")
	}

	return nil
}

// DeleteByNode deletes all artifacts for a node.
func (s *ArtifactStore) DeleteByNode(nodeID string) error {
	_, err := s.db.Exec("DELETE FROM artifacts WHERE node_id = ?", nodeID)
	if err != nil {
		return fmt.Errorf("delete artifacts by node: %w", err)
	}
	return nil
}

// DeleteExpired deletes all expired artifacts.
func (s *ArtifactStore) DeleteExpired() (int64, error) {
	result, err := s.db.Exec("DELETE FROM artifacts WHERE expires_at IS NOT NULL AND expires_at < ?", time.Now())
	if err != nil {
		return 0, fmt.Errorf("delete expired artifacts: %w", err)
	}

	count, _ := result.RowsAffected()
	return count, nil
}

// List retrieves all artifacts with optional filtering.
func (s *ArtifactStore) List(filter ArtifactFilter) ([]Artifact, error) {
	query := `
		SELECT id, node_id, type, payload, signature, created_by, created_at, expires_at, consumed_at
		FROM artifacts WHERE 1=1
	`
	var args []interface{}

	if filter.NodeID != "" {
		query += " AND node_id = ?"
		args = append(args, filter.NodeID)
	}
	if filter.Type != "" {
		query += " AND type = ?"
		args = append(args, filter.Type)
	}
	if filter.ValidOnly {
		query += " AND (expires_at IS NULL OR expires_at > ?) AND consumed_at IS NULL"
		args = append(args, time.Now())
	}

	query += " ORDER BY created_at DESC"

	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", filter.Limit)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list artifacts: %w", err)
	}
	defer rows.Close()

	var artifacts []Artifact
	for rows.Next() {
		var artifact Artifact
		var expiresAt, consumedAt sql.NullTime
		var signature []byte

		if err := rows.Scan(&artifact.ID, &artifact.NodeID, &artifact.Type, &artifact.Payload, &signature, &artifact.CreatedBy, &artifact.CreatedAt, &expiresAt, &consumedAt); err != nil {
			return nil, fmt.Errorf("scan artifact: %w", err)
		}

		artifact.Signature = signature
		if expiresAt.Valid {
			artifact.ExpiresAt = &expiresAt.Time
		}
		if consumedAt.Valid {
			artifact.ConsumedAt = &consumedAt.Time
		}

		artifacts = append(artifacts, artifact)
	}

	return artifacts, nil
}

// Count returns the number of artifacts matching the filter.
func (s *ArtifactStore) Count(filter ArtifactFilter) (int, error) {
	query := "SELECT COUNT(*) FROM artifacts WHERE 1=1"
	var args []interface{}

	if filter.NodeID != "" {
		query += " AND node_id = ?"
		args = append(args, filter.NodeID)
	}
	if filter.Type != "" {
		query += " AND type = ?"
		args = append(args, filter.Type)
	}
	if filter.ValidOnly {
		query += " AND (expires_at IS NULL OR expires_at > ?) AND consumed_at IS NULL"
		args = append(args, time.Now())
	}

	var count int
	if err := s.db.QueryRow(query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("count artifacts: %w", err)
	}

	return count, nil
}

// ArtifactFilter contains filtering options for listing artifacts.
type ArtifactFilter struct {
	NodeID    string
	Type      ArtifactType
	ValidOnly bool
	Limit     int
}
