package server

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/iRavenIO/MESHX/core/gossip"
)

const (
	// ArtifactPendingDir is where artifacts are dropped on nodes for processing.
	ArtifactPendingDir = "/var/lib/meshx/artifacts/pending"
)

// CreateBootstrapBundle creates a BootstrapBundle artifact containing all activated nodes.
func (s *Server) CreateBootstrapBundle() (*core.Artifact, error) {
	// Get all activated relay and exit nodes
	nodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		return nil, fmt.Errorf("failed to list nodes: %w", err)
	}

	var seedNodes []core.SeedNodeDescriptor
	for _, node := range nodes {
		// Only include activated/connected relay and exit nodes
		if node.Status != store.NodeStatusActivated && node.Status != store.NodeStatusConnected {
			continue
		}
		if node.Role != store.NodeRoleRelay && node.Role != store.NodeRoleExit {
			continue
		}
		if node.IPAddress == "" || node.PublicKey == "" {
			continue
		}

		// Parse node's public key (hex)
		pubKeyBytes, err := hex.DecodeString(node.PublicKey)
		if err != nil {
			fmt.Printf("[BootstrapBundle] Invalid public key for node %s: %v\n", node.ID, err)
			continue
		}

		// Derive node ID (SHA256 of public key) - this is how gossip.NodeID is computed
		nodeIDHash := sha256.Sum256(pubKeyBytes)
		var nodeID gossip.NodeID
		copy(nodeID[:], nodeIDHash[:])

		// Build endpoint
		endpoint := fmt.Sprintf("%s:4433", node.IPAddress)
		if node.Port != 0 {
			endpoint = fmt.Sprintf("%s:%d", node.IPAddress, node.Port)
		}

		seedNodes = append(seedNodes, core.SeedNodeDescriptor{
			NodeID:    nodeID,
			Endpoints: []string{endpoint},
			RegionTag: node.Region,
			PublicKey: ed25519.PublicKey(pubKeyBytes),
		})
	}

	if len(seedNodes) == 0 {
		return nil, fmt.Errorf("no activated nodes available for bootstrap bundle")
	}

	// Get admin public key with algorithm
	adminKeyInfo, err := s.getAdminKeyInfo()
	if err != nil {
		return nil, fmt.Errorf("failed to get admin public key: %w", err)
	}

	// Create payload with algorithm-aware admin key
	payload := core.BootstrapBundlePayload{
		SeedNodes:         seedNodes,
		AdminKey:          adminKeyInfo.PublicKey,
		AdminKeyAlgorithm: adminKeyInfo.Algorithm,
		Version:           2, // Version 2 for algorithm support
	}

	payloadBytes, err := core.EncodeBootstrapBundlePayload(&payload)
	if err != nil {
		return nil, fmt.Errorf("failed to encode payload: %w", err)
	}

	// Get next epoch
	epochStore := store.NewEpochStore(s.db)
	epoch, err := epochStore.GetNextEpoch()
	if err != nil {
		return nil, fmt.Errorf("failed to get next epoch: %w", err)
	}

	// Create artifact
	artifact := core.NewArtifact(core.ArtifactTypeBootstrapBundle, epoch, payloadBytes)

	fmt.Printf("[BootstrapBundle] Created artifact with %d seed nodes, epoch %d\n", len(seedNodes), epoch)

	return artifact, nil
}

// CreateAddNodeArtifact creates an AddNode artifact for a specific node.
func (s *Server) CreateAddNodeArtifact(node *store.Node) (*core.Artifact, error) {
	if node == nil {
		return nil, fmt.Errorf("node cannot be nil")
	}

	// Parse public key
	pubKeyBytes, err := hex.DecodeString(node.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("invalid public key: %w", err)
	}

	// Derive node ID
	nodeIDHash := sha256.Sum256(pubKeyBytes)
	var nodeID gossip.NodeID
	copy(nodeID[:], nodeIDHash[:])

	// Parse role
	var role core.NodeRole
	switch node.Role {
	case store.NodeRoleRelay:
		role = core.NodeRoleRelay
	case store.NodeRoleExit:
		role = core.NodeRoleExit
	default:
		return nil, fmt.Errorf("invalid node role: %s", node.Role)
	}

	// Create payload
	payload := core.AddNodePayload{
		NodeID:    nodeID,
		PublicKey: ed25519.PublicKey(pubKeyBytes),
		Role:      role,
		RegionTag: node.Region,
		Notes:     node.Name,
	}

	payloadBytes, err := core.EncodeAddNodePayload(&payload)
	if err != nil {
		return nil, fmt.Errorf("failed to encode payload: %w", err)
	}

	// Get next epoch
	epochStore := store.NewEpochStore(s.db)
	epoch, err := epochStore.GetNextEpoch()
	if err != nil {
		return nil, fmt.Errorf("failed to get next epoch: %w", err)
	}

	artifact := core.NewArtifact(core.ArtifactTypeAddNode, epoch, payloadBytes)

	fmt.Printf("[AddNode] Created artifact for %s, epoch %d\n", node.Name, epoch)

	return artifact, nil
}

// CreateRevokeNodeArtifact creates a RevokeNode artifact.
func (s *Server) CreateRevokeNodeArtifact(nodeID string, reason string) (*core.Artifact, error) {
	// Get node to find its public key for gossip.NodeID derivation
	node, err := s.nodes.Get(nodeID)
	if err != nil {
		return nil, fmt.Errorf("node not found: %w", err)
	}
	if node == nil {
		return nil, fmt.Errorf("node not found: %s", nodeID)
	}

	// Parse public key to derive gossip node ID
	pubKeyBytes, err := hex.DecodeString(node.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("invalid public key: %w", err)
	}

	nodeIDHash := sha256.Sum256(pubKeyBytes)
	var gossipNodeID gossip.NodeID
	copy(gossipNodeID[:], nodeIDHash[:])

	// Create payload
	payload := core.RevokeNodePayload{
		NodeID: gossipNodeID,
		Reason: reason,
	}

	payloadBytes, err := core.EncodeRevokeNodePayload(&payload)
	if err != nil {
		return nil, fmt.Errorf("failed to encode payload: %w", err)
	}

	// Get next epoch
	epochStore := store.NewEpochStore(s.db)
	epoch, err := epochStore.GetNextEpoch()
	if err != nil {
		return nil, fmt.Errorf("failed to get next epoch: %w", err)
	}

	artifact := core.NewArtifact(core.ArtifactTypeRevokeNode, epoch, payloadBytes)

	fmt.Printf("[RevokeNode] Created artifact for %s, reason: %s, epoch %d\n", node.Name, reason, epoch)

	return artifact, nil
}

// SignArtifact signs an artifact with the admin identity from YubiKey.
// Returns the signed artifact (signature field populated).
func (s *Server) SignArtifact(artifact *core.Artifact, pin string) error {
	if s.pivAuth == nil {
		return fmt.Errorf("YubiKey PIV auth not configured")
	}

	// Get the canonical encoding of the artifact (what we sign)
	dataToSign := artifact.CanonicalEncoding()

	// Sign with YubiKey
	result, err := s.pivAuth.SignData(dataToSign, pin)
	if err != nil {
		return fmt.Errorf("YubiKey signing failed: %w", err)
	}

	if result.Signature == nil {
		return fmt.Errorf("YubiKey signing failed: %s", result.Error)
	}

	// Set the signature on the artifact
	artifact.Signature = result.Signature

	return nil
}

// DeployArtifact deploys a signed artifact to a node via SSH file drop.
func (s *Server) DeployArtifact(ctx context.Context, node *store.Node, artifact *core.Artifact) error {
	if node.IPAddress == "" {
		return fmt.Errorf("node has no IP address")
	}

	// Validate artifact is signed
	if len(artifact.Signature) == 0 {
		return fmt.Errorf("artifact is not signed")
	}

	// Serialize artifact
	artifactBytes, err := core.SerializeArtifact(artifact)
	if err != nil {
		return fmt.Errorf("failed to serialize artifact: %w", err)
	}

	// Generate filename: <epoch>_<type>.artifact
	filename := fmt.Sprintf("%d_%s.artifact", artifact.Epoch, artifact.Type.String())
	remotePath := filepath.Join(ArtifactPendingDir, filename)

	// Get SSH key path for this node
	sshKeyPath := s.getSSHKeyPathForNode(*node)
	if sshKeyPath != "" {
		s.sshClient.SetKeyPath(sshKeyPath)
	}

	// Deploy via SSH file write
	if err := s.sshClient.WriteFile(ctx, node.IPAddress, 22, "root", remotePath, artifactBytes, 0644); err != nil {
		return fmt.Errorf("failed to write artifact to node: %w", err)
	}

	fmt.Printf("[Deploy] Artifact deployed to %s (%s): %s\n", node.Name, node.IPAddress, filename)

	return nil
}

// AdminKeyInfo contains the admin public key and its algorithm.
type AdminKeyInfo struct {
	PublicKey []byte
	Algorithm core.KeyAlgorithm
}

// getAdminKeyInfo returns the admin public key bytes and algorithm.
func (s *Server) getAdminKeyInfo() (*AdminKeyInfo, error) {
	// Use lazy getter to ensure adminService is initialized
	adminSvc := s.getAdminService()
	if adminSvc != nil {
		keyStore := adminSvc.KeyStore()
		if keyStore != nil {
			primaryKey, err := keyStore.GetPrimary()
			if err == nil && primaryKey != nil {
				// Parse algorithm from database
				algorithm, err := core.ParseKeyAlgorithm(primaryKey.Algorithm)
				if err != nil {
					// Default to Ed25519 for backward compatibility
					algorithm = core.KeyAlgorithmEd25519
				}
				return &AdminKeyInfo{
					PublicKey: primaryKey.PublicKey,
					Algorithm: algorithm,
				}, nil
			}
		}
	}

	return nil, fmt.Errorf("admin public key not available")
}

// getAdminPublicKeyBytes returns the admin public key as bytes (legacy support).
// Deprecated: Use getAdminKeyInfo for algorithm-aware key retrieval.
func (s *Server) getAdminPublicKeyBytes() ([]byte, error) {
	keyInfo, err := s.getAdminKeyInfo()
	if err != nil {
		return nil, err
	}
	return keyInfo.PublicKey, nil
}

// getAdminPublicKey returns an AdminPublicKey for signature verification.
func (s *Server) getAdminPublicKey() (*core.AdminPublicKey, error) {
	keyInfo, err := s.getAdminKeyInfo()
	if err != nil {
		return nil, err
	}
	return core.NewAdminPublicKey(keyInfo.PublicKey, keyInfo.Algorithm)
}

// DeployBootstrapBundleToAllNodes creates and deploys a BootstrapBundle to all activated nodes.
// This is the main sync operation that tells all nodes about each other.
func (s *Server) DeployBootstrapBundleToAllNodes(ctx context.Context, pin string) (successful []string, failed []store.FailedNode, err error) {
	// Create the bootstrap bundle artifact
	artifact, err := s.CreateBootstrapBundle()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create bootstrap bundle: %w", err)
	}

	// Sign with YubiKey
	if err := s.SignArtifact(artifact, pin); err != nil {
		return nil, nil, fmt.Errorf("failed to sign artifact: %w", err)
	}

	// Get all target nodes (activated/connected relay and exit nodes)
	allNodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list nodes: %w", err)
	}

	var targetNodes []store.Node
	for _, node := range allNodes {
		if (node.Role == store.NodeRoleRelay || node.Role == store.NodeRoleExit) &&
			(node.Status == store.NodeStatusActivated || node.Status == store.NodeStatusConnected) &&
			node.IPAddress != "" {
			targetNodes = append(targetNodes, node)
		}
	}

	if len(targetNodes) == 0 {
		return nil, nil, fmt.Errorf("no target nodes available for deployment")
	}

	// Deploy to each node
	for _, node := range targetNodes {
		deployCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		if err := s.DeployArtifact(deployCtx, &node, artifact); err != nil {
			failed = append(failed, store.FailedNode{
				NodeID: node.ID,
				Reason: err.Error(),
			})
			// Update gossip status to unreachable
			s.nodes.UpdateGossipStatus(node.ID, "unreachable", node.GossipEpoch)
		} else {
			successful = append(successful, node.ID)
			// Update gossip status to synced
			s.nodes.UpdateGossipStatus(node.ID, "synced", int(artifact.Epoch))
		}
		cancel()
	}

	return successful, failed, nil
}
