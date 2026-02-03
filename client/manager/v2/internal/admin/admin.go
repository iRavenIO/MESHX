// Package admin provides admin operations for the MESHX Manager.
// It integrates with the admin/core cryptographic primitives, YubiKey signing,
// and database storage for a complete admin management solution.
package admin

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/yubikey"
	"github.com/iRavenIO/MESHX/core/gossip"
)

// Common errors
var (
	ErrNoAdminKey        = errors.New("no admin key configured")
	ErrArtifactNotSigned = errors.New("artifact is not signed")
	ErrInvalidSignature  = errors.New("invalid signature")
	ErrEpochMismatch     = errors.New("epoch mismatch - monotonicity violation")
	ErrYubiKeyRequired   = errors.New("YubiKey required for signing operations")
)

// Service provides admin operations with YubiKey integration.
type Service struct {
	artifactStore *store.AdminArtifactStore
	keyStore      *store.AdminKeyStore
	auditStore    *store.AdminAuditStore
	nodeStore     *store.NodeStore
	piv           *yubikey.PIVAuth
}

// NewService creates a new admin service.
func NewService(db *store.DB, piv *yubikey.PIVAuth) *Service {
	return &Service{
		artifactStore: store.NewAdminArtifactStore(db),
		keyStore:      store.NewAdminKeyStore(db),
		auditStore:    store.NewAdminAuditStore(db),
		nodeStore:     store.NewNodeStore(db),
		piv:           piv,
	}
}

// NodeStore returns the underlying node store.
func (s *Service) NodeStore() *store.NodeStore {
	return s.nodeStore
}

// ArtifactStore returns the underlying artifact store.
func (s *Service) ArtifactStore() *store.AdminArtifactStore {
	return s.artifactStore
}

// KeyStore returns the underlying key store.
func (s *Service) KeyStore() *store.AdminKeyStore {
	return s.keyStore
}

// AuditStore returns the underlying audit store.
func (s *Service) AuditStore() *store.AdminAuditStore {
	return s.auditStore
}

// YubiKeyStatus returns the current status of YubiKey detection.
type YubiKeyStatus struct {
	Present     bool   `json:"present"`
	HasKey      bool   `json:"has_key"`
	Status      string `json:"status"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Algorithm   string `json:"algorithm,omitempty"`
	Serial      uint32 `json:"serial,omitempty"`
	Version     string `json:"version,omitempty"`
}

// DetectYubiKey checks if a YubiKey is connected and has a valid key.
func (s *Service) DetectYubiKey() (*YubiKeyStatus, error) {
	if s.piv == nil {
		return &YubiKeyStatus{
			Present: false,
			HasKey:  false,
			Status:  "YubiKey support not initialized",
		}, nil
	}

	status, keyInfo, err := s.piv.DetectDevice()
	if err != nil {
		return nil, fmt.Errorf("detect YubiKey: %w", err)
	}

	result := &YubiKeyStatus{
		Status: status.String(),
	}

	switch status {
	case yubikey.DeviceStatusPresent:
		result.Present = true
		result.HasKey = true
		if keyInfo != nil {
			result.Fingerprint = keyInfo.Fingerprint
			result.Algorithm = keyInfo.Algorithm
			result.Serial = keyInfo.Serial
			result.Version = keyInfo.Version
		}
	case yubikey.DeviceStatusNoKey:
		result.Present = true
		result.HasKey = false
	case yubikey.DeviceStatusAbsent:
		result.Present = false
		result.HasKey = false
	}

	return result, nil
}

// RegisterYubiKeyRequest contains the request to register a YubiKey as admin key.
type RegisterYubiKeyRequest struct {
	PIN       string `json:"pin"`
	Notes     string `json:"notes,omitempty"`
	SetAsPrimary bool `json:"set_as_primary"`
}

// RegisterYubiKey registers the connected YubiKey as an admin key.
// This performs a challenge-response to verify the key and then stores it.
func (s *Service) RegisterYubiKey(req *RegisterYubiKeyRequest) (*store.AdminKey, error) {
	if s.piv == nil {
		return nil, ErrYubiKeyRequired
	}

	// First, get the public key (doesn't require PIN)
	pubKeyBytes, keyInfo, err := s.piv.GetPublicKey()
	if err != nil {
		return nil, fmt.Errorf("get public key: %w", err)
	}

	// Perform challenge-response to verify PIN
	result, err := s.piv.AuthorityChallenge(req.PIN)
	if err != nil {
		return nil, fmt.Errorf("YubiKey challenge failed: %w", err)
	}

	if !result.Success {
		return nil, fmt.Errorf("YubiKey authentication failed: %s", result.Error)
	}

	// Check if key is already registered
	existing, err := s.keyStore.GetByFingerprint(keyInfo.Fingerprint)
	if err != nil {
		return nil, fmt.Errorf("check existing key: %w", err)
	}
	if existing != nil {
		if existing.RevokedAt != nil {
			return nil, errors.New("this key was previously revoked")
		}
		return existing, nil // Already registered
	}

	// Create new admin key record
	key := &store.AdminKey{
		KeyID:       fmt.Sprintf("yubikey-%d-%s", keyInfo.Serial, keyInfo.Fingerprint[:16]),
		PublicKey:   pubKeyBytes,
		Algorithm:   keyInfo.Algorithm,
		Slot:        "9A", // Authentication slot
		Fingerprint: keyInfo.Fingerprint,
		IsPrimary:   req.SetAsPrimary,
		Notes:       req.Notes,
	}

	if err := s.keyStore.Create(key); err != nil {
		return nil, fmt.Errorf("store admin key: %w", err)
	}

	// Log the registration
	if err := s.logAudit("admin_key_registered", nil, "add_key", key.KeyID,
		fmt.Sprintf("Registered YubiKey as admin key: %s", key.KeyID), nil); err != nil {
		// Log error but don't fail
		fmt.Printf("warning: failed to log audit entry: %v\n", err)
	}

	return key, nil
}

// CreateAddNodeArtifact creates a signed AddNode artifact.
type CreateAddNodeRequest struct {
	NodeID       string `json:"node_id"`
	NodeName     string `json:"node_name,omitempty"`     // Human-readable name for node
	PublicKey    []byte `json:"public_key"`
	Role         string `json:"role"`
	Region       string `json:"region"`
	Country      string `json:"country,omitempty"`       // ISO 3166-1 alpha-2
	IPAddress    string `json:"ip_address,omitempty"`    // Node's public IP address
	Port         int    `json:"port,omitempty"`          // Node's port (default 4433)
	ASN          string `json:"asn,omitempty"`
	MaxBandwidth uint64 `json:"max_bandwidth,omitempty"`
	Notes        string `json:"notes,omitempty"`
	AutoSeed     bool   `json:"auto_seed,omitempty"`     // Include in client enrollment seeds
	PIN          string `json:"pin"`                     // YubiKey PIN for signing
}

// CreateAddNodeArtifact creates and signs an AddNode artifact.
func (s *Service) CreateAddNodeArtifact(req *CreateAddNodeRequest) (*store.AdminArtifact, error) {
	// Get the active admin key
	adminKey, err := s.keyStore.GetPrimary()
	if err != nil {
		return nil, fmt.Errorf("get admin key: %w", err)
	}
	if adminKey == nil {
		return nil, ErrNoAdminKey
	}

	// Parse node role
	role, err := core.ParseNodeRole(req.Role)
	if err != nil {
		return nil, fmt.Errorf("invalid role: %w", err)
	}

	// Parse node ID
	nodeIDBytes, err := hex.DecodeString(req.NodeID)
	if err != nil || len(nodeIDBytes) != 32 {
		return nil, fmt.Errorf("invalid node ID: must be 64 hex characters")
	}
	var nodeID gossip.NodeID
	copy(nodeID[:], nodeIDBytes)

	// Create payload
	payload := &core.AddNodePayload{
		NodeID:       nodeID,
		PublicKey:    ed25519.PublicKey(req.PublicKey),
		Role:         role,
		RegionTag:    req.Region,
		ASNTag:       req.ASN,
		MaxBandwidth: req.MaxBandwidth,
		Notes:        req.Notes,
	}

	// Encode payload
	payloadBytes, err := core.EncodeAddNodePayload(payload)
	if err != nil {
		return nil, fmt.Errorf("encode payload: %w", err)
	}

	// Get next epoch
	epoch, err := s.artifactStore.NextEpoch(store.AdminArtifactAddNode)
	if err != nil {
		return nil, fmt.Errorf("get next epoch: %w", err)
	}

	// Create the artifact
	artifact := core.NewArtifact(core.ArtifactTypeAddNode, uint64(epoch), payloadBytes)

	// Sign with YubiKey
	signature, err := s.signWithYubiKey(artifact.CanonicalEncoding(), req.PIN)
	if err != nil {
		return nil, fmt.Errorf("sign artifact: %w", err)
	}
	artifact.Signature = signature

	// Store the artifact
	storeArtifact := &store.AdminArtifact{
		ArtifactType: store.AdminArtifactAddNode,
		Epoch:        epoch,
		Timestamp:    artifact.Timestamp,
		Payload:      artifact.Payload,
		Signature:    artifact.Signature,
		SignerKeyID:  adminKey.KeyID,
		NodeID:       &req.NodeID,
		Status:       "active",
	}

	if err := s.artifactStore.Create(storeArtifact); err != nil {
		return nil, fmt.Errorf("store artifact: %w", err)
	}

	// Log to audit
	if err := s.logAudit("add_node", &storeArtifact.ID, "create", adminKey.KeyID,
		fmt.Sprintf("Created AddNode artifact for node %s (role: %s)", req.NodeID, req.Role),
		map[string]string{"node_id": req.NodeID, "role": req.Role}); err != nil {
		fmt.Printf("warning: failed to log audit entry: %v\n", err)
	}

	// Sync with nodes table for operational use (seeds, etc.)
	if err := s.syncNodeFromArtifact(req); err != nil {
		fmt.Printf("warning: failed to sync node to nodes table: %v\n", err)
		// Don't fail - artifact was created successfully
	}

	return storeArtifact, nil
}

// syncNodeFromArtifact creates or updates a node in the nodes table based on the artifact request.
// This ensures that operational data (IP, port, auto_seed) is synced for seed generation.
func (s *Service) syncNodeFromArtifact(req *CreateAddNodeRequest) error {
	if s.nodeStore == nil {
		return errors.New("node store not initialized")
	}

	// Determine node role
	var role store.NodeRole
	switch req.Role {
	case "relay":
		role = store.NodeRoleRelay
	case "exit":
		role = store.NodeRoleExit
	case "client":
		role = store.NodeRoleClient
	case "admin":
		role = store.NodeRoleAdmin
	default:
		role = store.NodeRole(req.Role)
	}

	// Normalize public key to hex format
	publicKeyHex := hex.EncodeToString(req.PublicKey)

	// Generate node name if not provided
	nodeName := req.NodeName
	if nodeName == "" {
		// Use first 16 chars of node ID as name
		nodeName = fmt.Sprintf("node-%s", req.NodeID[:min(16, len(req.NodeID))])
	}

	// Default port
	port := req.Port
	if port == 0 {
		port = 4433
	}

	// Check if node already exists (by public key)
	existingNodes, err := s.nodeStore.List(store.NodeFilter{})
	if err != nil {
		return fmt.Errorf("list nodes: %w", err)
	}

	var existingNode *store.Node
	for _, n := range existingNodes {
		normalizedKey, _ := store.NormalizePublicKey(n.PublicKey)
		if normalizedKey == publicKeyHex {
			existingNode = &n
			break
		}
	}

	if existingNode != nil {
		// Update existing node
		existingNode.IPAddress = req.IPAddress
		existingNode.Port = port
		existingNode.Region = req.Region
		existingNode.Country = req.Country
		existingNode.Role = role
		existingNode.Status = store.NodeStatusActivated
		if req.AutoSeed {
			existingNode.AutoSeed = true
		}
		// Auto-enable seeds for relay/exit nodes
		if role == store.NodeRoleRelay || role == store.NodeRoleExit {
			existingNode.AutoSeed = true
		}

		if err := s.nodeStore.Update(existingNode); err != nil {
			return fmt.Errorf("update node: %w", err)
		}
		fmt.Printf("Admin: Updated node %s with IP %s\n", existingNode.Name, req.IPAddress)
	} else {
		// Create new node
		node := &store.Node{
			Name:      nodeName,
			Role:      role,
			Platform:  "linux", // Default platform for server nodes
			Region:    req.Region,
			Country:   req.Country,
			Status:    store.NodeStatusActivated,
			IPAddress: req.IPAddress,
			Port:      port,
			PublicKey: publicKeyHex,
			AutoSeed:  req.AutoSeed || role == store.NodeRoleRelay || role == store.NodeRoleExit,
		}

		if err := s.nodeStore.Create(node); err != nil {
			return fmt.Errorf("create node: %w", err)
		}
		fmt.Printf("Admin: Created node %s with IP %s\n", nodeName, req.IPAddress)
	}

	return nil
}

// min returns the smaller of two integers.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// CreateRevokeNodeRequest contains the request to revoke a node.
type CreateRevokeNodeRequest struct {
	NodeID string `json:"node_id"`
	Reason string `json:"reason"`
	PIN    string `json:"pin"` // YubiKey PIN for signing
}

// CreateRevokeNodeArtifact creates and signs a RevokeNode artifact.
func (s *Service) CreateRevokeNodeArtifact(req *CreateRevokeNodeRequest) (*store.AdminArtifact, error) {
	// Get the active admin key
	adminKey, err := s.keyStore.GetPrimary()
	if err != nil {
		return nil, fmt.Errorf("get admin key: %w", err)
	}
	if adminKey == nil {
		return nil, ErrNoAdminKey
	}

	// Parse node ID
	nodeIDBytes, err := hex.DecodeString(req.NodeID)
	if err != nil || len(nodeIDBytes) != 32 {
		return nil, fmt.Errorf("invalid node ID: must be 64 hex characters")
	}
	var nodeID gossip.NodeID
	copy(nodeID[:], nodeIDBytes)

	// Create payload
	payload := &core.RevokeNodePayload{
		NodeID: nodeID,
		Reason: req.Reason,
	}

	// Encode payload
	payloadBytes, err := core.EncodeRevokeNodePayload(payload)
	if err != nil {
		return nil, fmt.Errorf("encode payload: %w", err)
	}

	// Get next epoch
	epoch, err := s.artifactStore.NextEpoch(store.AdminArtifactRevokeNode)
	if err != nil {
		return nil, fmt.Errorf("get next epoch: %w", err)
	}

	// Create the artifact
	artifact := core.NewArtifact(core.ArtifactTypeRevokeNode, uint64(epoch), payloadBytes)

	// Sign with YubiKey
	signature, err := s.signWithYubiKey(artifact.CanonicalEncoding(), req.PIN)
	if err != nil {
		return nil, fmt.Errorf("sign artifact: %w", err)
	}
	artifact.Signature = signature

	// Store the artifact
	storeArtifact := &store.AdminArtifact{
		ArtifactType: store.AdminArtifactRevokeNode,
		Epoch:        epoch,
		Timestamp:    artifact.Timestamp,
		Payload:      artifact.Payload,
		Signature:    artifact.Signature,
		SignerKeyID:  adminKey.KeyID,
		NodeID:       &req.NodeID,
		Status:       "active",
	}

	if err := s.artifactStore.Create(storeArtifact); err != nil {
		return nil, fmt.Errorf("store artifact: %w", err)
	}

	// Mark any active AddNode artifacts for this node as superseded
	existingArtifacts, err := s.artifactStore.List(store.AdminArtifactFilter{
		ArtifactType: store.AdminArtifactAddNode,
		NodeID:       req.NodeID,
		Status:       "active",
	})
	if err == nil {
		for _, existing := range existingArtifacts {
			_ = s.artifactStore.UpdateStatus(existing.ID, "superseded")
		}
	}

	// Log to audit
	if err := s.logAudit("revoke_node", &storeArtifact.ID, "revoke", adminKey.KeyID,
		fmt.Sprintf("Revoked node %s: %s", req.NodeID, req.Reason),
		map[string]string{"node_id": req.NodeID, "reason": req.Reason}); err != nil {
		fmt.Printf("warning: failed to log audit entry: %v\n", err)
	}

	return storeArtifact, nil
}

// VerifyArtifact verifies the signature on an artifact.
func (s *Service) VerifyArtifact(artifactID string) (bool, error) {
	// Get the artifact
	artifact, err := s.artifactStore.Get(artifactID)
	if err != nil {
		return false, fmt.Errorf("get artifact: %w", err)
	}
	if artifact == nil {
		return false, errors.New("artifact not found")
	}

	// Get the signing key
	key, err := s.keyStore.Get(artifact.SignerKeyID)
	if err != nil {
		return false, fmt.Errorf("get signer key: %w", err)
	}
	if key == nil {
		return false, errors.New("signer key not found")
	}

	// Load the admin public key with algorithm from database
	algorithm, err := core.ParseKeyAlgorithm(key.Algorithm)
	if err != nil {
		// Fall back to Ed25519 for backward compatibility
		algorithm = core.KeyAlgorithmEd25519
	}
	adminKey, err := core.NewAdminPublicKey(key.PublicKey, algorithm)
	if err != nil {
		return false, fmt.Errorf("load public key: %w", err)
	}

	// Reconstruct the artifact
	coreArtifact := &core.Artifact{
		Type:      convertArtifactType(artifact.ArtifactType),
		Epoch:     uint64(artifact.Epoch),
		Timestamp: artifact.Timestamp,
		Payload:   artifact.Payload,
		Signature: artifact.Signature,
	}

	// Verify
	if err := coreArtifact.Verify(adminKey); err != nil {
		return false, nil
	}

	return true, nil
}

// GetAuditLogExport exports the audit log in human-readable format.
func (s *Service) GetAuditLogExport() (string, error) {
	entries, err := s.auditStore.List(store.AdminAuditFilter{})
	if err != nil {
		return "", fmt.Errorf("list audit entries: %w", err)
	}

	// Build export string
	var result string
	result += "MESHX ADMIN AUDIT LOG\n"
	result += "=====================\n\n"
	result += fmt.Sprintf("Total Entries: %d\n", len(entries))
	result += fmt.Sprintf("Export Time: %s\n\n", time.Now().UTC().Format(time.RFC3339))

	for _, entry := range entries {
		result += fmt.Sprintf("--- Entry %d ---\n", entry.Sequence)
		result += fmt.Sprintf("Timestamp: %s\n", entry.Timestamp.Format(time.RFC3339))
		result += fmt.Sprintf("Action: %s\n", entry.Action)
		result += fmt.Sprintf("Artifact Type: %s\n", entry.ArtifactType)
		result += fmt.Sprintf("Admin Key: %s\n", entry.AdminKeyID)
		result += fmt.Sprintf("Description: %s\n", entry.Description)
		if entry.ArtifactID != nil {
			result += fmt.Sprintf("Artifact ID: %s\n", *entry.ArtifactID)
		}
		result += fmt.Sprintf("Entry Hash: %s\n\n", entry.EntryHash)
	}

	return result, nil
}

// signWithYubiKey signs data using the connected YubiKey.
func (s *Service) signWithYubiKey(data []byte, pin string) ([]byte, error) {
	if s.piv == nil {
		return nil, ErrYubiKeyRequired
	}

	// Sign the data
	result, err := s.piv.SignData(data, pin)
	if err != nil {
		return nil, fmt.Errorf("YubiKey signing failed: %w", err)
	}

	if result.Signature == nil {
		return nil, fmt.Errorf("YubiKey signing failed: %s", result.Error)
	}

	return result.Signature, nil
}

// logAudit adds an entry to the audit log.
func (s *Service) logAudit(artifactType string, artifactID *string, action, adminKeyID, description string, metadata map[string]string) error {
	entry := &store.AdminAuditEntry{
		ArtifactID:   artifactID,
		ArtifactType: artifactType,
		Action:       action,
		AdminKeyID:   adminKeyID,
		Description:  description,
	}

	if metadata != nil {
		// Convert metadata to JSON string
		metadataBytes, err := json.Marshal(metadata)
		if err == nil {
			entry.Metadata = string(metadataBytes)
		}
	}

	return s.auditStore.Append(entry)
}

// convertArtifactType converts store artifact type to core artifact type.
func convertArtifactType(t store.AdminArtifactType) core.ArtifactType {
	switch t {
	case store.AdminArtifactAddNode:
		return core.ArtifactTypeAddNode
	case store.AdminArtifactRevokeNode:
		return core.ArtifactTypeRevokeNode
	case store.AdminArtifactUpdateNodePolicy, store.AdminArtifactUpdateGlobalPolicy:
		return core.ArtifactTypeUpdatePolicy
	case store.AdminArtifactAdminKeyRotation:
		return core.ArtifactTypeKeyRotation
	default:
		return core.ArtifactTypeUnknown
	}
}
