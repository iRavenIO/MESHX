package store

import (
	"database/sql"
	"fmt"
	"time"
)

// Node represents a network node in the registry.
type Node struct {
	Name               string
	IntendedRole       NodeRole
	Platform           string
	Region             string
	Provider           string
	ProviderID         string
	Notes              string
	Status             NodeStatus
	CreatedAt          time.Time
	UpdatedAt          time.Time
	EnrollmentIssuedAt *time.Time
	ActivatedAt        *time.Time
	CertExpiresAt      *time.Time
}

type NodeRole string

const (
	NodeRoleClient   NodeRole = "client"
	NodeRoleRelay    NodeRole = "relay"
	NodeRoleExit     NodeRole = "exit"
	NodeRoleObserver NodeRole = "observer"
)

type NodeStatus string

const (
	NodeStatusNotEnrolled        NodeStatus = "NOT_ENROLLED"
	NodeStatusArtifactCreated    NodeStatus = "ARTIFACT_CREATED"
	NodeStatusDistributed        NodeStatus = "DISTRIBUTED"
	NodeStatusIngested           NodeStatus = "INGESTED"
	NodeStatusStaged             NodeStatus = "STAGED"
	NodeStatusActivated          NodeStatus = "ACTIVATED"
	NodeStatusRevoked            NodeStatus = "REVOKED"
	NodeStatusReplacementPending NodeStatus = "REPLACEMENT_PENDING"
)

// NodeStore manages node registry persistence.
type NodeStore struct {
	db *sql.DB
}

// NewNodeStore creates a new node store.
func NewNodeStore(db *sql.DB) *NodeStore {
	return &NodeStore{db: db}
}

// Create adds a new node to the registry.
func (ns *NodeStore) Create(node Node) error {
	now := time.Now().UTC()
	_, err := ns.db.Exec(`
		INSERT INTO nodes (
			name, intended_role, platform, region, provider, provider_id,
			notes, status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		node.Name, node.IntendedRole, node.Platform, node.Region,
		node.Provider, node.ProviderID, node.Notes, node.Status, now, now,
	)
	if err != nil {
		return fmt.Errorf("create node: %w", err)
	}
	return nil
}

// NodeUpdates represents fields that can be updated.
type NodeUpdates struct {
	Provider           *string
	ProviderID         *string
	Notes              *string
	Status             *NodeStatus
	Region             *string
	EnrollmentIssuedAt *time.Time
	ActivatedAt        *time.Time
	CertExpiresAt      *time.Time
}

// Update modifies an existing node.
func (ns *NodeStore) Update(name string, updates NodeUpdates) error {
	// Build dynamic update query
	query := "UPDATE nodes SET updated_at = ?"
	args := []interface{}{time.Now().UTC()}

	if updates.Provider != nil {
		query += ", provider = ?"
		args = append(args, *updates.Provider)
	}
	if updates.ProviderID != nil {
		query += ", provider_id = ?"
		args = append(args, *updates.ProviderID)
	}
	if updates.Notes != nil {
		query += ", notes = ?"
		args = append(args, *updates.Notes)
	}
	if updates.Status != nil {
		query += ", status = ?"
		args = append(args, *updates.Status)
	}
	if updates.Region != nil {
		query += ", region = ?"
		args = append(args, *updates.Region)
	}
	if updates.EnrollmentIssuedAt != nil {
		query += ", enrollment_issued_at = ?"
		args = append(args, *updates.EnrollmentIssuedAt)
	}
	if updates.ActivatedAt != nil {
		query += ", activated_at = ?"
		args = append(args, *updates.ActivatedAt)
	}
	if updates.CertExpiresAt != nil {
		query += ", cert_expires_at = ?"
		args = append(args, *updates.CertExpiresAt)
	}

	query += " WHERE name = ?"
	args = append(args, name)

	_, err := ns.db.Exec(query, args...)
	if err != nil {
		return fmt.Errorf("update node: %w", err)
	}
	return nil
}

// Delete removes a node from the registry.
func (ns *NodeStore) Delete(name string) error {
	_, err := ns.db.Exec("DELETE FROM nodes WHERE name = ?", name)
	if err != nil {
		return fmt.Errorf("delete node: %w", err)
	}
	return nil
}

// Get retrieves a single node by name.
func (ns *NodeStore) Get(name string) (*Node, error) {
	var node Node
	var enrolledAt, activatedAt, certExpires sql.NullTime

	err := ns.db.QueryRow(`
		SELECT name, intended_role, platform, region, provider, provider_id,
		       notes, status, created_at, updated_at, enrollment_issued_at,
		       activated_at, cert_expires_at
		FROM nodes WHERE name = ?
	`, name).Scan(
		&node.Name, &node.IntendedRole, &node.Platform, &node.Region,
		&node.Provider, &node.ProviderID, &node.Notes, &node.Status,
		&node.CreatedAt, &node.UpdatedAt, &enrolledAt, &activatedAt, &certExpires,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("node %q not found", name)
	}
	if err != nil {
		return nil, fmt.Errorf("get node: %w", err)
	}

	if enrolledAt.Valid {
		node.EnrollmentIssuedAt = &enrolledAt.Time
	}
	if activatedAt.Valid {
		node.ActivatedAt = &activatedAt.Time
	}
	if certExpires.Valid {
		node.CertExpiresAt = &certExpires.Time
	}

	return &node, nil
}

// List returns all nodes in the registry.
func (ns *NodeStore) List() ([]Node, error) {
	rows, err := ns.db.Query(`
		SELECT name, intended_role, platform, region, provider, provider_id,
		       notes, status, created_at, updated_at, enrollment_issued_at,
		       activated_at, cert_expires_at
		FROM nodes ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	defer rows.Close()

	var nodes []Node
	for rows.Next() {
		var node Node
		var enrolledAt, activatedAt, certExpires sql.NullTime

		err := rows.Scan(
			&node.Name, &node.IntendedRole, &node.Platform, &node.Region,
			&node.Provider, &node.ProviderID, &node.Notes, &node.Status,
			&node.CreatedAt, &node.UpdatedAt, &enrolledAt, &activatedAt, &certExpires,
		)
		if err != nil {
			return nil, fmt.Errorf("scan node: %w", err)
		}

		if enrolledAt.Valid {
			node.EnrollmentIssuedAt = &enrolledAt.Time
		}
		if activatedAt.Valid {
			node.ActivatedAt = &activatedAt.Time
		}
		if certExpires.Valid {
			node.CertExpiresAt = &certExpires.Time
		}

		nodes = append(nodes, node)
	}

	return nodes, nil
}

// NodeChecklist represents required actions for a node.
type NodeChecklist struct {
	NodeName           string
	EnrollmentIssued   bool
	Distributed        bool
	Activated          bool
	CertExpiringSoon   bool
	CertExpiresAt      *time.Time
	DaysUntilExpiry    int
	MissingActions     []string
	RecommendedActions []string
}

// GetChecklist returns a checklist of actions needed for a node.
func (ns *NodeStore) GetChecklist(name string) (*NodeChecklist, error) {
	node, err := ns.Get(name)
	if err != nil {
		return nil, err
	}

	checklist := &NodeChecklist{
		NodeName:         name,
		EnrollmentIssued: node.EnrollmentIssuedAt != nil,
		Activated:        node.Status == NodeStatusActivated,
		CertExpiresAt:    node.CertExpiresAt,
	}

	// Calculate missing actions
	if !checklist.EnrollmentIssued {
		checklist.MissingActions = append(checklist.MissingActions, "Issue enrollment artifact")
	}
	if node.Status == NodeStatusArtifactCreated {
		checklist.MissingActions = append(checklist.MissingActions, "Distribute artifact to node")
	}
	if node.Status == NodeStatusDistributed || node.Status == NodeStatusIngested || node.Status == NodeStatusStaged {
		checklist.MissingActions = append(checklist.MissingActions, "Complete activation on node")
	}

	// Check cert expiry
	if node.CertExpiresAt != nil {
		daysUntil := int(time.Until(*node.CertExpiresAt).Hours() / 24)
		checklist.DaysUntilExpiry = daysUntil
		if daysUntil < 7 && daysUntil > 0 {
			checklist.CertExpiringSoon = true
			checklist.RecommendedActions = append(checklist.RecommendedActions, fmt.Sprintf("Certificate expires in %d days - consider renewal", daysUntil))
		} else if daysUntil <= 0 {
			checklist.RecommendedActions = append(checklist.RecommendedActions, "Certificate EXPIRED - renewal required")
		}
	}

	if node.Status == NodeStatusReplacementPending {
		checklist.RecommendedActions = append(checklist.RecommendedActions, "Replacement node created - verify new node and destroy old droplet")
	}

	return checklist, nil
}

// NodeCount returns the total number of nodes.
func (ns *NodeStore) NodeCount() int {
	var count int
	ns.db.QueryRow("SELECT COUNT(*) FROM nodes").Scan(&count)
	return count
}
