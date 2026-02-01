// Package store provides local persistent storage for the meshx-manager
// node registry and artifact index.
//
// Storage is file-based JSON. No network access. No remote state.
// All mutations are atomic (write-to-temp, then rename).
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// RegistryFileName is the node registry file within DataDir.
	RegistryFileName = "node_registry.json"

	// FilePermission for all store files.
	FilePermission = 0600

	// DirPermission for the store directory.
	DirPermission = 0700
)

// EnrollmentStatus tracks where a node is in the enrollment lifecycle.
type EnrollmentStatus string

const (
	StatusNotEnrolled       EnrollmentStatus = "not_enrolled"
	StatusArtifactCreated   EnrollmentStatus = "artifact_created"
	StatusIngested          EnrollmentStatus = "ingested"
	StatusActivated         EnrollmentStatus = "activated"
	StatusRevoked           EnrollmentStatus = "revoked"
)

// LegacyNodeRole defines valid MESHX node roles (legacy JSON registry).
type LegacyNodeRole string

const (
	LegacyRoleClient   LegacyNodeRole = "client"
	LegacyRoleRelay    LegacyNodeRole = "relay"
	LegacyRoleExit     LegacyNodeRole = "exit"
	LegacyRoleObserver LegacyNodeRole = "observer"
	LegacyRoleAdmin    LegacyNodeRole = "admin"
)

// LegacyNode represents a single entry in the operator's node inventory (legacy JSON registry).
type LegacyNode struct {
	Name             string           `json:"name"`
	Role             LegacyNodeRole   `json:"role"`
	Platform         string           `json:"platform"`           // e.g., "linux", "darwin", "windows"
	Region           string           `json:"region,omitempty"`   // Coarse region (country-level only)
	Endpoints        []string         `json:"endpoints,omitempty"` // Network endpoints (for distribution helpers)
	Notes            string           `json:"notes,omitempty"`
	EnrollmentStatus EnrollmentStatus `json:"enrollment_status"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

// Errors for registry operations.
var (
	ErrNodeExists    = errors.New("node with this name already exists")
	ErrNodeNotFound  = errors.New("node not found")
	ErrInvalidRole   = errors.New("invalid node role")
	ErrInvalidName   = errors.New("node name is empty or invalid")
)

// Registry is the local node inventory, backed by a JSON file.
type Registry struct {
	mu      sync.RWMutex
	dataDir string
	nodes   map[string]*LegacyNode // keyed by name
}

// NewRegistry loads or initializes the node registry from disk.
func NewRegistry(dataDir string) (*Registry, error) {
	if err := os.MkdirAll(dataDir, DirPermission); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	r := &Registry{
		dataDir: dataDir,
		nodes:   make(map[string]*LegacyNode),
	}

	// Load existing registry if present.
	if err := r.load(); err != nil {
		return nil, err
	}

	return r, nil
}

// AddNode adds a new node to the registry.
func (r *Registry) AddNode(node LegacyNode) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := validateNode(node); err != nil {
		return err
	}

	if _, exists := r.nodes[node.Name]; exists {
		return ErrNodeExists
	}

	now := time.Now().UTC()
	node.CreatedAt = now
	node.UpdatedAt = now
	if node.EnrollmentStatus == "" {
		node.EnrollmentStatus = StatusNotEnrolled
	}

	r.nodes[node.Name] = &node
	return r.save()
}

// GetNode retrieves a node by name.
func (r *Registry) GetNode(name string) (*LegacyNode, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	node, exists := r.nodes[name]
	if !exists {
		return nil, ErrNodeNotFound
	}

	copy := *node
	return &copy, nil
}

// UpdateNode updates an existing node's mutable fields.
// Name and CreatedAt are immutable.
func (r *Registry) UpdateNode(name string, updates NodeUpdate) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	node, exists := r.nodes[name]
	if !exists {
		return ErrNodeNotFound
	}

	if updates.Role != "" {
		if !isValidRole(updates.Role) {
			return ErrInvalidRole
		}
		node.Role = updates.Role
	}
	if updates.Platform != "" {
		node.Platform = updates.Platform
	}
	if updates.Region != nil {
		node.Region = *updates.Region
	}
	if updates.Endpoints != nil {
		node.Endpoints = updates.Endpoints
	}
	if updates.Notes != nil {
		node.Notes = *updates.Notes
	}
	if updates.EnrollmentStatus != "" {
		node.EnrollmentStatus = updates.EnrollmentStatus
	}

	node.UpdatedAt = time.Now().UTC()
	return r.save()
}

// RemoveNode removes a node from the registry.
func (r *Registry) RemoveNode(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.nodes[name]; !exists {
		return ErrNodeNotFound
	}

	delete(r.nodes, name)
	return r.save()
}

// ListNodes returns all nodes sorted by name.
func (r *Registry) ListNodes() ([]LegacyNode, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	nodes := make([]LegacyNode, 0, len(r.nodes))
	for _, n := range r.nodes {
		nodes = append(nodes, *n)
	}

	// Sort by name for deterministic output.
	sortNodes(nodes)
	return nodes, nil
}

// UpdateStatus is a convenience method to change a node's enrollment status.
func (r *Registry) UpdateStatus(name string, status EnrollmentStatus) error {
	return r.UpdateNode(name, NodeUpdate{EnrollmentStatus: status})
}

// NodeCount returns the total number of registered nodes.
func (r *Registry) NodeCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.nodes)
}

// NodeUpdate contains optional fields for updating a node.
// Nil/zero values mean "do not change".
type NodeUpdate struct {
	Role             LegacyNodeRole
	Platform         string
	Region           *string // Pointer so empty string is distinguishable from "not set"
	Endpoints        []string
	Notes            *string
	EnrollmentStatus EnrollmentStatus
}

// --- Validation ---

func validateNode(node LegacyNode) error {
	if node.Name == "" {
		return ErrInvalidName
	}
	if !isValidRole(node.Role) {
		return ErrInvalidRole
	}
	if node.Platform == "" {
		return fmt.Errorf("platform is required")
	}
	return nil
}

func isValidRole(role LegacyNodeRole) bool {
	switch role {
	case LegacyRoleClient, LegacyRoleRelay, LegacyRoleExit, LegacyRoleObserver, LegacyRoleAdmin:
		return true
	default:
		return false
	}
}

// --- Persistence ---

type registryFile struct {
	Version int              `json:"version"`
	Nodes   map[string]*LegacyNode `json:"nodes"`
}

func (r *Registry) save() error {
	path := filepath.Join(r.dataDir, RegistryFileName)
	tmpPath := path + ".tmp"

	data := registryFile{
		Version: 1,
		Nodes:   r.nodes,
	}

	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal registry: %w", err)
	}

	// Atomic write: write to temp, then rename.
	if err := os.WriteFile(tmpPath, encoded, FilePermission); err != nil {
		return fmt.Errorf("write registry temp: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("rename registry: %w", err)
	}

	return nil
}

func (r *Registry) load() error {
	path := filepath.Join(r.dataDir, RegistryFileName)

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // Fresh start
		}
		return fmt.Errorf("read registry: %w", err)
	}

	var file registryFile
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("parse registry: %w", err)
	}

	if file.Nodes != nil {
		r.nodes = file.Nodes
	}

	return nil
}

// sortNodes sorts a slice of nodes by name (simple insertion sort — registry is small).
func sortNodes(nodes []LegacyNode) {
	for i := 1; i < len(nodes); i++ {
		key := nodes[i]
		j := i - 1
		for j >= 0 && nodes[j].Name > key.Name {
			nodes[j+1] = nodes[j]
			j--
		}
		nodes[j+1] = key
	}
}
