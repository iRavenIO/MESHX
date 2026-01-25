package membership

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"go.uber.org/zap"
	"golang.org/x/crypto/hkdf"
	"crypto/sha256"
	"io"
)

var (
	ErrHandshakeFailed      = errors.New("handshake failed")
	ErrInvalidHello         = errors.New("invalid hello message")
	ErrNodeNotAuthorized    = errors.New("node not authorized")
	ErrNodeRevoked          = errors.New("node revoked")
	ErrInvalidSignature     = errors.New("invalid signature")
	ErrNodeIDMismatch       = errors.New("node ID does not match identity")
	ErrInvalidProtocol      = errors.New("invalid protocol version")
)

const (
	CurrentProtocolVersion = 1
	HandshakeTimeout       = 10 * time.Second
)

// Hello represents the handshake hello message
type Hello struct {
	Proto            uint32                `json:"proto"`
	NodeID           crypto.NodeID         `json:"node_id"`
	IdentityPub      ed25519.PublicKey     `json:"identity_pub"`
	Role             string                `json:"role"`
	SupportedVersions []uint32             `json:"supported_versions"`
	Nonce            []byte                `json:"nonce"`
	Timestamp        time.Time             `json:"timestamp"`
	Signature        []byte                `json:"signature"`
}

// HandshakeManager manages handshake operations
type HandshakeManager struct {
	localKey    *crypto.IdentityKey
	adminState  *controlplane.AdminState
	logger      *zap.Logger
}

// NewHandshakeManager creates a new handshake manager
func NewHandshakeManager(localKey *crypto.IdentityKey, adminState *controlplane.AdminState, logger *zap.Logger) *HandshakeManager {
	return &HandshakeManager{
		localKey:   localKey,
		adminState: adminState,
		logger:     logger,
	}
}

// PerformHandshake performs a handshake on a QUIC connection
func (hm *HandshakeManager) PerformHandshake(conn quic.Connection, isInitiator bool) (*transport.Session, error) {
	session := transport.NewSession(conn, hm.localKey.NodeID(), hm.logger)

	// Set handshake timeout
	ctx := conn.Context()
	deadline := time.Now().Add(HandshakeTimeout)

	if isInitiator {
		// Initiator: send hello first, then receive
		if err := hm.sendHello(conn, deadline); err != nil {
			return nil, err
		}

		peerHello, err := hm.receiveHello(conn, deadline)
		if err != nil {
			return nil, err
		}

		if err := hm.verifyHello(peerHello); err != nil {
			return nil, err
		}

		session.SetRemoteIdentity(peerHello.NodeID, peerHello.IdentityPub, peerHello.Role)
	} else {
		// Responder: receive hello first, then send
		peerHello, err := hm.receiveHello(conn, deadline)
		if err != nil {
			return nil, err
		}

		if err := hm.verifyHello(peerHello); err != nil {
			return nil, err
		}

		session.SetRemoteIdentity(peerHello.NodeID, peerHello.IdentityPub, peerHello.Role)

		if err := hm.sendHello(conn, deadline); err != nil {
			return nil, err
		}
	}

	// Derive session key from QUIC connection
	sessionKey, err := hm.deriveSessionKey(conn, session.GetRemoteNodeID())
	if err != nil {
		return nil, err
	}
	session.SetSessionKey(sessionKey)

	session.MarkEstablished()

	hm.logger.Info("handshake completed",
		zap.String("remote_node_id", session.GetRemoteNodeID().String()),
		zap.String("remote_role", session.GetRole()),
		zap.String("remote_addr", session.GetRemoteAddr()),
	)

	return session, ctx.Err()
}

// sendHello sends a hello message
func (hm *HandshakeManager) sendHello(conn quic.Connection, deadline time.Time) error {
	stream, err := conn.OpenStreamSync(conn.Context())
	if err != nil {
		return err
	}
	defer stream.Close()

	// Set write deadline
	stream.SetWriteDeadline(deadline)

	// Generate nonce
	nonce, err := crypto.GenerateNonce(32)
	if err != nil {
		return err
	}

	hello := &Hello{
		Proto:            CurrentProtocolVersion,
		NodeID:           hm.localKey.NodeID(),
		IdentityPub:      hm.localKey.PublicKey,
		Role:             "relay", // TODO: get from config
		SupportedVersions: []uint32{CurrentProtocolVersion},
		Nonce:            nonce,
		Timestamp:        time.Now(),
	}

	// Sign the hello message
	if err := hm.signHello(hello); err != nil {
		return err
	}

	// Serialize and send
	data, err := json.Marshal(hello)
	if err != nil {
		return err
	}

	sess := transport.NewSession(conn, hm.localKey.NodeID(), hm.logger)
	if err := sess.SendMessage(data); err != nil {
		return err
	}

	return nil
}

// receiveHello receives a hello message
func (hm *HandshakeManager) receiveHello(conn quic.Connection, deadline time.Time) (*Hello, error) {
	stream, err := conn.AcceptStream(conn.Context())
	if err != nil {
		return nil, err
	}
	defer stream.Close()

	// Set read deadline
	stream.SetReadDeadline(deadline)

	sess := transport.NewSession(conn, hm.localKey.NodeID(), hm.logger)
	data, err := sess.ReceiveMessage(stream)
	if err != nil {
		return nil, err
	}

	var hello Hello
	if err := json.Unmarshal(data, &hello); err != nil {
		return nil, ErrInvalidHello
	}

	return &hello, nil
}

// signHello signs a hello message
func (hm *HandshakeManager) signHello(hello *Hello) error {
	// Canonical encoding for signing
	canonical, err := encodeHelloForSigning(hello)
	if err != nil {
		return err
	}

	signature, err := crypto.SignWithIdentity(hm.localKey, canonical)
	if err != nil {
		return err
	}

	hello.Signature = signature
	return nil
}

// verifyHello verifies a hello message
func (hm *HandshakeManager) verifyHello(hello *Hello) error {
	// Verify protocol version
	if hello.Proto != CurrentProtocolVersion {
		return ErrInvalidProtocol
	}

	// Verify NodeID matches IdentityPub
	derivedNodeID := crypto.DeriveNodeID(hello.IdentityPub)
	if derivedNodeID != hello.NodeID {
		return ErrNodeIDMismatch
	}

	// Verify signature
	canonical, err := encodeHelloForSigning(hello)
	if err != nil {
		return err
	}

	if !crypto.Verify(hello.IdentityPub, canonical, hello.Signature) {
		return ErrInvalidSignature
	}

	// Check authorization with admin state
	authState, err := hm.adminState.IsAuthorized(hello.NodeID)
	if err != nil {
		return err
	}

	switch authState {
	case controlplane.AuthStateRevoked:
		return ErrNodeRevoked
	case controlplane.AuthStateUnknown:
		return ErrNodeNotAuthorized
	case controlplane.AuthStateAuthorized:
		// OK
	default:
		return ErrNodeNotAuthorized
	}

	// Verify timestamp is recent (within 5 minutes)
	if time.Since(hello.Timestamp) > 5*time.Minute {
		return errors.New("hello timestamp too old")
	}
	if hello.Timestamp.After(time.Now().Add(1 * time.Minute)) {
		return errors.New("hello timestamp in the future")
	}

	return nil
}

// encodeHelloForSigning creates canonical encoding for signing
func encodeHelloForSigning(hello *Hello) ([]byte, error) {
	// Create a copy without signature
	helloForSigning := &Hello{
		Proto:            hello.Proto,
		NodeID:           hello.NodeID,
		IdentityPub:      hello.IdentityPub,
		Role:             hello.Role,
		SupportedVersions: hello.SupportedVersions,
		Nonce:            hello.Nonce,
		Timestamp:        hello.Timestamp,
	}

	return json.Marshal(helloForSigning)
}

// deriveSessionKey derives a session key from the QUIC connection
func (hm *HandshakeManager) deriveSessionKey(conn quic.Connection, peerNodeID crypto.NodeID) ([]byte, error) {
	// Use HKDF to derive session key
	// In a real implementation, we would use QUIC's key exporter
	// For now, use a simple derivation based on node IDs

	localNodeID := hm.localKey.NodeID()

	// Combine node IDs in a deterministic order
	var combined []byte
	if bytesLess(localNodeID[:], peerNodeID[:]) {
		combined = append(localNodeID[:], peerNodeID[:]...)
	} else {
		combined = append(peerNodeID[:], localNodeID[:]...)
	}

	// Derive key using HKDF
	hash := sha256.New
	hkdf := hkdf.New(hash, combined, []byte("meshx-session-key"), []byte("overlay-session"))

	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf, key); err != nil {
		return nil, err
	}

	return key, nil
}

// bytesLess compares two byte slices lexicographically
func bytesLess(a, b []byte) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] < b[i] {
			return true
		}
		if a[i] > b[i] {
			return false
		}
	}
	return len(a) < len(b)
}
