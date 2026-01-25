package membership

import (
	"errors"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

var (
	ErrAuthorizationFailed = errors.New("authorization failed")
	ErrNodeRevokedException = errors.New("node is revoked")
)

// Authorizer handles node authorization checks
type Authorizer struct {
	adminState *controlplane.AdminState
	logger     *zap.Logger
}

// NewAuthorizer creates a new authorizer
func NewAuthorizer(adminState *controlplane.AdminState, logger *zap.Logger) *Authorizer {
	return &Authorizer{
		adminState: adminState,
		logger:     logger,
	}
}

// Authorize checks if a node is authorized
func (a *Authorizer) Authorize(nodeID crypto.NodeID) error {
	authState, err := a.adminState.IsAuthorized(nodeID)
	if err != nil {
		a.logger.Error("authorization check failed",
			zap.String("node_id", nodeID.String()),
			zap.Error(err),
		)
		return ErrAuthorizationFailed
	}

	switch authState {
	case controlplane.AuthStateAuthorized:
		a.logger.Debug("node authorized",
			zap.String("node_id", nodeID.String()),
		)
		return nil
	case controlplane.AuthStateRevoked:
		a.logger.Warn("node is revoked",
			zap.String("node_id", nodeID.String()),
		)
		return ErrNodeRevokedException
	case controlplane.AuthStateUnknown:
		a.logger.Warn("node is unknown",
			zap.String("node_id", nodeID.String()),
		)
		return ErrAuthorizationFailed
	case controlplane.AuthStateExpired:
		a.logger.Warn("node authorization expired",
			zap.String("node_id", nodeID.String()),
		)
		return ErrAuthorizationFailed
	default:
		return ErrAuthorizationFailed
	}
}

// IsRevoked checks if a node is revoked
func (a *Authorizer) IsRevoked(nodeID crypto.NodeID) bool {
	return a.adminState.IsRevoked(nodeID)
}

// GetNodeInfo retrieves node information
func (a *Authorizer) GetNodeInfo(nodeID crypto.NodeID) (*controlplane.NodeEntry, error) {
	return a.adminState.GetNode(nodeID)
}

// ValidateRole checks if a node has a specific role
func (a *Authorizer) ValidateRole(nodeID crypto.NodeID, expectedRole string) error {
	node, err := a.adminState.GetNode(nodeID)
	if err != nil {
		return err
	}

	if node.Role != expectedRole {
		return errors.New("invalid node role")
	}

	return nil
}

// GetAuthorizedNodes returns all authorized nodes
func (a *Authorizer) GetAuthorizedNodes() []*controlplane.NodeEntry {
	allNodes := a.adminState.GetAllNodes()
	authorized := make([]*controlplane.NodeEntry, 0)

	for _, node := range allNodes {
		if !a.adminState.IsRevoked(node.NodeID) {
			authorized = append(authorized, node)
		}
	}

	return authorized
}

// GetAuthorizedNodesByRole returns all authorized nodes with a specific role
func (a *Authorizer) GetAuthorizedNodesByRole(role string) []*controlplane.NodeEntry {
	allNodes := a.GetAuthorizedNodes()
	filtered := make([]*controlplane.NodeEntry, 0)

	for _, node := range allNodes {
		if node.Role == role {
			filtered = append(filtered, node)
		}
	}

	return filtered
}
