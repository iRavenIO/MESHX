package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// NodeGroup represents a group of nodes.
type NodeGroup struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Color       string    `json:"color"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Computed fields
	NodeCount int `json:"node_count,omitempty"`
}

// GroupStore provides CRUD operations for node groups.
type GroupStore struct {
	db *DB
}

// NewGroupStore creates a new GroupStore.
func NewGroupStore(db *DB) *GroupStore {
	return &GroupStore{db: db}
}

// Create creates a new node group.
func (s *GroupStore) Create(group *NodeGroup) error {
	if group.ID == "" {
		group.ID = uuid.New().String()
	}
	if group.Color == "" {
		group.Color = "#7dd3fc" // Default sky blue
	}

	_, err := s.db.Exec(`
		INSERT INTO node_groups (id, name, description, color)
		VALUES (?, ?, ?, ?)
	`, group.ID, group.Name, group.Description, group.Color)

	if err != nil {
		return fmt.Errorf("create group: %w", err)
	}

	return nil
}

// Get retrieves a group by ID.
func (s *GroupStore) Get(id string) (*NodeGroup, error) {
	group := &NodeGroup{}
	var description sql.NullString

	err := s.db.QueryRow(`
		SELECT id, name, description, color, created_at, updated_at
		FROM node_groups WHERE id = ?
	`, id).Scan(&group.ID, &group.Name, &description, &group.Color, &group.CreatedAt, &group.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get group: %w", err)
	}

	group.Description = description.String

	return group, nil
}

// GetByName retrieves a group by name.
func (s *GroupStore) GetByName(name string) (*NodeGroup, error) {
	group := &NodeGroup{}
	var description sql.NullString

	err := s.db.QueryRow(`
		SELECT id, name, description, color, created_at, updated_at
		FROM node_groups WHERE name = ?
	`, name).Scan(&group.ID, &group.Name, &description, &group.Color, &group.CreatedAt, &group.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get group by name: %w", err)
	}

	group.Description = description.String

	return group, nil
}

// List retrieves all groups with node counts.
func (s *GroupStore) List() ([]NodeGroup, error) {
	rows, err := s.db.Query(`
		SELECT g.id, g.name, g.description, g.color, g.created_at, g.updated_at,
			   COUNT(n.id) as node_count
		FROM node_groups g
		LEFT JOIN nodes n ON n.group_id = g.id
		GROUP BY g.id
		ORDER BY g.name
	`)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	defer rows.Close()

	var groups []NodeGroup
	for rows.Next() {
		var group NodeGroup
		var description sql.NullString

		if err := rows.Scan(&group.ID, &group.Name, &description, &group.Color, &group.CreatedAt, &group.UpdatedAt, &group.NodeCount); err != nil {
			return nil, fmt.Errorf("scan group: %w", err)
		}

		group.Description = description.String
		groups = append(groups, group)
	}

	return groups, nil
}

// Update updates a group.
func (s *GroupStore) Update(group *NodeGroup) error {
	result, err := s.db.Exec(`
		UPDATE node_groups SET name = ?, description = ?, color = ?
		WHERE id = ?
	`, group.Name, group.Description, group.Color, group.ID)

	if err != nil {
		return fmt.Errorf("update group: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("group not found")
	}

	return nil
}

// Delete deletes a group by ID.
// Nodes in this group will have their group_id set to NULL.
func (s *GroupStore) Delete(id string) error {
	result, err := s.db.Exec("DELETE FROM node_groups WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete group: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("group not found")
	}

	return nil
}

// GetNodesInGroup retrieves all nodes in a group.
func (s *GroupStore) GetNodesInGroup(groupID string) ([]Node, error) {
	nodeStore := NewNodeStore(s.db)
	return nodeStore.List(NodeFilter{GroupID: groupID})
}

// AddNodeToGroup adds a node to a group.
func (s *GroupStore) AddNodeToGroup(nodeID, groupID string) error {
	_, err := s.db.Exec("UPDATE nodes SET group_id = ? WHERE id = ?", groupID, nodeID)
	if err != nil {
		return fmt.Errorf("add node to group: %w", err)
	}
	return nil
}

// RemoveNodeFromGroup removes a node from its group.
func (s *GroupStore) RemoveNodeFromGroup(nodeID string) error {
	_, err := s.db.Exec("UPDATE nodes SET group_id = NULL WHERE id = ?", nodeID)
	if err != nil {
		return fmt.Errorf("remove node from group: %w", err)
	}
	return nil
}

// Count returns the total number of groups.
func (s *GroupStore) Count() (int, error) {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM node_groups").Scan(&count); err != nil {
		return 0, fmt.Errorf("count groups: %w", err)
	}
	return count, nil
}
