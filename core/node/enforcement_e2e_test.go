package node

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// TestE2E_ValidPeerFullFlow tests the complete flow: handshake → session → gossip → control-plane.
func TestE2E_ValidPeerFullFlow(t *testing.T) {
	// Setup: Create admin keypair
	adminPubRaw, adminPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	adminPub, err := adminkey.NewAdminPublicKey(adminPubRaw, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)

	// Setup: Create two node keypairs
	node1Pub, node1Priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	node2Pub, node2Priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	// Setup: Create certificates for both nodes
	now := time.Now()
	cert1 := controlplane.NewMembershipCertificate(
		"node-1",
		node1Pub,
		[]string{"client"},
		"desktop",
		now,
		now.Add(24*time.Hour),
	)
	err = controlplane.SignCertificate(cert1, adminPriv)
	require.NoError(t, err)

	cert2 := controlplane.NewMembershipCertificate(
		"node-2",
		node2Pub,
		[]string{"relay"},
		"server",
		now,
		now.Add(24*time.Hour),
	)
	err = controlplane.SignCertificate(cert2, adminPriv)
	require.NoError(t, err)

	// Setup: Create identity caches and session guards
	cache1 := NewPeerIdentityCache(100, 1*time.Hour)

	guard1 := NewSessionGuard(cache1, zap.NewNop())

	// Step 1: Simulate handshake - node1 verifies node2
	var node1ID, node2ID gossip.NodeID
	copy(node1ID[:], node1Pub[:])
	copy(node2ID[:], node2Pub[:])

	// Node 1 receives handshake from node 2
	handshake2, err := gossip.NewHandshakeIdentity(node2ID, node2Priv, node2Pub, cert2)
	require.NoError(t, err)

	err = gossip.VerifyPeerIdentity(handshake2, adminPub, now, 300)
	require.NoError(t, err)

	// Node 1 caches node 2's identity
	identity2 := &VerifiedPeerIdentity{
		NodeID:       node2ID,
		PublicKey:    node2Pub,
		AllowedRoles: []string{"relay"},
		Platform:     "server",
		CertExpiry:   cert2.ExpiresAt,
		VerifiedAt:   now,
	}
	cache1.Add(identity2)

	// Node 1 derives session key for node 2
	sessionKey, err := DeriveSessionKey(node1Priv, node2Pub)
	require.NoError(t, err)

	// Node 1 admits session for node 2
	session, err := guard1.AdmitSession(node2ID, sessionKey)
	require.NoError(t, err)
	require.NotNil(t, session)
	assert.Equal(t, node2ID, session.PeerID)

	// Step 2: Simulate gossip message exchange
	gossipGuard := NewGossipEnforcementGuard(guard1, zap.NewNop())

	// Node 1 checks if it can accept gossip from node 2
	err = gossipGuard.CheckGossipMessage(node2ID)
	assert.NoError(t, err, "Valid peer should be able to send gossip")

	// Node 1 sends encrypted gossip to node 2
	plaintext := []byte("Test gossip message")
	encrypted, err := gossipGuard.EncryptGossipMessage(node2ID, plaintext)
	require.NoError(t, err)
	assert.NotEqual(t, plaintext, encrypted, "Message should be encrypted")

	// Step 3: Simulate control-plane message
	cpGuard := NewControlPlaneEnforcementGuard(guard1, zap.NewNop())

	err = cpGuard.CheckAdminMessage(node2ID)
	assert.NoError(t, err, "Valid peer should be able to send admin messages")

	// Step 4: Simulate profile/hint exchange
	hintGuard := NewProfileHintEnforcementGuard(guard1, zap.NewNop())

	err = hintGuard.CheckProfileHint(node2ID)
	assert.NoError(t, err, "Valid peer should be able to exchange hints")

	// Success: Full flow worked
}

// TestE2E_PeerWithoutCertificate tests that peers without certificates cannot join.
func TestE2E_PeerWithoutCertificate(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	// Create node 1 with certificate
	node1Pub, node1Priv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Now()
	cert1 := controlplane.NewMembershipCertificate(
		"node-1",
		node1Pub,
		[]string{"client"},
		"desktop",
		now,
		now.Add(24*time.Hour),
	)
	err := controlplane.SignCertificate(cert1, adminPriv)
	require.NoError(t, err)

	// Create node 2 WITHOUT certificate (unauthorized)
	node2Pub, _, _ := ed25519.GenerateKey(rand.Reader)
	var node2ID gossip.NodeID
	copy(node2ID[:], node2Pub[:])

	// Setup enforcement
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Node 2 attempts to establish session without certificate
	// (identity not in cache)
	sessionKey, _ := DeriveSessionKey(node1Priv, node2Pub)
	session, err := guard.AdmitSession(node2ID, sessionKey)

	// Session admission should fail
	assert.Error(t, err)
	assert.Nil(t, session)
	assert.Contains(t, err.Error(), "no verified identity")

	// Gossip should be rejected
	gossipGuard := NewGossipEnforcementGuard(guard, zap.NewNop())
	err = gossipGuard.CheckGossipMessage(node2ID)
	assert.Error(t, err)

	_ = adminPub // Avoid unused variable
}

// TestE2E_PeerWithExpiredCert tests that peers with expired certificates are dropped.
func TestE2E_PeerWithExpiredCert(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	// Create peer with SHORT-lived certificate
	peerPub, peerPriv, _ := ed25519.GenerateKey(rand.Reader)
	var peerID gossip.NodeID
	copy(peerID[:], peerPub[:])

	now := time.Now()
	cert := controlplane.NewMembershipCertificate(
		"peer-1",
		peerPub,
		[]string{"client"},
		"desktop",
		now,
		now.Add(100*time.Millisecond), // Expires in 100ms
	)
	err := controlplane.SignCertificate(cert, adminPriv)
	require.NoError(t, err)

	// Setup enforcement
	cache := NewPeerIdentityCache(100, 50*time.Millisecond) // Short TTL
	guard := NewSessionGuard(cache, zap.NewNop())

	// Add identity and admit session
	identity := &VerifiedPeerIdentity{
		NodeID:       peerID,
		PublicKey:    peerPub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   cert.ExpiresAt,
		VerifiedAt:   now,
	}
	cache.Add(identity)

	sessionKey, _ := DeriveSessionKey(peerPriv, adminPub)
	session, err := guard.AdmitSession(peerID, sessionKey)
	require.NoError(t, err)
	require.NotNil(t, session)

	// Initially, session is valid
	decision := guard.CheckSession(peerID)
	assert.Equal(t, AdmitSession, decision)

	// Wait for certificate to expire
	time.Sleep(150 * time.Millisecond)

	// Session should now be invalid (cert expired)
	decision = guard.CheckSession(peerID)
	assert.NotEqual(t, AdmitSession, decision)

	// Evict expired sessions
	evicted := guard.EvictExpiredSessions()
	assert.Equal(t, 1, evicted)

	// Session should be gone
	s := guard.GetSession(peerID)
	assert.Nil(t, s)
}

// TestE2E_PeerRemovedFromCache tests that cache eviction terminates sessions.
func TestE2E_PeerRemovedFromCache(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	peerPub, peerPriv, _ := ed25519.GenerateKey(rand.Reader)
	var peerID gossip.NodeID
	copy(peerID[:], peerPub[:])

	now := time.Now()
	cert := controlplane.NewMembershipCertificate(
		"peer-1",
		peerPub,
		[]string{"client"},
		"desktop",
		now,
		now.Add(24*time.Hour),
	)
	err := controlplane.SignCertificate(cert, adminPriv)
	require.NoError(t, err)

	// Setup with SHORT cache TTL
	cache := NewPeerIdentityCache(100, 50*time.Millisecond)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Add identity and admit session
	identity := &VerifiedPeerIdentity{
		NodeID:       peerID,
		PublicKey:    peerPub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   cert.ExpiresAt,
		VerifiedAt:   now,
	}
	cache.Add(identity)

	sessionKey, _ := DeriveSessionKey(peerPriv, adminPub)
	session, err := guard.AdmitSession(peerID, sessionKey)
	require.NoError(t, err)
	require.NotNil(t, session)

	// Initially valid
	decision := guard.CheckSession(peerID)
	assert.Equal(t, AdmitSession, decision)

	// Wait for cache TTL to expire
	time.Sleep(100 * time.Millisecond)

	// Identity should be evicted from cache
	cachedIdentity := cache.Get(peerID)
	assert.Nil(t, cachedIdentity, "Identity should be evicted from cache")

	// Session should now be invalid (cache evicted)
	decision = guard.CheckSession(peerID)
	assert.Equal(t, DenyCacheEvicted, decision)
}

// TestE2E_MixedPeers tests isolation between valid and invalid peers.
func TestE2E_MixedPeers(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	// Create 3 peers: 2 valid, 1 invalid
	peer1Pub, peer1Priv, _ := ed25519.GenerateKey(rand.Reader)
	peer2Pub, peer2Priv, _ := ed25519.GenerateKey(rand.Reader)
	peer3Pub, _, _ := ed25519.GenerateKey(rand.Reader) // No cert

	var peer1ID, peer2ID, peer3ID gossip.NodeID
	copy(peer1ID[:], peer1Pub[:])
	copy(peer2ID[:], peer2Pub[:])
	copy(peer3ID[:], peer3Pub[:])

	now := time.Now()

	// Create certs for peer1 and peer2
	cert1 := controlplane.NewMembershipCertificate("peer-1", peer1Pub, []string{"client"}, "desktop", now, now.Add(24*time.Hour))
	controlplane.SignCertificate(cert1, adminPriv)

	cert2 := controlplane.NewMembershipCertificate("peer-2", peer2Pub, []string{"relay"}, "server", now, now.Add(24*time.Hour))
	controlplane.SignCertificate(cert2, adminPriv)

	// Setup enforcement
	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	// Add identities for peer1 and peer2 (NOT peer3)
	cache.Add(&VerifiedPeerIdentity{
		NodeID:       peer1ID,
		PublicKey:    peer1Pub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   cert1.ExpiresAt,
		VerifiedAt:   now,
	})

	cache.Add(&VerifiedPeerIdentity{
		NodeID:       peer2ID,
		PublicKey:    peer2Pub,
		AllowedRoles: []string{"relay"},
		Platform:     "server",
		CertExpiry:   cert2.ExpiresAt,
		VerifiedAt:   now,
	})

	// Admit sessions for peer1 and peer2
	key1, _ := DeriveSessionKey(peer1Priv, adminPub)
	key2, _ := DeriveSessionKey(peer2Priv, adminPub)

	_, err := guard.AdmitSession(peer1ID, key1)
	assert.NoError(t, err)

	_, err = guard.AdmitSession(peer2ID, key2)
	assert.NoError(t, err)

	// Peer1 and peer2 should have valid sessions
	assert.Equal(t, AdmitSession, guard.CheckSession(peer1ID))
	assert.Equal(t, AdmitSession, guard.CheckSession(peer2ID))

	// Peer3 should NOT have session
	assert.Equal(t, DenyNotInAllowedSet, guard.CheckSession(peer3ID))

	// Active session count should be 2
	assert.Equal(t, 2, guard.ActiveSessionCount())

	// Active peers should be peer1 and peer2
	peers := guard.GetActivePeers()
	assert.Len(t, peers, 2)
}

// TestE2E_ReplayAttackAcrossSessions tests that replay is detected.
func TestE2E_ReplayAttackAcrossSessions(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	peerPub, peerPriv, _ := ed25519.GenerateKey(rand.Reader)
	var peerID gossip.NodeID
	copy(peerID[:], peerPub[:])

	now := time.Now()
	cert := controlplane.NewMembershipCertificate("peer-1", peerPub, []string{"client"}, "desktop", now, now.Add(24*time.Hour))
	controlplane.SignCertificate(cert, adminPriv)

	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	cache.Add(&VerifiedPeerIdentity{
		NodeID:       peerID,
		PublicKey:    peerPub,
		AllowedRoles: []string{"client"},
		Platform:     "desktop",
		CertExpiry:   cert.ExpiresAt,
		VerifiedAt:   now,
	})

	sessionKey, _ := DeriveSessionKey(peerPriv, adminPub)
	guard.AdmitSession(peerID, sessionKey)

	// Send message with counter 5
	err := guard.CheckRecvCounter(peerID, 5)
	assert.NoError(t, err)

	// Try to replay counter 5 (should fail)
	err = guard.CheckRecvCounter(peerID, 5)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "replay attack")

	// Try older counter 3 (should fail)
	err = guard.CheckRecvCounter(peerID, 3)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "replay attack")

	// Send new counter 6 (should succeed)
	err = guard.CheckRecvCounter(peerID, 6)
	assert.NoError(t, err)
}

// TestE2E_GossipEncryptionRoundtrip tests encrypted gossip message flow.
func TestE2E_GossipEncryptionRoundtrip(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	peer1Pub, peer1Priv, _ := ed25519.GenerateKey(rand.Reader)
	peer2Pub, peer2Priv, _ := ed25519.GenerateKey(rand.Reader)

	var peer1ID, peer2ID gossip.NodeID
	copy(peer1ID[:], peer1Pub[:])
	copy(peer2ID[:], peer2Pub[:])

	now := time.Now()
	cert1 := controlplane.NewMembershipCertificate("peer-1", peer1Pub, []string{"client"}, "desktop", now, now.Add(24*time.Hour))
	cert2 := controlplane.NewMembershipCertificate("peer-2", peer2Pub, []string{"relay"}, "server", now, now.Add(24*time.Hour))
	controlplane.SignCertificate(cert1, adminPriv)
	controlplane.SignCertificate(cert2, adminPriv)

	// Setup two guards (one for each peer)
	cache1 := NewPeerIdentityCache(100, 1*time.Hour)
	cache2 := NewPeerIdentityCache(100, 1*time.Hour)
	guard1 := NewSessionGuard(cache1, zap.NewNop())
	guard2 := NewSessionGuard(cache2, zap.NewNop())

	// Peer1 admits peer2
	cache1.Add(&VerifiedPeerIdentity{
		NodeID: peer2ID, PublicKey: peer2Pub, AllowedRoles: []string{"relay"},
		Platform: "server", CertExpiry: cert2.ExpiresAt, VerifiedAt: now,
	})
	key12, _ := DeriveSessionKey(peer1Priv, peer2Pub)
	guard1.AdmitSession(peer2ID, key12)

	// Peer2 admits peer1
	cache2.Add(&VerifiedPeerIdentity{
		NodeID: peer1ID, PublicKey: peer1Pub, AllowedRoles: []string{"client"},
		Platform: "desktop", CertExpiry: cert1.ExpiresAt, VerifiedAt: now,
	})
	key21, _ := DeriveSessionKey(peer2Priv, peer1Pub)
	guard2.AdmitSession(peer1ID, key21)

	// Peer1 encrypts gossip for peer2
	gossipGuard1 := NewGossipEnforcementGuard(guard1, zap.NewNop())
	plaintext := []byte("Secret gossip message from peer1 to peer2")
	encrypted, err := gossipGuard1.EncryptGossipMessage(peer2ID, plaintext)
	require.NoError(t, err)

	// Peer2 decrypts gossip from peer1
	gossipGuard2 := NewGossipEnforcementGuard(guard2, zap.NewNop())
	decrypted, err := gossipGuard2.DecryptGossipMessage(peer1ID, encrypted)
	require.NoError(t, err)

	// Plaintext should match
	assert.Equal(t, plaintext, decrypted)

	_ = adminPub // Avoid unused variable
}

// TestE2E_SessionKeyRotation tests that session keys rotate on reconnect.
func TestE2E_SessionKeyRotation(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	peerPub, peerPriv, _ := ed25519.GenerateKey(rand.Reader)
	var peerID gossip.NodeID
	copy(peerID[:], peerPub[:])

	now := time.Now()
	cert := controlplane.NewMembershipCertificate("peer-1", peerPub, []string{"client"}, "desktop", now, now.Add(24*time.Hour))
	controlplane.SignCertificate(cert, adminPriv)

	cache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(cache, zap.NewNop())

	cache.Add(&VerifiedPeerIdentity{
		NodeID: peerID, PublicKey: peerPub, AllowedRoles: []string{"client"},
		Platform: "desktop", CertExpiry: cert.ExpiresAt, VerifiedAt: now,
	})

	// First session
	key1, _ := DeriveSessionKey(peerPriv, adminPub)
	session1, _ := guard.AdmitSession(peerID, key1)
	oldKey := session1.SessionKey

	// Rotate session key (simulates reconnect)
	key2 := generateTestSessionKey(t)
	err := RotateSessionKey(guard, peerID, key2)
	require.NoError(t, err)

	// New session should have different key
	session2 := guard.GetSession(peerID)
	require.NotNil(t, session2)
	assert.NotEqual(t, oldKey, session2.SessionKey)
	assert.Equal(t, key2, session2.SessionKey)

	// Counters should be reset
	assert.Equal(t, uint64(0), session2.SendCounter)
	assert.Equal(t, uint64(0), session2.RecvCounter)
}
