package node

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func generateTestSessionKey(t *testing.T) [32]byte {
	var key [32]byte
	_, err := rand.Read(key[:])
	require.NoError(t, err)
	return key
}

func TestNewSessionGuard(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, nil)

	require.NotNil(t, guard)
	assert.Equal(t, cache, guard.identityCache)
	assert.Equal(t, 0, guard.ActiveSessionCount())
}

func TestSessionGuard_AdmitSession_Success(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Add verified identity to cache
	nodeID := generateTestNodeID(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		Region:       "US",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	// Admit session
	sessionKey := generateTestSessionKey(t)
	session, err := guard.AdmitSession(nodeID, sessionKey)
	require.NoError(t, err)
	require.NotNil(t, session)

	assert.Equal(t, nodeID, session.PeerID)
	assert.Equal(t, pub, session.PublicKey)
	assert.Equal(t, []string{"client"}, session.AllowedRoles)
	assert.Equal(t, "desktop", session.Platform)
	assert.Equal(t, sessionKey, session.SessionKey)
	assert.Equal(t, uint64(0), session.SendCounter)
	assert.Equal(t, uint64(0), session.RecvCounter)

	assert.Equal(t, 1, guard.ActiveSessionCount())
}

func TestSessionGuard_AdmitSession_NoIdentity(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Try to admit session without verified identity
	nodeID := generateTestNodeID(t)
	sessionKey := generateTestSessionKey(t)
	session, err := guard.AdmitSession(nodeID, sessionKey)

	assert.Error(t, err)
	assert.Nil(t, session)
	assert.Contains(t, err.Error(), "no verified identity")
	assert.Equal(t, 0, guard.ActiveSessionCount())
}

func TestSessionGuard_AdmitSession_ExpiredCertificate(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Add identity with expired certificate
	nodeID := generateTestNodeID(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(-1 * time.Hour), // Already expired
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	// Try to admit session
	sessionKey := generateTestSessionKey(t)
	session, err := guard.AdmitSession(nodeID, sessionKey)

	assert.Error(t, err)
	assert.Nil(t, session)
	// Cache automatically evicts expired certificates on Get(), so we get "no verified identity"
	// This is correct behavior - expired cert is treated as no identity
	assert.Contains(t, err.Error(), "no verified identity")
	assert.Equal(t, 0, guard.ActiveSessionCount())
}

func TestSessionGuard_CheckSession_ValidSession(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup verified identity and session
	nodeID := generateTestNodeID(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	_, err = guard.AdmitSession(nodeID, sessionKey)
	require.NoError(t, err)

	// Check session
	decision := guard.CheckSession(nodeID)
	assert.Equal(t, AdmitSession, decision)
}

func TestSessionGuard_CheckSession_NoSession(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	nodeID := generateTestNodeID(t)
	decision := guard.CheckSession(nodeID)
	assert.Equal(t, DenyNotInAllowedSet, decision)
}

func TestSessionGuard_CheckSession_ExpiredCertificate(t *testing.T) {
	cache := NewPeerIdentityCache(100, 10*time.Millisecond) // Short TTL
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup identity with short-lived certificate
	nodeID := generateTestNodeID(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(50 * time.Millisecond),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	_, err = guard.AdmitSession(nodeID, sessionKey)
	require.NoError(t, err)

	// Wait for certificate to expire
	time.Sleep(100 * time.Millisecond)

	// Check session (should be denied)
	decision := guard.CheckSession(nodeID)
	assert.Equal(t, DenyCertExpired, decision)
}

func TestSessionGuard_CheckSession_CacheEvicted(t *testing.T) {
	cache := NewPeerIdentityCache(100, 50*time.Millisecond) // Short TTL
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup identity
	nodeID := generateTestNodeID(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	_, err = guard.AdmitSession(nodeID, sessionKey)
	require.NoError(t, err)

	// Wait for cache TTL expiry
	time.Sleep(100 * time.Millisecond)

	// Check session (should be denied due to cache eviction)
	decision := guard.CheckSession(nodeID)
	assert.Equal(t, DenyCacheEvicted, decision)
}

func TestSessionGuard_GetSession(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup session
	nodeID := generateTestNodeID(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	admittedSession, err := guard.AdmitSession(nodeID, sessionKey)
	require.NoError(t, err)

	// Get session
	session := guard.GetSession(nodeID)
	require.NotNil(t, session)
	assert.Equal(t, admittedSession.PeerID, session.PeerID)
	assert.Equal(t, admittedSession.SessionKey, session.SessionKey)
}

func TestSessionGuard_GetSession_Invalid(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	nodeID := generateTestNodeID(t)
	session := guard.GetSession(nodeID)
	assert.Nil(t, session)
}

func TestSessionGuard_TerminateSession(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup session
	nodeID := generateTestNodeID(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	_, err = guard.AdmitSession(nodeID, sessionKey)
	require.NoError(t, err)
	assert.Equal(t, 1, guard.ActiveSessionCount())

	// Terminate session
	guard.TerminateSession(nodeID, "test_termination")
	assert.Equal(t, 0, guard.ActiveSessionCount())

	// Check session is no longer valid
	decision := guard.CheckSession(nodeID)
	assert.Equal(t, DenyNotInAllowedSet, decision)
}

func TestSessionGuard_UpdateActivity(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup session
	nodeID := generateTestNodeID(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	session, err := guard.AdmitSession(nodeID, sessionKey)
	require.NoError(t, err)

	initialActivity := session.LastActivity
	time.Sleep(10 * time.Millisecond)

	// Update activity
	guard.UpdateActivity(nodeID)

	// Get session and verify activity updated
	updatedSession := guard.GetSession(nodeID)
	require.NotNil(t, updatedSession)
	assert.True(t, updatedSession.LastActivity.After(initialActivity))
}

func TestSessionGuard_EvictExpiredSessions(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup multiple sessions
	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)
	nodeID3 := generateTestNodeID(t)

	pub1, _, _ := ed25519.GenerateKey(rand.Reader)
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)
	pub3, _, _ := ed25519.GenerateKey(rand.Reader)

	// Identity 1: valid
	identity1 := &VerifiedPeerIdentity{
		NodeID:       nodeID1,
		PublicKey:    pub1,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity1)

	// Identity 2: expires soon
	identity2 := &VerifiedPeerIdentity{
		NodeID:       nodeID2,
		PublicKey:    pub2,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(50 * time.Millisecond),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity2)

	// Identity 3: valid
	identity3 := &VerifiedPeerIdentity{
		NodeID:       nodeID3,
		PublicKey:    pub3,
		AllowedRoles: []string{"relay"},
		Platform:     "server",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity3)

	// Admit all sessions
	sessionKey1 := generateTestSessionKey(t)
	sessionKey2 := generateTestSessionKey(t)
	sessionKey3 := generateTestSessionKey(t)

	guard.AdmitSession(nodeID1, sessionKey1)
	guard.AdmitSession(nodeID2, sessionKey2)
	guard.AdmitSession(nodeID3, sessionKey3)

	assert.Equal(t, 3, guard.ActiveSessionCount())

	// Wait for identity2 certificate to expire
	time.Sleep(100 * time.Millisecond)

	// Evict expired sessions
	evicted := guard.EvictExpiredSessions()
	assert.Equal(t, 1, evicted)
	assert.Equal(t, 2, guard.ActiveSessionCount())

	// Verify identity2 session is gone
	assert.Nil(t, guard.GetSession(nodeID2))
	assert.NotNil(t, guard.GetSession(nodeID1))
	assert.NotNil(t, guard.GetSession(nodeID3))
}

func TestSessionGuard_GetActivePeers(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup multiple sessions
	nodeID1 := generateTestNodeID(t)
	nodeID2 := generateTestNodeID(t)

	pub1, _, _ := ed25519.GenerateKey(rand.Reader)
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)

	identity1 := &VerifiedPeerIdentity{
		NodeID:       nodeID1,
		PublicKey:    pub1,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity1)

	identity2 := &VerifiedPeerIdentity{
		NodeID:       nodeID2,
		PublicKey:    pub2,
		AllowedRoles: []string{"relay"},
		Platform:     "server",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity2)

	sessionKey1 := generateTestSessionKey(t)
	sessionKey2 := generateTestSessionKey(t)

	guard.AdmitSession(nodeID1, sessionKey1)
	guard.AdmitSession(nodeID2, sessionKey2)

	// Get active peers
	peers := guard.GetActivePeers()
	assert.Len(t, peers, 2)
	assert.Contains(t, peers, nodeID1)
	assert.Contains(t, peers, nodeID2)
}

func TestSessionGuard_IncrementSendCounter(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup session
	nodeID := generateTestNodeID(t)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	guard.AdmitSession(nodeID, sessionKey)

	// Increment counter multiple times
	counter1, err := guard.IncrementSendCounter(nodeID)
	require.NoError(t, err)
	assert.Equal(t, uint64(1), counter1)

	counter2, err := guard.IncrementSendCounter(nodeID)
	require.NoError(t, err)
	assert.Equal(t, uint64(2), counter2)

	counter3, err := guard.IncrementSendCounter(nodeID)
	require.NoError(t, err)
	assert.Equal(t, uint64(3), counter3)
}

func TestSessionGuard_IncrementSendCounter_NoSession(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	nodeID := generateTestNodeID(t)
	counter, err := guard.IncrementSendCounter(nodeID)
	assert.Error(t, err)
	assert.Equal(t, uint64(0), counter)
	assert.Contains(t, err.Error(), "no active session")
}

func TestSessionGuard_CheckRecvCounter_ValidSequence(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup session
	nodeID := generateTestNodeID(t)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	guard.AdmitSession(nodeID, sessionKey)

	// Check increasing counters (should succeed)
	err := guard.CheckRecvCounter(nodeID, 1)
	assert.NoError(t, err)

	err = guard.CheckRecvCounter(nodeID, 2)
	assert.NoError(t, err)

	err = guard.CheckRecvCounter(nodeID, 3)
	assert.NoError(t, err)
}

func TestSessionGuard_CheckRecvCounter_ReplayDetection(t *testing.T) {
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Setup session
	nodeID := generateTestNodeID(t)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)

	identity := &VerifiedPeerIdentity{
		NodeID:       nodeID,
		PublicKey:    pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   time.Now().Add(24 * time.Hour),
		VerifiedAt:   time.Now(),
	}
	cache.Add(identity)

	sessionKey := generateTestSessionKey(t)
	guard.AdmitSession(nodeID, sessionKey)

	// Accept counter 5
	err := guard.CheckRecvCounter(nodeID, 5)
	assert.NoError(t, err)

	// Try to replay counter 5 (should fail)
	err = guard.CheckRecvCounter(nodeID, 5)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "replay attack")

	// Try counter 3 (older, should fail)
	err = guard.CheckRecvCounter(nodeID, 3)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "replay attack")

	// Accept counter 6 (newer, should succeed)
	err = guard.CheckRecvCounter(nodeID, 6)
	assert.NoError(t, err)
}

func TestSessionAdmissionDecision_String(t *testing.T) {
	assert.Equal(t, "ADMIT", AdmitSession.String())
	assert.Equal(t, "DENY_NO_IDENTITY", DenyNoIdentity.String())
	assert.Equal(t, "DENY_CERT_EXPIRED", DenyCertExpired.String())
	assert.Equal(t, "DENY_CACHE_EVICTED", DenyCacheEvicted.String())
	assert.Equal(t, "DENY_NOT_IN_ALLOWED_SET", DenyNotInAllowedSet.String())
}
