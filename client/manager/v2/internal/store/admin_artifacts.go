// Package store provides database access for the MESHX Manager.
package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// AdminArtifactType represents the type of admin artifact.
type AdminArtifactType string

const (
	AdminArtifactAddNode          AdminArtifactType = "add_node"
	AdminArtifactRevokeNode       AdminArtifactType = "revoke_node"
	AdminArtifactUpdateNodePolicy AdminArtifactType = "update_node_policy"
	AdminArtifactUpdateGlobalPolicy AdminArtifactType = "update_global_policy"
	AdminArtifactSeedList         AdminArtifactType = "seed_list"
	AdminArtifactAdminKeyRotation AdminArtifactType = "admin_key_rotation"
)

// AdminArtifact represents a signed admin artifact.
type AdminArtifact struct {
	ID           string            `json:"id"`
	ArtifactType AdminArtifactType `json:"artifact_type"`
	Epoch        int64             `json:"epoch"`
	Timestamp    time.Time         `json:"timestamp"`
	Payload      []byte            `json:"payload"`
	Signature    []byte            `json:"signature"`
	SignerKeyID  string            `json:"signer_key_id"`
	NodeID       *string           `json:"node_id,omitempty"`
	Status       string            `json:"status"`
	CreatedAt    time.Time         `json:"created_at"`
}

// AdminArtifactStore provides operations for admin artifacts.
type AdminArtifactStore struct {
	db *DB
}

// NewAdminArtifactStore creates a new AdminArtifactStore.
func NewAdminArtifactStore(db *DB) *AdminArtifactStore {
	return &AdminArtifactStore{db: db}
}

// NextEpoch gets and increments the epoch counter for an artifact type.
func (s *AdminArtifactStore) NextEpoch(artifactType AdminArtifactType) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	var currentEpoch int64
	err = tx.QueryRow("SELECT current_epoch FROM epoch_counters WHERE artifact_type = ?", artifactType).Scan(&currentEpoch)
	if err != nil {
		return 0, fmt.Errorf("get current epoch: %w", err)
	}

	nextEpoch := currentEpoch + 1
	_, err = tx.Exec("UPDATE epoch_counters SET current_epoch = ?, last_updated = ? WHERE artifact_type = ?",
		nextEpoch, time.Now(), artifactType)
	if err != nil {
		return 0, fmt.Errorf("update epoch: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit transaction: %w", err)
	}

	return nextEpoch, nil
}

// CurrentEpoch returns the current epoch for an artifact type.
func (s *AdminArtifactStore) CurrentEpoch(artifactType AdminArtifactType) (int64, error) {
	var epoch int64
	err := s.db.QueryRow("SELECT current_epoch FROM epoch_counters WHERE artifact_type = ?", artifactType).Scan(&epoch)
	if err != nil {
		return 0, fmt.Errorf("get current epoch: %w", err)
	}
	return epoch, nil
}

// Create creates a new admin artifact.
func (s *AdminArtifactStore) Create(artifact *AdminArtifact) error {
	if artifact.ID == "" {
		artifact.ID = uuid.New().String()
	}

	_, err := s.db.Exec(`
		INSERT INTO admin_artifacts (id, artifact_type, epoch, timestamp, payload, signature, signer_key_id, node_id, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, artifact.ID, artifact.ArtifactType, artifact.Epoch, artifact.Timestamp, artifact.Payload, artifact.Signature, artifact.SignerKeyID, artifact.NodeID, artifact.Status)

	if err != nil {
		return fmt.Errorf("create admin artifact: %w", err)
	}

	return nil
}

// Get retrieves an admin artifact by ID.
func (s *AdminArtifactStore) Get(id string) (*AdminArtifact, error) {
	artifact := &AdminArtifact{}
	var nodeID sql.NullString

	err := s.db.QueryRow(`
		SELECT id, artifact_type, epoch, timestamp, payload, signature, signer_key_id, node_id, status, created_at
		FROM admin_artifacts WHERE id = ?
	`, id).Scan(&artifact.ID, &artifact.ArtifactType, &artifact.Epoch, &artifact.Timestamp, &artifact.Payload,
		&artifact.Signature, &artifact.SignerKeyID, &nodeID, &artifact.Status, &artifact.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get admin artifact: %w", err)
	}

	if nodeID.Valid {
		artifact.NodeID = &nodeID.String
	}

	return artifact, nil
}

// GetByEpoch retrieves an admin artifact by type and epoch.
func (s *AdminArtifactStore) GetByEpoch(artifactType AdminArtifactType, epoch int64) (*AdminArtifact, error) {
	artifact := &AdminArtifact{}
	var nodeID sql.NullString

	err := s.db.QueryRow(`
		SELECT id, artifact_type, epoch, timestamp, payload, signature, signer_key_id, node_id, status, created_at
		FROM admin_artifacts WHERE artifact_type = ? AND epoch = ?
	`, artifactType, epoch).Scan(&artifact.ID, &artifact.ArtifactType, &artifact.Epoch, &artifact.Timestamp,
		&artifact.Payload, &artifact.Signature, &artifact.SignerKeyID, &nodeID, &artifact.Status, &artifact.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get admin artifact by epoch: %w", err)
	}

	if nodeID.Valid {
		artifact.NodeID = &nodeID.String
	}

	return artifact, nil
}

// List retrieves admin artifacts with optional filtering.
func (s *AdminArtifactStore) List(filter AdminArtifactFilter) ([]AdminArtifact, error) {
	query := `
		SELECT id, artifact_type, epoch, timestamp, payload, signature, signer_key_id, node_id, status, created_at
		FROM admin_artifacts WHERE 1=1
	`
	var args []interface{}

	if filter.ArtifactType != "" {
		query += " AND artifact_type = ?"
		args = append(args, filter.ArtifactType)
	}
	if filter.NodeID != "" {
		query += " AND node_id = ?"
		args = append(args, filter.NodeID)
	}
	if filter.Status != "" {
		query += " AND status = ?"
		args = append(args, filter.Status)
	}
	if filter.SignerKeyID != "" {
		query += " AND signer_key_id = ?"
		args = append(args, filter.SignerKeyID)
	}

	query += " ORDER BY epoch DESC"

	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", filter.Limit)
	}
	if filter.Offset > 0 {
		query += fmt.Sprintf(" OFFSET %d", filter.Offset)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list admin artifacts: %w", err)
	}
	defer rows.Close()

	var artifacts []AdminArtifact
	for rows.Next() {
		var artifact AdminArtifact
		var nodeID sql.NullString

		if err := rows.Scan(&artifact.ID, &artifact.ArtifactType, &artifact.Epoch, &artifact.Timestamp,
			&artifact.Payload, &artifact.Signature, &artifact.SignerKeyID, &nodeID, &artifact.Status, &artifact.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan admin artifact: %w", err)
		}

		if nodeID.Valid {
			artifact.NodeID = &nodeID.String
		}

		artifacts = append(artifacts, artifact)
	}

	return artifacts, nil
}

// UpdateStatus updates the status of an admin artifact.
func (s *AdminArtifactStore) UpdateStatus(id string, status string) error {
	result, err := s.db.Exec("UPDATE admin_artifacts SET status = ? WHERE id = ?", status, id)
	if err != nil {
		return fmt.Errorf("update status: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("admin artifact not found")
	}

	return nil
}

// AdminArtifactFilter contains filtering options for listing admin artifacts.
type AdminArtifactFilter struct {
	ArtifactType AdminArtifactType
	NodeID       string
	Status       string
	SignerKeyID  string
	Limit        int
	Offset       int
}

// AdminKey represents a registered admin key.
type AdminKey struct {
	KeyID         string     `json:"key_id"`
	PublicKey     []byte     `json:"public_key"`
	Algorithm     string     `json:"algorithm"`
	Slot          string     `json:"slot,omitempty"`
	Fingerprint   string     `json:"fingerprint"`
	IsPrimary     bool       `json:"is_primary"`
	Notes         string     `json:"notes,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	RevokedReason string     `json:"revoked_reason,omitempty"`
}

// AdminKeyStore provides operations for admin keys.
type AdminKeyStore struct {
	db *DB
}

// NewAdminKeyStore creates a new AdminKeyStore.
func NewAdminKeyStore(db *DB) *AdminKeyStore {
	return &AdminKeyStore{db: db}
}

// Create registers a new admin key.
func (s *AdminKeyStore) Create(key *AdminKey) error {
	// Calculate fingerprint if not provided
	if key.Fingerprint == "" {
		hash := sha256.Sum256(key.PublicKey)
		key.Fingerprint = hex.EncodeToString(hash[:8])
	}

	_, err := s.db.Exec(`
		INSERT INTO admin_keys (key_id, public_key, algorithm, slot, fingerprint, is_primary, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, key.KeyID, key.PublicKey, key.Algorithm, key.Slot, key.Fingerprint, key.IsPrimary, key.Notes)

	if err != nil {
		return fmt.Errorf("create admin key: %w", err)
	}

	return nil
}

// Get retrieves an admin key by ID.
func (s *AdminKeyStore) Get(keyID string) (*AdminKey, error) {
	key := &AdminKey{}
	var revokedAt sql.NullTime
	var slot, notes, revokedReason sql.NullString

	err := s.db.QueryRow(`
		SELECT key_id, public_key, algorithm, slot, fingerprint, is_primary, notes, created_at, revoked_at, revoked_reason
		FROM admin_keys WHERE key_id = ?
	`, keyID).Scan(&key.KeyID, &key.PublicKey, &key.Algorithm, &slot, &key.Fingerprint, &key.IsPrimary,
		&notes, &key.CreatedAt, &revokedAt, &revokedReason)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get admin key: %w", err)
	}

	if slot.Valid {
		key.Slot = slot.String
	}
	if notes.Valid {
		key.Notes = notes.String
	}
	if revokedAt.Valid {
		key.RevokedAt = &revokedAt.Time
	}
	if revokedReason.Valid {
		key.RevokedReason = revokedReason.String
	}

	return key, nil
}

// GetByFingerprint retrieves an admin key by fingerprint.
func (s *AdminKeyStore) GetByFingerprint(fingerprint string) (*AdminKey, error) {
	key := &AdminKey{}
	var revokedAt sql.NullTime
	var slot, notes, revokedReason sql.NullString

	err := s.db.QueryRow(`
		SELECT key_id, public_key, algorithm, slot, fingerprint, is_primary, notes, created_at, revoked_at, revoked_reason
		FROM admin_keys WHERE fingerprint = ?
	`, fingerprint).Scan(&key.KeyID, &key.PublicKey, &key.Algorithm, &slot, &key.Fingerprint, &key.IsPrimary,
		&notes, &key.CreatedAt, &revokedAt, &revokedReason)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get admin key by fingerprint: %w", err)
	}

	if slot.Valid {
		key.Slot = slot.String
	}
	if notes.Valid {
		key.Notes = notes.String
	}
	if revokedAt.Valid {
		key.RevokedAt = &revokedAt.Time
	}
	if revokedReason.Valid {
		key.RevokedReason = revokedReason.String
	}

	return key, nil
}

// GetPrimary retrieves the primary admin key.
func (s *AdminKeyStore) GetPrimary() (*AdminKey, error) {
	key := &AdminKey{}
	var revokedAt sql.NullTime
	var slot, notes, revokedReason sql.NullString

	err := s.db.QueryRow(`
		SELECT key_id, public_key, algorithm, slot, fingerprint, is_primary, notes, created_at, revoked_at, revoked_reason
		FROM admin_keys WHERE is_primary = 1 AND revoked_at IS NULL
	`).Scan(&key.KeyID, &key.PublicKey, &key.Algorithm, &slot, &key.Fingerprint, &key.IsPrimary,
		&notes, &key.CreatedAt, &revokedAt, &revokedReason)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get primary admin key: %w", err)
	}

	if slot.Valid {
		key.Slot = slot.String
	}
	if notes.Valid {
		key.Notes = notes.String
	}

	return key, nil
}

// List retrieves all admin keys.
func (s *AdminKeyStore) List(includeRevoked bool) ([]AdminKey, error) {
	query := `
		SELECT key_id, public_key, algorithm, slot, fingerprint, is_primary, notes, created_at, revoked_at, revoked_reason
		FROM admin_keys
	`
	if !includeRevoked {
		query += " WHERE revoked_at IS NULL"
	}
	query += " ORDER BY created_at DESC"

	rows, err := s.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("list admin keys: %w", err)
	}
	defer rows.Close()

	var keys []AdminKey
	for rows.Next() {
		var key AdminKey
		var revokedAt sql.NullTime
		var slot, notes, revokedReason sql.NullString

		if err := rows.Scan(&key.KeyID, &key.PublicKey, &key.Algorithm, &slot, &key.Fingerprint, &key.IsPrimary,
			&notes, &key.CreatedAt, &revokedAt, &revokedReason); err != nil {
			return nil, fmt.Errorf("scan admin key: %w", err)
		}

		if slot.Valid {
			key.Slot = slot.String
		}
		if notes.Valid {
			key.Notes = notes.String
		}
		if revokedAt.Valid {
			key.RevokedAt = &revokedAt.Time
		}
		if revokedReason.Valid {
			key.RevokedReason = revokedReason.String
		}

		keys = append(keys, key)
	}

	return keys, nil
}

// SetPrimary sets a key as the primary admin key (unsets others).
func (s *AdminKeyStore) SetPrimary(keyID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Unset all primary keys
	_, err = tx.Exec("UPDATE admin_keys SET is_primary = 0 WHERE is_primary = 1")
	if err != nil {
		return fmt.Errorf("unset primary keys: %w", err)
	}

	// Set new primary
	result, err := tx.Exec("UPDATE admin_keys SET is_primary = 1 WHERE key_id = ? AND revoked_at IS NULL", keyID)
	if err != nil {
		return fmt.Errorf("set primary key: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("key not found or revoked")
	}

	return tx.Commit()
}

// Revoke revokes an admin key.
func (s *AdminKeyStore) Revoke(keyID string, reason string) error {
	result, err := s.db.Exec(`
		UPDATE admin_keys SET revoked_at = ?, revoked_reason = ?, is_primary = 0
		WHERE key_id = ? AND revoked_at IS NULL
	`, time.Now(), reason, keyID)
	if err != nil {
		return fmt.Errorf("revoke admin key: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("key not found or already revoked")
	}

	return nil
}

// AdminAuditEntry represents an entry in the admin audit log.
type AdminAuditEntry struct {
	Sequence     int64     `json:"sequence"`
	Timestamp    time.Time `json:"timestamp"`
	ArtifactID   *string   `json:"artifact_id,omitempty"`
	ArtifactType string    `json:"artifact_type"`
	Action       string    `json:"action"`
	AdminKeyID   string    `json:"admin_key_id"`
	Description  string    `json:"description"`
	Metadata     string    `json:"metadata,omitempty"`
	PreviousHash string    `json:"previous_hash"`
	EntryHash    string    `json:"entry_hash"`
}

// AdminAuditStore provides operations for the admin audit log.
type AdminAuditStore struct {
	db *DB
}

// NewAdminAuditStore creates a new AdminAuditStore.
func NewAdminAuditStore(db *DB) *AdminAuditStore {
	return &AdminAuditStore{db: db}
}

// computeEntryHash computes the hash for an audit entry.
func computeEntryHash(sequence int64, timestamp time.Time, artifactID, artifactType, action, adminKeyID, description, metadata, previousHash string) string {
	data := fmt.Sprintf("%d|%s|%s|%s|%s|%s|%s|%s|%s",
		sequence, timestamp.UTC().Format(time.RFC3339Nano), artifactID, artifactType, action, adminKeyID, description, metadata, previousHash)
	hash := sha256.Sum256([]byte(data))
	return hex.EncodeToString(hash[:])
}

// Append adds a new entry to the audit log with hash chaining.
func (s *AdminAuditStore) Append(entry *AdminAuditEntry) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Get the previous entry's hash (or genesis hash)
	var previousHash string
	err = tx.QueryRow("SELECT entry_hash FROM admin_audit_log ORDER BY sequence DESC LIMIT 1").Scan(&previousHash)
	if err == sql.ErrNoRows {
		// Genesis entry - use all zeros
		previousHash = "0000000000000000000000000000000000000000000000000000000000000000"
	} else if err != nil {
		return fmt.Errorf("get previous hash: %w", err)
	}

	entry.PreviousHash = previousHash
	entry.Timestamp = time.Now()

	// Get next sequence number
	var nextSeq int64
	err = tx.QueryRow("SELECT COALESCE(MAX(sequence), 0) + 1 FROM admin_audit_log").Scan(&nextSeq)
	if err != nil {
		return fmt.Errorf("get next sequence: %w", err)
	}
	entry.Sequence = nextSeq

	// Compute entry hash
	artifactID := ""
	if entry.ArtifactID != nil {
		artifactID = *entry.ArtifactID
	}
	entry.EntryHash = computeEntryHash(entry.Sequence, entry.Timestamp, artifactID, entry.ArtifactType,
		entry.Action, entry.AdminKeyID, entry.Description, entry.Metadata, entry.PreviousHash)

	// Insert entry
	_, err = tx.Exec(`
		INSERT INTO admin_audit_log (timestamp, artifact_id, artifact_type, action, admin_key_id, description, metadata_json, previous_hash, entry_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, entry.Timestamp, entry.ArtifactID, entry.ArtifactType, entry.Action, entry.AdminKeyID, entry.Description, entry.Metadata, entry.PreviousHash, entry.EntryHash)
	if err != nil {
		return fmt.Errorf("insert audit entry: %w", err)
	}

	return tx.Commit()
}

// List retrieves audit entries with optional filtering.
func (s *AdminAuditStore) List(filter AdminAuditFilter) ([]AdminAuditEntry, error) {
	query := `
		SELECT sequence, timestamp, artifact_id, artifact_type, action, admin_key_id, description, metadata_json, previous_hash, entry_hash
		FROM admin_audit_log WHERE 1=1
	`
	var args []interface{}

	if filter.ArtifactType != "" {
		query += " AND artifact_type = ?"
		args = append(args, filter.ArtifactType)
	}
	if filter.AdminKeyID != "" {
		query += " AND admin_key_id = ?"
		args = append(args, filter.AdminKeyID)
	}
	if filter.Action != "" {
		query += " AND action = ?"
		args = append(args, filter.Action)
	}
	if !filter.Since.IsZero() {
		query += " AND timestamp >= ?"
		args = append(args, filter.Since)
	}
	if !filter.Until.IsZero() {
		query += " AND timestamp <= ?"
		args = append(args, filter.Until)
	}

	query += " ORDER BY sequence DESC"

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

	var entries []AdminAuditEntry
	for rows.Next() {
		var entry AdminAuditEntry
		var artifactID sql.NullString
		var metadata sql.NullString

		if err := rows.Scan(&entry.Sequence, &entry.Timestamp, &artifactID, &entry.ArtifactType, &entry.Action,
			&entry.AdminKeyID, &entry.Description, &metadata, &entry.PreviousHash, &entry.EntryHash); err != nil {
			return nil, fmt.Errorf("scan audit entry: %w", err)
		}

		if artifactID.Valid {
			entry.ArtifactID = &artifactID.String
		}
		if metadata.Valid {
			entry.Metadata = metadata.String
		}

		entries = append(entries, entry)
	}

	return entries, nil
}

// VerifyChain verifies the integrity of the audit log hash chain.
func (s *AdminAuditStore) VerifyChain() (*ChainVerificationResult, error) {
	rows, err := s.db.Query(`
		SELECT sequence, timestamp, artifact_id, artifact_type, action, admin_key_id, description, metadata_json, previous_hash, entry_hash
		FROM admin_audit_log ORDER BY sequence ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query audit log: %w", err)
	}
	defer rows.Close()

	result := &ChainVerificationResult{
		Valid: true,
	}

	expectedPrevHash := "0000000000000000000000000000000000000000000000000000000000000000"

	for rows.Next() {
		var entry AdminAuditEntry
		var artifactID sql.NullString
		var metadata sql.NullString

		if err := rows.Scan(&entry.Sequence, &entry.Timestamp, &artifactID, &entry.ArtifactType, &entry.Action,
			&entry.AdminKeyID, &entry.Description, &metadata, &entry.PreviousHash, &entry.EntryHash); err != nil {
			return nil, fmt.Errorf("scan audit entry: %w", err)
		}

		result.TotalEntries++

		// Check previous hash link
		if entry.PreviousHash != expectedPrevHash {
			result.Valid = false
			result.BrokenAt = &entry.Sequence
			result.Error = fmt.Sprintf("chain broken at sequence %d: expected previous_hash %s, got %s",
				entry.Sequence, expectedPrevHash, entry.PreviousHash)
			return result, nil
		}

		// Recompute and verify entry hash
		artifactIDStr := ""
		if artifactID.Valid {
			artifactIDStr = artifactID.String
		}
		metadataStr := ""
		if metadata.Valid {
			metadataStr = metadata.String
		}
		computedHash := computeEntryHash(entry.Sequence, entry.Timestamp, artifactIDStr, entry.ArtifactType,
			entry.Action, entry.AdminKeyID, entry.Description, metadataStr, entry.PreviousHash)

		if entry.EntryHash != computedHash {
			result.Valid = false
			result.BrokenAt = &entry.Sequence
			result.Error = fmt.Sprintf("hash mismatch at sequence %d: expected %s, got %s",
				entry.Sequence, computedHash, entry.EntryHash)
			return result, nil
		}

		expectedPrevHash = entry.EntryHash
		result.LastSequence = entry.Sequence
	}

	return result, nil
}

// AdminAuditFilter contains filtering options for listing audit entries.
type AdminAuditFilter struct {
	ArtifactType string
	AdminKeyID   string
	Action       string
	Since        time.Time
	Until        time.Time
	Limit        int
	Offset       int
}

// ChainVerificationResult contains the result of audit chain verification.
type ChainVerificationResult struct {
	Valid        bool   `json:"valid"`
	TotalEntries int    `json:"total_entries"`
	LastSequence int64  `json:"last_sequence"`
	BrokenAt     *int64 `json:"broken_at,omitempty"`
	Error        string `json:"error,omitempty"`
}

// MarshalJSON for AdminAuditEntry metadata handling.
func (e AdminAuditEntry) MarshalJSON() ([]byte, error) {
	type Alias AdminAuditEntry
	return json.Marshal(&struct {
		Alias
	}{
		Alias: (Alias)(e),
	})
}
