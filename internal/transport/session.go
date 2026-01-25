package transport

import (
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

var (
	ErrSessionClosed = errors.New("session closed")
	ErrInvalidMessage = errors.New("invalid message")
)

// Session represents a neighbor session
type Session struct {
	mu sync.RWMutex

	// Connection details
	conn      quic.Connection
	remoteAddr string

	// Identity
	localNodeID  crypto.NodeID
	remoteNodeID crypto.NodeID
	remoteIdentityPub ed25519.PublicKey

	// Session key (derived from QUIC session)
	sessionKey []byte

	// State
	established bool
	closeChan   chan struct{}
	closeOnce   sync.Once

	// Metadata
	role       string
	createdAt  time.Time
	lastActive time.Time

	logger *zap.Logger
}

// NewSession creates a new session
func NewSession(conn quic.Connection, localNodeID crypto.NodeID, logger *zap.Logger) *Session {
	remoteAddr := ""
	if conn != nil {
		remoteAddr = conn.RemoteAddr().String()
	}

	return &Session{
		conn:        conn,
		remoteAddr:  remoteAddr,
		localNodeID: localNodeID,
		established: false,
		closeChan:   make(chan struct{}),
		createdAt:   time.Now(),
		lastActive:  time.Now(),
		logger:      logger,
	}
}

// SetRemoteIdentity sets the remote node's identity after handshake
func (s *Session) SetRemoteIdentity(nodeID crypto.NodeID, identityPub ed25519.PublicKey, role string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.remoteNodeID = nodeID
	s.remoteIdentityPub = identityPub
	s.role = role
}

// SetSessionKey sets the derived session key
func (s *Session) SetSessionKey(key []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sessionKey = make([]byte, len(key))
	copy(s.sessionKey, key)
}

// MarkEstablished marks the session as established
func (s *Session) MarkEstablished() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.established = true
}

// IsEstablished returns whether the session is established
func (s *Session) IsEstablished() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.established
}

// GetRemoteNodeID returns the remote node ID
func (s *Session) GetRemoteNodeID() crypto.NodeID {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.remoteNodeID
}

// GetRemoteIdentityPub returns the remote identity public key
func (s *Session) GetRemoteIdentityPub() ed25519.PublicKey {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pub := make(ed25519.PublicKey, len(s.remoteIdentityPub))
	copy(pub, s.remoteIdentityPub)
	return pub
}

// GetRemoteAddr returns the remote address
func (s *Session) GetRemoteAddr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.remoteAddr
}

// GetRole returns the remote node's role
func (s *Session) GetRole() string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.role
}

// GetSessionKey returns a copy of the session key
func (s *Session) GetSessionKey() []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.sessionKey == nil {
		return nil
	}

	key := make([]byte, len(s.sessionKey))
	copy(key, s.sessionKey)
	return key
}

// OpenStream opens a new stream on the connection
func (s *Session) OpenStream() (quic.Stream, error) {
	s.mu.RLock()
	if !s.established {
		s.mu.RUnlock()
		return nil, errors.New("session not established")
	}
	s.mu.RUnlock()

	stream, err := s.conn.OpenStreamSync(s.conn.Context())
	if err != nil {
		return nil, err
	}

	s.updateLastActive()
	return stream, nil
}

// AcceptStream accepts a new stream from the connection
func (s *Session) AcceptStream() (quic.Stream, error) {
	stream, err := s.conn.AcceptStream(s.conn.Context())
	if err != nil {
		return nil, err
	}

	s.updateLastActive()
	return stream, nil
}

// SendMessage sends a message over a new stream
func (s *Session) SendMessage(msg []byte) error {
	stream, err := s.OpenStream()
	if err != nil {
		return err
	}
	defer stream.Close()

	// Write message length (4 bytes) followed by message
	length := uint32(len(msg))
	if err := binary.Write(stream, binary.BigEndian, length); err != nil {
		return err
	}

	if _, err := stream.Write(msg); err != nil {
		return err
	}

	return nil
}

// ReceiveMessage receives a message from a stream
func (s *Session) ReceiveMessage(stream quic.Stream) ([]byte, error) {
	// Read message length (4 bytes)
	var length uint32
	if err := binary.Read(stream, binary.BigEndian, &length); err != nil {
		return nil, err
	}

	// Sanity check on message length (max 10MB)
	if length > 10*1024*1024 {
		return nil, ErrInvalidMessage
	}

	// Read message
	msg := make([]byte, length)
	if _, err := io.ReadFull(stream, msg); err != nil {
		return nil, err
	}

	s.updateLastActive()
	return msg, nil
}

// Close closes the session
func (s *Session) Close() error {
	var err error
	s.closeOnce.Do(func() {
		close(s.closeChan)
		if s.conn != nil {
			err = s.conn.CloseWithError(0, "session closed")
		}
	})
	return err
}

// IsClosed returns whether the session is closed
func (s *Session) IsClosed() bool {
	select {
	case <-s.closeChan:
		return true
	default:
		return false
	}
}

// CloseChan returns a channel that's closed when the session is closed
func (s *Session) CloseChan() <-chan struct{} {
	return s.closeChan
}

// GetCreatedAt returns the session creation time
func (s *Session) GetCreatedAt() time.Time {
	return s.createdAt
}

// GetLastActive returns the last activity time
func (s *Session) GetLastActive() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.lastActive
}

// updateLastActive updates the last activity timestamp
func (s *Session) updateLastActive() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.lastActive = time.Now()
}

// GetConnection returns the underlying QUIC connection
func (s *Session) GetConnection() quic.Connection {
	return s.conn
}
