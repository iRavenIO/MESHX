package membership

import (
	"crypto/ed25519"
	"encoding/json"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestEncodeHelloForSigning(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	hello := &Hello{
		Proto:            CurrentProtocolVersion,
		NodeID:           key.NodeID(),
		IdentityPub:      key.PublicKey,
		Role:             "relay",
		SupportedVersions: []uint32{1},
		Nonce:            []byte("test-nonce"),
		Timestamp:        time.Now(),
		Signature:        []byte("signature"),
	}

	encoded1, err := encodeHelloForSigning(hello)
	require.NoError(t, err)

	// Decode to verify signature is not included
	var decoded Hello
	err = json.Unmarshal(encoded1, &decoded)
	require.NoError(t, err)
	assert.Empty(t, decoded.Signature)

	// Encoding should be deterministic
	encoded2, err := encodeHelloForSigning(hello)
	require.NoError(t, err)
	assert.Equal(t, encoded1, encoded2)
}

func TestSignHello(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	hm := NewHandshakeManager(adminKey, state, logger)

	hello := &Hello{
		Proto:            CurrentProtocolVersion,
		NodeID:           adminKey.NodeID(),
		IdentityPub:      adminKey.PublicKey,
		Role:             "relay",
		SupportedVersions: []uint32{1},
		Nonce:            []byte("test-nonce"),
		Timestamp:        time.Now(),
	}

	err = hm.signHello(hello)
	require.NoError(t, err)
	assert.NotEmpty(t, hello.Signature)
	assert.Len(t, hello.Signature, ed25519.SignatureSize)
}

func TestVerifyHelloValid(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Add node to admin state
	payload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)
	update, err := controlplane.NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)
	err = state.ApplyUpdate(update)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	hm := NewHandshakeManager(nodeKey, state, logger)

	hello := &Hello{
		Proto:            CurrentProtocolVersion,
		NodeID:           nodeKey.NodeID(),
		IdentityPub:      nodeKey.PublicKey,
		Role:             "relay",
		SupportedVersions: []uint32{1},
		Nonce:            []byte("test-nonce"),
		Timestamp:        time.Now(),
	}

	err = hm.signHello(hello)
	require.NoError(t, err)

	err = hm.verifyHello(hello)
	assert.NoError(t, err)
}

func TestVerifyHelloInvalidProtocol(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	hm := NewHandshakeManager(adminKey, state, logger)

	hello := &Hello{
		Proto:       999, // Invalid
		NodeID:      adminKey.NodeID(),
		IdentityPub: adminKey.PublicKey,
		Role:        "relay",
		Timestamp:   time.Now(),
	}

	err = hm.verifyHello(hello)
	assert.ErrorIs(t, err, ErrInvalidProtocol)
}

func TestVerifyHelloNodeIDMismatch(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	wrongKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	hm := NewHandshakeManager(adminKey, state, logger)

	hello := &Hello{
		Proto:       CurrentProtocolVersion,
		NodeID:      adminKey.NodeID(),
		IdentityPub: wrongKey.PublicKey, // Mismatch
		Role:        "relay",
		Timestamp:   time.Now(),
	}

	err = hm.verifyHello(hello)
	assert.ErrorIs(t, err, ErrNodeIDMismatch)
}

func TestVerifyHelloNotAuthorized(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Don't add node to state - it will be unknown

	logger, _ := zap.NewDevelopment()
	hm := NewHandshakeManager(nodeKey, state, logger)

	hello := &Hello{
		Proto:            CurrentProtocolVersion,
		NodeID:           nodeKey.NodeID(),
		IdentityPub:      nodeKey.PublicKey,
		Role:             "relay",
		SupportedVersions: []uint32{1},
		Nonce:            []byte("test-nonce"),
		Timestamp:        time.Now(),
	}

	err = hm.signHello(hello)
	require.NoError(t, err)

	err = hm.verifyHello(hello)
	assert.ErrorIs(t, err, ErrNodeNotAuthorized)
}

func TestVerifyHelloRevoked(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Add node
	addPayload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)
	addUpdate, err := controlplane.NewAddNodeUpdate(1000, notBefore, notAfter, addPayload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, addUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(addUpdate)
	require.NoError(t, err)

	// Revoke node
	revokePayload := &controlplane.RevokeNodePayload{
		NodeID: nodeKey.NodeID(),
		Reason: "test",
	}
	revokeUpdate, err := controlplane.NewRevokeNodeUpdate(1001, notBefore, notAfter, revokePayload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, revokeUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(revokeUpdate)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	hm := NewHandshakeManager(nodeKey, state, logger)

	hello := &Hello{
		Proto:            CurrentProtocolVersion,
		NodeID:           nodeKey.NodeID(),
		IdentityPub:      nodeKey.PublicKey,
		Role:             "relay",
		SupportedVersions: []uint32{1},
		Nonce:            []byte("test-nonce"),
		Timestamp:        time.Now(),
	}

	err = hm.signHello(hello)
	require.NoError(t, err)

	err = hm.verifyHello(hello)
	assert.ErrorIs(t, err, ErrNodeRevoked)
}

func TestVerifyHelloTimestampTooOld(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Add node
	payload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)
	update, err := controlplane.NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)
	err = state.ApplyUpdate(update)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	hm := NewHandshakeManager(nodeKey, state, logger)

	hello := &Hello{
		Proto:            CurrentProtocolVersion,
		NodeID:           nodeKey.NodeID(),
		IdentityPub:      nodeKey.PublicKey,
		Role:             "relay",
		SupportedVersions: []uint32{1},
		Nonce:            []byte("test-nonce"),
		Timestamp:        time.Now().Add(-10 * time.Minute), // Too old
	}

	err = hm.signHello(hello)
	require.NoError(t, err)

	err = hm.verifyHello(hello)
	assert.Error(t, err)
}

func TestDeriveSessionKey(t *testing.T) {
	key1, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	key2, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(key1.PublicKey, 10000)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	hm1 := NewHandshakeManager(key1, state, logger)
	hm2 := NewHandshakeManager(key2, state, logger)

	// Derive session keys from both sides
	sessionKey1, err := hm1.deriveSessionKey(nil, key2.NodeID())
	require.NoError(t, err)

	sessionKey2, err := hm2.deriveSessionKey(nil, key1.NodeID())
	require.NoError(t, err)

	// Keys should match
	assert.Equal(t, sessionKey1, sessionKey2)
	assert.Len(t, sessionKey1, 32)
}

func TestBytesLess(t *testing.T) {
	tests := []struct {
		a, b     []byte
		expected bool
	}{
		{[]byte{1, 2, 3}, []byte{1, 2, 4}, true},
		{[]byte{1, 2, 4}, []byte{1, 2, 3}, false},
		{[]byte{1, 2}, []byte{1, 2, 3}, true},
		{[]byte{1, 2, 3}, []byte{1, 2}, false},
		{[]byte{1, 2, 3}, []byte{1, 2, 3}, false},
	}

	for _, tt := range tests {
		result := bytesLess(tt.a, tt.b)
		assert.Equal(t, tt.expected, result)
	}
}
