package bootstrap

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// ===========================
// Bootstrap Snapshot Tests
// ===========================

func TestBootstrapRequest_SignAndVerify(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var requesterID gossip.NodeID
	copy(requesterID[:], publicKey)

	req := &BootstrapRequest{
		Version:     BootstrapProtocolVersion,
		RequesterID: requesterID,
		Role:        "client",
		Timestamp:   time.Now(),
	}

	// Sign
	err = req.Sign(privateKey)
	require.NoError(t, err)
	assert.Len(t, req.Signature, ed25519.SignatureSize)

	// Verify
	err = req.Verify(publicKey)
	require.NoError(t, err)
}

func TestBootstrapRequest_VerifyFails_WrongKey(t *testing.T) {
	publicKey1, privateKey1, _ := ed25519.GenerateKey(rand.Reader)
	publicKey2, _, _ := ed25519.GenerateKey(rand.Reader)

	var requesterID gossip.NodeID
	copy(requesterID[:], publicKey1)

	req := &BootstrapRequest{
		Version:     BootstrapProtocolVersion,
		RequesterID: requesterID,
		Role:        "client",
		Timestamp:   time.Now(),
	}

	req.Sign(privateKey1)

	// Verify with wrong key
	err := req.Verify(publicKey2)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

func TestBootstrapResponse_SignAndVerify(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var responderID gossip.NodeID
	copy(responderID[:], publicKey)

	resp := &BootstrapResponse{
		Version:        BootstrapProtocolVersion,
		ResponderID:    responderID,
		PeerCandidates: []PeerCandidate{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}},
		PathHints:      []gossip.PathHint{},
		Timestamp:      time.Now(),
	}

	// Sign
	err = resp.Sign(privateKey)
	require.NoError(t, err)
	assert.Len(t, resp.Signature, ed25519.SignatureSize)

	// Verify
	err = resp.Verify(publicKey)
	require.NoError(t, err)
}

func TestCreateBootstrapResponse_BoundsPeerCandidates(t *testing.T) {
	var responderID gossip.NodeID

	// Create more than MaxPeerCandidates
	peers := make([]PeerCandidate, MaxPeerCandidates+10)
	for i := range peers {
		peers[i] = PeerCandidate{
			NodeID:    gossip.NodeID{byte(i)},
			Endpoints: []string{"ep"},
		}
	}

	resp := CreateBootstrapResponse(responderID, peers, nil, [32]byte{})

	// Should be bounded to MaxPeerCandidates
	assert.LessOrEqual(t, len(resp.PeerCandidates), MaxPeerCandidates)
	assert.Equal(t, MaxPeerCandidates, len(resp.PeerCandidates))
}

func TestCreateBootstrapResponse_BoundsPathHints(t *testing.T) {
	var responderID gossip.NodeID

	// Create more than MaxPathHints
	hints := make([]gossip.PathHint, MaxPathHints+10)
	for i := range hints {
		hints[i] = gossip.PathHint{
			SourceID: gossip.NodeID{byte(i)},
			TargetID: gossip.NodeID{byte(i + 1)},
		}
	}

	resp := CreateBootstrapResponse(responderID, nil, hints, [32]byte{})

	// Should be bounded to MaxPathHints
	assert.LessOrEqual(t, len(resp.PathHints), MaxPathHints)
	assert.Equal(t, MaxPathHints, len(resp.PathHints))
}

func TestValidateBootstrapResponse_Valid(t *testing.T) {
	resp := &BootstrapResponse{
		Version:        BootstrapProtocolVersion,
		ResponderID:    gossip.NodeID{1},
		PeerCandidates: []PeerCandidate{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}},
		PathHints:      []gossip.PathHint{},
		Timestamp:      time.Now(),
	}

	err := ValidateBootstrapResponse(resp)
	assert.NoError(t, err)
}

func TestValidateBootstrapResponse_TooManyPeers(t *testing.T) {
	peers := make([]PeerCandidate, MaxPeerCandidates+1)
	for i := range peers {
		peers[i] = PeerCandidate{NodeID: gossip.NodeID{byte(i)}, Endpoints: []string{"ep"}}
	}

	resp := &BootstrapResponse{
		Version:        BootstrapProtocolVersion,
		ResponderID:    gossip.NodeID{1},
		PeerCandidates: peers,
		Timestamp:      time.Now(),
	}

	err := ValidateBootstrapResponse(resp)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too many peer candidates")
}

func TestValidateBootstrapResponse_TooManyHints(t *testing.T) {
	hints := make([]gossip.PathHint, MaxPathHints+1)
	resp := &BootstrapResponse{
		Version:     BootstrapProtocolVersion,
		ResponderID: gossip.NodeID{1},
		PathHints:   hints,
		Timestamp:   time.Now(),
	}

	err := ValidateBootstrapResponse(resp)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too many path hints")
}

func TestValidateBootstrapResponse_TooOld(t *testing.T) {
	resp := &BootstrapResponse{
		Version:     BootstrapProtocolVersion,
		ResponderID: gossip.NodeID{1},
		Timestamp:   time.Now().Add(-10 * time.Minute),
	}

	err := ValidateBootstrapResponse(resp)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too old")
}

func TestValidateBootstrapResponse_FromFuture(t *testing.T) {
	resp := &BootstrapResponse{
		Version:     BootstrapProtocolVersion,
		ResponderID: gossip.NodeID{1},
		Timestamp:   time.Now().Add(10 * time.Second),
	}

	err := ValidateBootstrapResponse(resp)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "from future")
}

func TestBootstrapResponse_EstimateSize(t *testing.T) {
	peers := make([]PeerCandidate, 10)
	for i := range peers {
		peers[i] = PeerCandidate{
			NodeID:    gossip.NodeID{byte(i)},
			Endpoints: []string{"quic://10.0.0.1:8000"},
		}
	}

	hints := make([]gossip.PathHint, 10)

	resp := &BootstrapResponse{
		Version:        BootstrapProtocolVersion,
		PeerCandidates: peers,
		PathHints:      hints,
	}

	size := resp.EstimateSize()
	assert.Greater(t, size, 0)
	assert.Less(t, size, MaxResponseSize) // Should be well under limit
}

func TestNewBootstrapResponder(t *testing.T) {
	responder := NewBootstrapResponder()
	require.NotNil(t, responder)
}

func TestBootstrapResponder_CanRespond_First(t *testing.T) {
	responder := NewBootstrapResponder()

	var requesterID gossip.NodeID
	rand.Read(requesterID[:])

	// First request should be allowed
	assert.True(t, responder.CanRespond(requesterID))
}

func TestBootstrapResponder_CanRespond_RateLimit(t *testing.T) {
	responder := NewBootstrapResponder()

	var requesterID gossip.NodeID
	rand.Read(requesterID[:])

	// First request
	assert.True(t, responder.CanRespond(requesterID))
	responder.RecordResponse(requesterID)

	// Immediate second request should be denied
	assert.False(t, responder.CanRespond(requesterID))
}

func TestBootstrapResponder_CanRespond_AfterInterval(t *testing.T) {
	responder := NewBootstrapResponder()

	var requesterID gossip.NodeID
	rand.Read(requesterID[:])

	// Record response in the past
	responder.mu.Lock()
	responder.lastResponse[requesterID] = time.Now().Add(-2 * MinBootstrapInterval)
	responder.mu.Unlock()

	// Should be allowed now
	assert.True(t, responder.CanRespond(requesterID))
}

func TestBootstrapResponder_CleanupOld(t *testing.T) {
	responder := NewBootstrapResponder()

	// Add old entry
	var oldID gossip.NodeID
	oldID[0] = 1
	responder.mu.Lock()
	responder.lastResponse[oldID] = time.Now().Add(-10 * time.Minute)
	responder.mu.Unlock()

	// Add recent entry
	var recentID gossip.NodeID
	recentID[0] = 2
	responder.RecordResponse(recentID)

	// Cleanup
	responder.CleanupOld(5 * time.Minute)

	// Old entry should be gone
	responder.mu.Lock()
	_, existsOld := responder.lastResponse[oldID]
	_, existsRecent := responder.lastResponse[recentID]
	responder.mu.Unlock()

	assert.False(t, existsOld)
	assert.True(t, existsRecent)
}

func TestBootstrapRequest_EncodeRequest(t *testing.T) {
	var requesterID gossip.NodeID
	rand.Read(requesterID[:])

	req := &BootstrapRequest{
		Version:     BootstrapProtocolVersion,
		RequesterID: requesterID,
		Role:        "client",
		Timestamp:   time.Now(),
	}

	encoded := req.EncodeRequest()
	assert.Greater(t, len(encoded), 0)
}

func TestBootstrapResponse_EncodeResponse(t *testing.T) {
	resp := &BootstrapResponse{
		Version:        BootstrapProtocolVersion,
		ResponderID:    gossip.NodeID{1},
		PeerCandidates: []PeerCandidate{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}},
		Timestamp:      time.Now(),
	}

	encoded := resp.EncodeResponse()
	assert.Greater(t, len(encoded), 0)
}

func BenchmarkBootstrapRequest_Sign(b *testing.B) {
	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)

	var requesterID gossip.NodeID
	copy(requesterID[:], publicKey)

	req := &BootstrapRequest{
		Version:     BootstrapProtocolVersion,
		RequesterID: requesterID,
		Role:        "client",
		Timestamp:   time.Now(),
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req.Sign(privateKey)
	}
}

func BenchmarkBootstrapResponse_Sign(b *testing.B) {
	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)

	var responderID gossip.NodeID
	copy(responderID[:], publicKey)

	resp := &BootstrapResponse{
		Version:        BootstrapProtocolVersion,
		ResponderID:    responderID,
		PeerCandidates: []PeerCandidate{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}},
		Timestamp:      time.Now(),
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp.Sign(privateKey)
	}
}
