package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Artifact represents a signed authority artifact.
type Artifact struct {
	ID         string
	Type       ArtifactType
	TargetNode string
	CreatedAt  time.Time
	SignedBy   string
	Status     ArtifactStatus
	FilePath   string
	IntentHash string
	ExpiresAt  *time.Time
}

type ArtifactType string

const (
	ArtifactTypeEnrollment    ArtifactType = "enrollment"
	ArtifactTypeRevoke        ArtifactType = "revoke"
	ArtifactTypeRotateKey     ArtifactType = "rotate_key"
	ArtifactTypeProfileNormal ArtifactType = "profile_normal"
	ArtifactTypeProfileCrisis ArtifactType = "profile_crisis"
)

type ArtifactStatus string

const (
	ArtifactStatusCreated     ArtifactStatus = "CREATED"
	ArtifactStatusDistributed ArtifactStatus = "DISTRIBUTED"
	ArtifactStatusIngested    ArtifactStatus = "INGESTED"
	ArtifactStatusStaged      ArtifactStatus = "STAGED"
	ArtifactStatusActivated   ArtifactStatus = "ACTIVATED"
)

// ArtifactStore manages artifact persistence.
type ArtifactStore struct {
	db           *sql.DB
	artifactsDir string
}

// NewArtifactStore creates a new artifact store.
func NewArtifactStore(db *sql.DB, artifactsDir string) (*ArtifactStore, error) {
	if err := os.MkdirAll(artifactsDir, 0700); err != nil {
		return nil, fmt.Errorf("create artifacts directory: %w", err)
	}
	return &ArtifactStore{
		db:           db,
		artifactsDir: artifactsDir,
	}, nil
}

// Create stores a new artifact.
func (as *ArtifactStore) Create(artifact Artifact, content []byte) error {
	// Compute artifact ID from content hash
	hash := sha256.Sum256(content)
	artifactID := hex.EncodeToString(hash[:])
	artifact.ID = artifactID

	// Save artifact file
	filePath := filepath.Join(as.artifactsDir, artifactID+".json")
	if err := os.WriteFile(filePath, content, 0600); err != nil {
		return fmt.Errorf("write artifact file: %w", err)
	}
	artifact.FilePath = filePath

	// Save metadata to DB
	var expiresAt interface{}
	if artifact.ExpiresAt != nil {
		expiresAt = *artifact.ExpiresAt
	}

	_, err := as.db.Exec(`
		INSERT INTO artifacts (
			id, type, target_node, created_at, signed_by, status,
			file_path, intent_hash, expires_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		artifact.ID, artifact.Type, artifact.TargetNode, artifact.CreatedAt,
		artifact.SignedBy, artifact.Status, artifact.FilePath,
		artifact.IntentHash, expiresAt,
	)
	if err != nil {
		return fmt.Errorf("create artifact: %w", err)
	}
	return nil
}

// UpdateStatus changes an artifact's status.
func (as *ArtifactStore) UpdateStatus(id string, status ArtifactStatus) error {
	_, err := as.db.Exec("UPDATE artifacts SET status = ? WHERE id = ?", status, id)
	if err != nil {
		return fmt.Errorf("update artifact status: %w", err)
	}
	return nil
}

// Get retrieves a single artifact by ID.
func (as *ArtifactStore) Get(id string) (*Artifact, error) {
	var artifact Artifact
	var expiresAt sql.NullTime

	err := as.db.QueryRow(`
		SELECT id, type, target_node, created_at, signed_by, status,
		       file_path, intent_hash, expires_at
		FROM artifacts WHERE id = ?
	`, id).Scan(
		&artifact.ID, &artifact.Type, &artifact.TargetNode, &artifact.CreatedAt,
		&artifact.SignedBy, &artifact.Status, &artifact.FilePath,
		&artifact.IntentHash, &expiresAt,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("artifact %q not found", id)
	}
	if err != nil {
		return nil, fmt.Errorf("get artifact: %w", err)
	}

	if expiresAt.Valid {
		artifact.ExpiresAt = &expiresAt.Time
	}

	return &artifact, nil
}

// List returns all artifacts.
func (as *ArtifactStore) List() ([]Artifact, error) {
	rows, err := as.db.Query(`
		SELECT id, type, target_node, created_at, signed_by, status,
		       file_path, intent_hash, expires_at
		FROM artifacts ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list artifacts: %w", err)
	}
	defer rows.Close()

	var artifacts []Artifact
	for rows.Next() {
		var artifact Artifact
		var expiresAt sql.NullTime

		err := rows.Scan(
			&artifact.ID, &artifact.Type, &artifact.TargetNode, &artifact.CreatedAt,
			&artifact.SignedBy, &artifact.Status, &artifact.FilePath,
			&artifact.IntentHash, &expiresAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan artifact: %w", err)
		}

		if expiresAt.Valid {
			artifact.ExpiresAt = &expiresAt.Time
		}

		artifacts = append(artifacts, artifact)
	}

	return artifacts, nil
}

// GetByNode returns all artifacts for a specific node.
func (as *ArtifactStore) GetByNode(nodeName string) ([]Artifact, error) {
	rows, err := as.db.Query(`
		SELECT id, type, target_node, created_at, signed_by, status,
		       file_path, intent_hash, expires_at
		FROM artifacts WHERE target_node = ? ORDER BY created_at DESC
	`, nodeName)
	if err != nil {
		return nil, fmt.Errorf("list artifacts for node: %w", err)
	}
	defer rows.Close()

	var artifacts []Artifact
	for rows.Next() {
		var artifact Artifact
		var expiresAt sql.NullTime

		err := rows.Scan(
			&artifact.ID, &artifact.Type, &artifact.TargetNode, &artifact.CreatedAt,
			&artifact.SignedBy, &artifact.Status, &artifact.FilePath,
			&artifact.IntentHash, &expiresAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan artifact: %w", err)
		}

		if expiresAt.Valid {
			artifact.ExpiresAt = &expiresAt.Time
		}

		artifacts = append(artifacts, artifact)
	}

	return artifacts, nil
}

// Read returns the artifact file contents.
func (as *ArtifactStore) Read(id string) ([]byte, error) {
	artifact, err := as.Get(id)
	if err != nil {
		return nil, err
	}

	content, err := os.ReadFile(artifact.FilePath)
	if err != nil {
		return nil, fmt.Errorf("read artifact file: %w", err)
	}

	return content, nil
}

// GetPath returns the file path for an artifact.
func (as *ArtifactStore) GetPath(id string) string {
	return filepath.Join(as.artifactsDir, id+".json")
}

// VerificationResult contains artifact verification details.
type VerificationResult struct {
	ArtifactID        string
	Valid             bool
	SignerFingerprint string
	IntentHash        string
	TargetNode        string
	Type              string
	CreatedAt         time.Time
	ExpiresAt         *time.Time
	TamperDetected    bool
}
