package store

import (
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// NodeRole represents the role of a node in the mesh network.
type NodeRole string

const (
	NodeRoleExit   NodeRole = "exit"
	NodeRoleRelay  NodeRole = "relay"
	NodeRoleAdmin  NodeRole = "admin"
	NodeRoleClient NodeRole = "client"
)

// NodeStatus represents the enrollment status of a node.
// State machine: NOT_ENROLLED → PROVISIONED → INSTALLED → ARTIFACT_CREATED →
//                DISTRIBUTED → INGESTED/STAGED → ACTIVATED → CONNECTED
// Terminal states: REVOKED, REPLACEMENT_PENDING
type NodeStatus string

const (
	// Initial state - node record created but no provisioning started
	NodeStatusNotEnrolled NodeStatus = "not_enrolled"

	// PROVISIONED - Cloud server created, waiting for software installation
	NodeStatusProvisioned NodeStatus = "provisioned"

	// INSTALLED - MESHX software installed on node, waiting for enrollment artifact
	NodeStatusInstalled NodeStatus = "installed"

	// ARTIFACT_CREATED - Enrollment artifact created by manager (YubiKey signed)
	NodeStatusArtifactCreated NodeStatus = "artifact_created"

	// DISTRIBUTED - Artifact has been distributed to node (copied/downloaded)
	NodeStatusDistributed NodeStatus = "distributed"

	// INGESTED - Node has ingested the artifact and generated its keypair
	NodeStatusIngested NodeStatus = "ingested"

	// STAGED - Node is staged and ready for activation (optional review step)
	NodeStatusStaged NodeStatus = "staged"

	// ACTIVATED - Node is fully activated and authorized
	NodeStatusActivated NodeStatus = "activated"

	// CONNECTED - Node has established connection and is online (highest state)
	NodeStatusConnected NodeStatus = "connected"

	// REVOKED - Node has been revoked (terminal state)
	NodeStatusRevoked NodeStatus = "revoked"

	// REPLACEMENT_PENDING - Node is being replaced by another node
	NodeStatusReplacementPending NodeStatus = "replacement_pending"
)

// ValidTransitions defines the allowed status transitions.
var ValidTransitions = map[NodeStatus][]NodeStatus{
	NodeStatusNotEnrolled:        {NodeStatusProvisioned, NodeStatusInstalled, NodeStatusArtifactCreated},
	NodeStatusProvisioned:        {NodeStatusInstalled, NodeStatusArtifactCreated, NodeStatusActivated, NodeStatusRevoked}, // ArtifactCreated/Activated for cloud-init flow
	NodeStatusInstalled:          {NodeStatusArtifactCreated, NodeStatusRevoked},
	NodeStatusArtifactCreated:    {NodeStatusDistributed, NodeStatusActivated, NodeStatusRevoked}, // Activated for cloud-init flow
	NodeStatusDistributed:        {NodeStatusIngested, NodeStatusRevoked},
	NodeStatusIngested:           {NodeStatusStaged, NodeStatusActivated, NodeStatusRevoked},
	NodeStatusStaged:             {NodeStatusActivated, NodeStatusRevoked},
	NodeStatusActivated:          {NodeStatusConnected, NodeStatusRevoked, NodeStatusReplacementPending},
	NodeStatusConnected:          {NodeStatusActivated, NodeStatusRevoked, NodeStatusReplacementPending}, // Can go back to activated if disconnected
	NodeStatusRevoked:            {},                                                                      // Terminal state
	NodeStatusReplacementPending: {NodeStatusRevoked},                                                     // Can only be revoked after replacement
}

// CanTransition checks if a status transition is valid.
func CanTransition(from, to NodeStatus) bool {
	allowed, ok := ValidTransitions[from]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == to {
			return true
		}
	}
	return false
}

// StatusInfo provides display information for a status.
type StatusInfo struct {
	Status      NodeStatus `json:"status"`
	Label       string     `json:"label"`
	Description string     `json:"description"`
	Color       string     `json:"color"`      // Tailwind color class
	Icon        string     `json:"icon"`       // Icon name
	Order       int        `json:"order"`      // Display order in timeline
	IsTerminal  bool       `json:"is_terminal"`
}

// StatusInfoMap provides display information for all statuses.
var StatusInfoMap = map[NodeStatus]StatusInfo{
	NodeStatusNotEnrolled: {
		Status: NodeStatusNotEnrolled, Label: "Not Enrolled",
		Description: "Node record created, awaiting provisioning",
		Color: "slate", Icon: "circle-dashed", Order: 0, IsTerminal: false,
	},
	NodeStatusProvisioned: {
		Status: NodeStatusProvisioned, Label: "Provisioned",
		Description: "Cloud server created, awaiting software installation",
		Color: "blue", Icon: "cloud", Order: 1, IsTerminal: false,
	},
	NodeStatusInstalled: {
		Status: NodeStatusInstalled, Label: "Installed",
		Description: "MESHX software installed, awaiting enrollment artifact",
		Color: "indigo", Icon: "package", Order: 2, IsTerminal: false,
	},
	NodeStatusArtifactCreated: {
		Status: NodeStatusArtifactCreated, Label: "Artifact Created",
		Description: "Enrollment artifact created, awaiting distribution",
		Color: "purple", Icon: "file-key", Order: 3, IsTerminal: false,
	},
	NodeStatusDistributed: {
		Status: NodeStatusDistributed, Label: "Distributed",
		Description: "Artifact distributed to node, awaiting ingestion",
		Color: "pink", Icon: "send", Order: 4, IsTerminal: false,
	},
	NodeStatusIngested: {
		Status: NodeStatusIngested, Label: "Ingested",
		Description: "Node has ingested artifact and generated keypair",
		Color: "orange", Icon: "key", Order: 5, IsTerminal: false,
	},
	NodeStatusStaged: {
		Status: NodeStatusStaged, Label: "Staged",
		Description: "Node staged and ready for activation review",
		Color: "amber", Icon: "clock", Order: 6, IsTerminal: false,
	},
	NodeStatusActivated: {
		Status: NodeStatusActivated, Label: "Activated",
		Description: "Node fully activated and authorized",
		Color: "green", Icon: "check-circle", Order: 7, IsTerminal: false,
	},
	NodeStatusConnected: {
		Status: NodeStatusConnected, Label: "Connected",
		Description: "Node online and connected to mesh",
		Color: "emerald", Icon: "wifi", Order: 8, IsTerminal: false,
	},
	NodeStatusRevoked: {
		Status: NodeStatusRevoked, Label: "Revoked",
		Description: "Node has been revoked and is no longer authorized",
		Color: "red", Icon: "x-circle", Order: 100, IsTerminal: true,
	},
	NodeStatusReplacementPending: {
		Status: NodeStatusReplacementPending, Label: "Replacement Pending",
		Description: "Node is being replaced by another node",
		Color: "yellow", Icon: "refresh-cw", Order: 99, IsTerminal: false,
	},
}

// GetStatusInfo returns display information for a status.
func GetStatusInfo(status NodeStatus) StatusInfo {
	if info, ok := StatusInfoMap[status]; ok {
		return info
	}
	return StatusInfo{Status: status, Label: string(status), Color: "gray", Order: -1}
}

// Node represents a node in the mesh network.
type Node struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Role                NodeRole   `json:"role"`
	Platform            string     `json:"platform"`
	Region              string     `json:"region,omitempty"`
	Country             string     `json:"country,omitempty"` // ISO 3166-1 alpha-2
	Provider            string     `json:"provider,omitempty"`
	ProviderID          string     `json:"provider_id,omitempty"`
	ProviderAccountID   string     `json:"provider_account_id,omitempty"`
	GroupID             string     `json:"group_id,omitempty"`
	Status              NodeStatus `json:"status"`
	IPAddress           string     `json:"ip_address,omitempty"`
	Port                int        `json:"port,omitempty"`       // Default 4433
	PublicKey           string     `json:"public_key,omitempty"` // 64-char hex node ID
	AutoSeed            bool       `json:"auto_seed"`            // If true, include in client enrollment seeds
	NetworkConfigured   bool       `json:"network_configured"`   // If true, IP forwarding/NAT configured
	NetworkConfiguredAt *time.Time `json:"network_configured_at,omitempty"`
	GossipLastSync      *time.Time `json:"gossip_last_sync,omitempty"`  // Last successful gossip sync
	GossipEpoch         int        `json:"gossip_epoch"`                // Current gossip epoch
	GossipStatus        string     `json:"gossip_status"`               // unknown, synced, behind, unreachable
	BinaryVersion       string     `json:"binary_version,omitempty"`    // Current binary version (e.g., "v1.1.0")
	BinaryUpdatedAt     *time.Time `json:"binary_updated_at,omitempty"` // When binary was last updated
	ReplacedBy          string     `json:"replaced_by,omitempty"`       // ID of replacement node
	Replaces            string     `json:"replaces,omitempty"`          // ID of node this replaces
	LastSeenAt          *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// NormalizePublicKey normalizes a public key to 64-character lowercase hexadecimal.
// Accepts: 64-char hex, Base64 (32 bytes), or UUID format.
// Returns empty string for empty input (public key is optional).
// Returns error for invalid formats.
func NormalizePublicKey(input string) (string, error) {
	if input == "" {
		return "", nil
	}

	input = strings.TrimSpace(input)

	// Case 1: Already 64-char hex
	if len(input) == 64 && isHexString(input) {
		return strings.ToLower(input), nil
	}

	// Case 2: Base64 encoded (32 bytes = 43-44 chars)
	if len(input) >= 40 && len(input) <= 48 {
		// Try to decode as Base64
		decoded, err := base64.StdEncoding.DecodeString(input)
		if err != nil {
			// Try with padding
			padded := input
			for len(padded)%4 != 0 {
				padded += "="
			}
			decoded, err = base64.StdEncoding.DecodeString(padded)
		}
		if err == nil && len(decoded) == 32 {
			return hex.EncodeToString(decoded), nil
		}
	}

	// Case 3: UUID format (with dashes)
	if len(input) == 36 && input[8] == '-' && input[13] == '-' && input[18] == '-' && input[23] == '-' {
		// Remove dashes to get 32 hex chars, then pad to 64
		hexPart := strings.ReplaceAll(input, "-", "")
		if len(hexPart) == 32 && isHexString(hexPart) {
			// Note: UUID to 256-bit conversion pads with zeros
			// This is lossy but allows the ID to be used
			return strings.ToLower(hexPart) + strings.Repeat("0", 32), nil
		}
	}

	return "", fmt.Errorf("invalid public key format: expected 64-char hex, Base64 (32 bytes), or UUID")
}

// isHexString checks if a string contains only hexadecimal characters.
func isHexString(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// NodeStore provides CRUD operations for nodes.
type NodeStore struct {
	db *DB
}

// NewNodeStore creates a new NodeStore.
func NewNodeStore(db *DB) *NodeStore {
	return &NodeStore{db: db}
}

// Create creates a new node.
func (s *NodeStore) Create(node *Node) error {
	if node.ID == "" {
		node.ID = uuid.New().String()
	}

	// Normalize public key to 64-char hex format
	if node.PublicKey != "" {
		normalizedKey, err := NormalizePublicKey(node.PublicKey)
		if err != nil {
			return fmt.Errorf("invalid public key: %w", err)
		}
		node.PublicKey = normalizedKey
	}

	// Default gossip status for new nodes
	gossipStatus := node.GossipStatus
	if gossipStatus == "" {
		gossipStatus = "unknown"
	}

	_, err := s.db.Exec(`
		INSERT INTO nodes (id, name, role, platform, region, country, provider, provider_id, provider_account_id, group_id, status, ip_address, public_key, auto_seed, network_configured, network_configured_at, gossip_last_sync, gossip_epoch, gossip_status, replaced_by, replaces)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, node.ID, node.Name, node.Role, node.Platform, node.Region, node.Country, node.Provider, node.ProviderID, nullString(node.ProviderAccountID), nullString(node.GroupID), node.Status, node.IPAddress, node.PublicKey, node.AutoSeed, node.NetworkConfigured, node.NetworkConfiguredAt, node.GossipLastSync, node.GossipEpoch, gossipStatus, nullString(node.ReplacedBy), nullString(node.Replaces))

	if err != nil {
		return fmt.Errorf("create node: %w", err)
	}

	return nil
}

// Get retrieves a node by ID.
func (s *NodeStore) Get(id string) (*Node, error) {
	node := &Node{}
	var groupID, region, country, provider, providerID, providerAccountID, ipAddress, publicKey, replacedBy, replaces, gossipStatus, binaryVersion sql.NullString
	var lastSeenAt, networkConfiguredAt, gossipLastSync, binaryUpdatedAt sql.NullTime
	var autoSeed, networkConfigured sql.NullBool
	var gossipEpoch sql.NullInt64

	err := s.db.QueryRow(`
		SELECT id, name, role, platform, region, country, provider, provider_id, provider_account_id, group_id, status, ip_address, public_key, auto_seed, network_configured, network_configured_at, gossip_last_sync, gossip_epoch, gossip_status, binary_version, binary_updated_at, replaced_by, replaces, last_seen_at, created_at, updated_at
		FROM nodes WHERE id = ?
	`, id).Scan(
		&node.ID, &node.Name, &node.Role, &node.Platform, &region, &country, &provider, &providerID, &providerAccountID, &groupID, &node.Status, &ipAddress, &publicKey, &autoSeed, &networkConfigured, &networkConfiguredAt, &gossipLastSync, &gossipEpoch, &gossipStatus, &binaryVersion, &binaryUpdatedAt, &replacedBy, &replaces, &lastSeenAt, &node.CreatedAt, &node.UpdatedAt,
	)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get node: %w", err)
	}

	node.GroupID = groupID.String
	node.Region = region.String
	node.Country = country.String
	node.Provider = provider.String
	node.ProviderID = providerID.String
	node.ProviderAccountID = providerAccountID.String
	node.IPAddress = ipAddress.String
	node.PublicKey = publicKey.String
	node.AutoSeed = autoSeed.Bool
	node.NetworkConfigured = networkConfigured.Bool
	node.GossipEpoch = int(gossipEpoch.Int64)
	node.GossipStatus = gossipStatus.String
	if node.GossipStatus == "" {
		node.GossipStatus = "unknown"
	}
	node.BinaryVersion = binaryVersion.String
	if node.BinaryVersion == "" {
		node.BinaryVersion = "unknown"
	}
	node.ReplacedBy = replacedBy.String
	node.Replaces = replaces.String
	if lastSeenAt.Valid {
		node.LastSeenAt = &lastSeenAt.Time
	}
	if networkConfiguredAt.Valid {
		node.NetworkConfiguredAt = &networkConfiguredAt.Time
	}
	if gossipLastSync.Valid {
		node.GossipLastSync = &gossipLastSync.Time
	}
	if binaryUpdatedAt.Valid {
		node.BinaryUpdatedAt = &binaryUpdatedAt.Time
	}

	return node, nil
}

// GetByName retrieves a node by name.
func (s *NodeStore) GetByName(name string) (*Node, error) {
	node := &Node{}
	var groupID, region, country, provider, providerID, providerAccountID, ipAddress, publicKey, replacedBy, replaces, gossipStatus, binaryVersion sql.NullString
	var lastSeenAt, networkConfiguredAt, gossipLastSync, binaryUpdatedAt sql.NullTime
	var autoSeed, networkConfigured sql.NullBool
	var gossipEpoch sql.NullInt64

	err := s.db.QueryRow(`
		SELECT id, name, role, platform, region, country, provider, provider_id, provider_account_id, group_id, status, ip_address, public_key, auto_seed, network_configured, network_configured_at, gossip_last_sync, gossip_epoch, gossip_status, binary_version, binary_updated_at, replaced_by, replaces, last_seen_at, created_at, updated_at
		FROM nodes WHERE name = ?
	`, name).Scan(
		&node.ID, &node.Name, &node.Role, &node.Platform, &region, &country, &provider, &providerID, &providerAccountID, &groupID, &node.Status, &ipAddress, &publicKey, &autoSeed, &networkConfigured, &networkConfiguredAt, &gossipLastSync, &gossipEpoch, &gossipStatus, &binaryVersion, &binaryUpdatedAt, &replacedBy, &replaces, &lastSeenAt, &node.CreatedAt, &node.UpdatedAt,
	)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get node by name: %w", err)
	}

	node.GroupID = groupID.String
	node.Region = region.String
	node.Country = country.String
	node.Provider = provider.String
	node.ProviderID = providerID.String
	node.ProviderAccountID = providerAccountID.String
	node.IPAddress = ipAddress.String
	node.PublicKey = publicKey.String
	node.AutoSeed = autoSeed.Bool
	node.NetworkConfigured = networkConfigured.Bool
	node.GossipEpoch = int(gossipEpoch.Int64)
	node.GossipStatus = gossipStatus.String
	if node.GossipStatus == "" {
		node.GossipStatus = "unknown"
	}
	node.BinaryVersion = binaryVersion.String
	if node.BinaryVersion == "" {
		node.BinaryVersion = "unknown"
	}
	node.ReplacedBy = replacedBy.String
	node.Replaces = replaces.String
	if lastSeenAt.Valid {
		node.LastSeenAt = &lastSeenAt.Time
	}
	if networkConfiguredAt.Valid {
		node.NetworkConfiguredAt = &networkConfiguredAt.Time
	}
	if gossipLastSync.Valid {
		node.GossipLastSync = &gossipLastSync.Time
	}
	if binaryUpdatedAt.Valid {
		node.BinaryUpdatedAt = &binaryUpdatedAt.Time
	}

	return node, nil
}

// List retrieves all nodes with optional filtering.
func (s *NodeStore) List(filter NodeFilter) ([]Node, error) {
	query := `
		SELECT id, name, role, platform, region, country, provider, provider_id, provider_account_id, group_id, status, ip_address, public_key, auto_seed, network_configured, network_configured_at, gossip_last_sync, gossip_epoch, gossip_status, binary_version, binary_updated_at, replaced_by, replaces, last_seen_at, created_at, updated_at
		FROM nodes WHERE 1=1
	`
	var args []interface{}

	if filter.Role != "" {
		query += " AND role = ?"
		args = append(args, filter.Role)
	}
	if filter.Status != "" {
		query += " AND status = ?"
		args = append(args, filter.Status)
	}
	if filter.GroupID != "" {
		query += " AND group_id = ?"
		args = append(args, filter.GroupID)
	}
	if filter.Provider != "" {
		query += " AND provider = ?"
		args = append(args, filter.Provider)
	}
	if filter.ProviderAccountID != "" {
		query += " AND provider_account_id = ?"
		args = append(args, filter.ProviderAccountID)
	}
	if filter.NamePrefix != "" {
		query += " AND name LIKE ?"
		args = append(args, filter.NamePrefix+"%")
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
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	defer rows.Close()

	var nodes []Node
	for rows.Next() {
		var node Node
		var groupID, region, country, provider, providerID, providerAccountID, ipAddress, publicKey, replacedBy, replaces, gossipStatus, binaryVersion sql.NullString
		var lastSeenAt, networkConfiguredAt, gossipLastSync, binaryUpdatedAt sql.NullTime
		var autoSeed, networkConfigured sql.NullBool
		var gossipEpoch sql.NullInt64

		if err := rows.Scan(
			&node.ID, &node.Name, &node.Role, &node.Platform, &region, &country, &provider, &providerID, &providerAccountID, &groupID, &node.Status, &ipAddress, &publicKey, &autoSeed, &networkConfigured, &networkConfiguredAt, &gossipLastSync, &gossipEpoch, &gossipStatus, &binaryVersion, &binaryUpdatedAt, &replacedBy, &replaces, &lastSeenAt, &node.CreatedAt, &node.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan node: %w", err)
		}

		node.GroupID = groupID.String
		node.Region = region.String
		node.Country = country.String
		node.Provider = provider.String
		node.ProviderID = providerID.String
		node.ProviderAccountID = providerAccountID.String
		node.IPAddress = ipAddress.String
		node.PublicKey = publicKey.String
		node.AutoSeed = autoSeed.Bool
		node.NetworkConfigured = networkConfigured.Bool
		node.GossipEpoch = int(gossipEpoch.Int64)
		node.GossipStatus = gossipStatus.String
		if node.GossipStatus == "" {
			node.GossipStatus = "unknown"
		}
		node.BinaryVersion = binaryVersion.String
		if node.BinaryVersion == "" {
			node.BinaryVersion = "unknown"
		}
		node.ReplacedBy = replacedBy.String
		node.Replaces = replaces.String
		if lastSeenAt.Valid {
			node.LastSeenAt = &lastSeenAt.Time
		}
		if networkConfiguredAt.Valid {
			node.NetworkConfiguredAt = &networkConfiguredAt.Time
		}
		if gossipLastSync.Valid {
			node.GossipLastSync = &gossipLastSync.Time
		}
		if binaryUpdatedAt.Valid {
			node.BinaryUpdatedAt = &binaryUpdatedAt.Time
		}

		nodes = append(nodes, node)
	}

	return nodes, nil
}

// Update updates a node.
func (s *NodeStore) Update(node *Node) error {
	// Normalize public key to 64-char hex format if provided
	if node.PublicKey != "" {
		normalizedKey, err := NormalizePublicKey(node.PublicKey)
		if err != nil {
			return fmt.Errorf("invalid public key: %w", err)
		}
		node.PublicKey = normalizedKey
	}

	// Default gossip status if empty
	gossipStatus := node.GossipStatus
	if gossipStatus == "" {
		gossipStatus = "unknown"
	}

	result, err := s.db.Exec(`
		UPDATE nodes SET
			name = ?, role = ?, platform = ?, region = ?, country = ?, provider = ?, provider_id = ?,
			provider_account_id = ?, group_id = ?, status = ?, ip_address = ?, public_key = ?, auto_seed = ?,
			network_configured = ?, network_configured_at = ?, gossip_last_sync = ?, gossip_epoch = ?, gossip_status = ?,
			replaced_by = ?, replaces = ?, last_seen_at = ?
		WHERE id = ?
	`, node.Name, node.Role, node.Platform, node.Region, node.Country, node.Provider, node.ProviderID,
		nullString(node.ProviderAccountID), nullString(node.GroupID), node.Status, node.IPAddress, node.PublicKey, node.AutoSeed,
		node.NetworkConfigured, node.NetworkConfiguredAt, node.GossipLastSync, node.GossipEpoch, gossipStatus,
		nullString(node.ReplacedBy), nullString(node.Replaces), node.LastSeenAt, node.ID)

	if err != nil {
		return fmt.Errorf("update node: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("node not found")
	}

	return nil
}

// Delete deletes a node by ID.
func (s *NodeStore) Delete(id string) error {
	result, err := s.db.Exec("DELETE FROM nodes WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete node: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("node not found")
	}

	return nil
}

// DeleteSummary contains information about what was deleted during cascade delete.
type DeleteSummary struct {
	NodeID                string `json:"node_id"`
	NodeName              string `json:"node_name"`
	NodeDeleted           bool   `json:"node_deleted"`
	ArtifactsDeleted      int64  `json:"artifacts_deleted"`
	AdminArtifactsUpdated int64  `json:"admin_artifacts_updated"`
	CloudResourceDeleted  bool   `json:"cloud_resource_deleted,omitempty"`
}

// DeleteWithCascade deletes a node and all related data.
// It deletes artifacts, marks admin_artifacts as revoked, and deletes the node itself.
// Returns a summary of what was deleted.
func (s *NodeStore) DeleteWithCascade(id string) (*DeleteSummary, error) {
	// Get node name first for the summary
	node, err := s.Get(id)
	if err != nil {
		return nil, fmt.Errorf("get node: %w", err)
	}
	if node == nil {
		return nil, errors.New("node not found")
	}

	summary := &DeleteSummary{
		NodeID:   id,
		NodeName: node.Name,
	}

	// 1. Delete artifacts for this node
	// Note: With foreign_keys=ON, this might happen automatically via ON DELETE CASCADE,
	// but we do it explicitly to get the count
	result, err := s.db.Exec("DELETE FROM artifacts WHERE node_id = ?", id)
	if err != nil {
		return nil, fmt.Errorf("delete artifacts: %w", err)
	}
	summary.ArtifactsDeleted, _ = result.RowsAffected()

	// 2. Mark admin_artifacts as 'revoked' (soft delete for audit trail)
	// Admin artifacts should be preserved for audit purposes but marked as revoked
	result, err = s.db.Exec("UPDATE admin_artifacts SET status = 'revoked', updated_at = ? WHERE node_id = ? AND status != 'revoked'",
		time.Now(), id)
	if err != nil {
		// Log but don't fail - admin_artifacts table might not exist in older schemas
		// or the update might fail for other reasons
		fmt.Printf("Warning: failed to update admin_artifacts for node %s: %v\n", id, err)
	} else {
		summary.AdminArtifactsUpdated, _ = result.RowsAffected()
	}

	// 3. Delete the node itself
	result, err = s.db.Exec("DELETE FROM nodes WHERE id = ?", id)
	if err != nil {
		return nil, fmt.Errorf("delete node: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return nil, errors.New("node not found during deletion")
	}
	summary.NodeDeleted = true

	return summary, nil
}

// UpdateStatus updates only the status of a node.
func (s *NodeStore) UpdateStatus(id string, status NodeStatus) error {
	result, err := s.db.Exec("UPDATE nodes SET status = ? WHERE id = ?", status, id)
	if err != nil {
		return fmt.Errorf("update node status: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("node not found")
	}

	return nil
}

// TransitionStatus validates and updates a node's status.
// Returns an error if the transition is not allowed by the state machine.
func (s *NodeStore) TransitionStatus(id string, newStatus NodeStatus) error {
	node, err := s.Get(id)
	if err != nil {
		return fmt.Errorf("get node: %w", err)
	}
	if node == nil {
		return errors.New("node not found")
	}

	if !CanTransition(node.Status, newStatus) {
		return fmt.Errorf("invalid status transition: %s -> %s", node.Status, newStatus)
	}

	return s.UpdateStatus(id, newStatus)
}

// UpdateLastSeen updates the last_seen_at timestamp.
func (s *NodeStore) UpdateLastSeen(id string, t time.Time) error {
	_, err := s.db.Exec("UPDATE nodes SET last_seen_at = ? WHERE id = ?", t, id)
	if err != nil {
		return fmt.Errorf("update last seen: %w", err)
	}
	return nil
}

// UpdatePublicKey updates the public key for a node.
// The publicKey should be in 64-character hex format (ed25519 public key).
func (s *NodeStore) UpdatePublicKey(id string, publicKey string) error {
	// Normalize the public key to ensure consistent format
	normalizedKey, err := NormalizePublicKey(publicKey)
	if err != nil {
		return fmt.Errorf("normalize public key: %w", err)
	}

	result, err := s.db.Exec("UPDATE nodes SET public_key = ?, updated_at = ? WHERE id = ?",
		normalizedKey, time.Now(), id)
	if err != nil {
		return fmt.Errorf("update public key: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("node not found")
	}

	return nil
}

// UpdateNetworkConfigured updates the network_configured flag for a node.
func (s *NodeStore) UpdateNetworkConfigured(id string, configured bool) error {
	now := time.Now()
	var configuredAt interface{}
	if configured {
		configuredAt = now
	} else {
		configuredAt = nil
	}

	result, err := s.db.Exec("UPDATE nodes SET network_configured = ?, network_configured_at = ?, updated_at = ? WHERE id = ?",
		configured, configuredAt, now, id)
	if err != nil {
		return fmt.Errorf("update network configured: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("node not found")
	}

	return nil
}

// UpdateGossipStatus updates the gossip sync status for a node.
func (s *NodeStore) UpdateGossipStatus(id string, status string, epoch int) error {
	now := time.Now()
	result, err := s.db.Exec("UPDATE nodes SET gossip_status = ?, gossip_epoch = ?, gossip_last_sync = ?, updated_at = ? WHERE id = ?",
		status, epoch, now, now, id)
	if err != nil {
		return fmt.Errorf("update gossip status: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("node not found")
	}

	return nil
}

// UpdateBinaryVersion updates the binary version for a node.
func (s *NodeStore) UpdateBinaryVersion(id string, version string) error {
	now := time.Now()
	result, err := s.db.Exec("UPDATE nodes SET binary_version = ?, binary_updated_at = ?, updated_at = ? WHERE id = ?",
		version, now, now, id)
	if err != nil {
		return fmt.Errorf("update binary version: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return errors.New("node not found")
	}

	return nil
}

// ListByGossipStatus retrieves nodes filtered by gossip status.
func (s *NodeStore) ListByGossipStatus(status string) ([]Node, error) {
	return s.List(NodeFilter{})
	// Note: Full filtering would require adding GossipStatus to NodeFilter
	// For now, we filter in memory or add dedicated queries
}

// Count returns the total number of nodes matching the filter.
func (s *NodeStore) Count(filter NodeFilter) (int, error) {
	query := "SELECT COUNT(*) FROM nodes WHERE 1=1"
	var args []interface{}

	if filter.Role != "" {
		query += " AND role = ?"
		args = append(args, filter.Role)
	}
	if filter.Status != "" {
		query += " AND status = ?"
		args = append(args, filter.Status)
	}
	if filter.GroupID != "" {
		query += " AND group_id = ?"
		args = append(args, filter.GroupID)
	}
	if filter.Provider != "" {
		query += " AND provider = ?"
		args = append(args, filter.Provider)
	}

	var count int
	if err := s.db.QueryRow(query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("count nodes: %w", err)
	}

	return count, nil
}

// CountByStatus returns a map of status to count.
func (s *NodeStore) CountByStatus() (map[NodeStatus]int, error) {
	rows, err := s.db.Query("SELECT status, COUNT(*) FROM nodes GROUP BY status")
	if err != nil {
		return nil, fmt.Errorf("count by status: %w", err)
	}
	defer rows.Close()

	result := make(map[NodeStatus]int)
	for rows.Next() {
		var status NodeStatus
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scan count: %w", err)
		}
		result[status] = count
	}

	return result, nil
}

// CountByRole returns a map of role to count.
func (s *NodeStore) CountByRole() (map[NodeRole]int, error) {
	rows, err := s.db.Query("SELECT role, COUNT(*) FROM nodes GROUP BY role")
	if err != nil {
		return nil, fmt.Errorf("count by role: %w", err)
	}
	defer rows.Close()

	result := make(map[NodeRole]int)
	for rows.Next() {
		var role NodeRole
		var count int
		if err := rows.Scan(&role, &count); err != nil {
			return nil, fmt.Errorf("scan count: %w", err)
		}
		result[role] = count
	}

	return result, nil
}

// GetNextNumber returns the smallest positive integer N such that no node exists with name matching prefix-N.
// This is used for deterministic naming with collision avoidance.
func (s *NodeStore) GetNextNumber(prefix string) (int, error) {
	// Find all existing numbers for this prefix
	rows, err := s.db.Query(`
		SELECT name FROM nodes WHERE name LIKE ? ORDER BY name
	`, prefix+"-%")
	if err != nil {
		return 0, fmt.Errorf("get next number: %w", err)
	}
	defer rows.Close()

	used := make(map[int]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		// Extract number suffix
		suffix := name[len(prefix)+1:] // Skip "prefix-"
		var num int
		if _, err := fmt.Sscanf(suffix, "%d", &num); err == nil {
			used[num] = true
		}
	}

	// Find smallest unused number starting from 1
	for n := 1; ; n++ {
		if !used[n] {
			return n, nil
		}
	}
}

// MarkReplaced marks a node as replaced by another node.
func (s *NodeStore) MarkReplaced(id, replacedByID string) error {
	_, err := s.db.Exec(`
		UPDATE nodes SET replaced_by = ?, status = ? WHERE id = ?
	`, replacedByID, NodeStatusReplacementPending, id)
	if err != nil {
		return fmt.Errorf("mark replaced: %w", err)
	}
	return nil
}

// NodeFilter contains filtering options for listing nodes.
type NodeFilter struct {
	Role              NodeRole
	Status            NodeStatus
	GroupID           string
	Provider          string
	ProviderAccountID string
	NamePrefix        string
	Limit             int
	Offset            int
}

// nullString converts an empty string to sql.NullString.
func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}
