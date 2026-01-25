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

func TestSelectDiverseSeeds(t *testing.T) {
	seeds := []*SeedEndpoint{
		{Address: "seed1:8080", RegionTag: "us-west", ASNTag: "AS13335"},
		{Address: "seed2:8080", RegionTag: "us-east", ASNTag: "AS15169"},
		{Address: "seed3:8080", RegionTag: "eu-central", ASNTag: "AS24940"},
		{Address: "seed4:8080", RegionTag: "ap-south", ASNTag: "AS16509"},
	}

	selected, err := selectDiverseSeeds(seeds, 3)
	require.NoError(t, err)
	assert.Len(t, selected, 3)

	// Check uniqueness
	regions := make(map[string]bool)
	for _, seed := range selected {
		regions[seed.RegionTag] = true
	}
	assert.Len(t, regions, 3)
}

func TestSelectDiverseSeedsInsufficientSeeds(t *testing.T) {
	seeds := []*SeedEndpoint{
		{Address: "seed1:8080", RegionTag: "us-west", ASNTag: "AS13335"},
	}

	_, err := selectDiverseSeeds(seeds, 3)
	assert.ErrorIs(t, err, ErrInsufficientSeeds)
}

func TestSelectDiverseSeedsSameRegion(t *testing.T) {
	seeds := []*SeedEndpoint{
		{Address: "seed1:8080", RegionTag: "us-west", ASNTag: "AS13335"},
		{Address: "seed2:8080", RegionTag: "us-west", ASNTag: "AS15169"},
		{Address: "seed3:8080", RegionTag: "us-west", ASNTag: "AS24940"},
	}

	selected, err := selectDiverseSeeds(seeds, 3)
	require.NoError(t, err)
	assert.Len(t, selected, 3)
}

func TestBootstrapInsufficientSeeds(t *testing.T) {
	pubKey, _, _ := ed25519.GenerateKey(nil)

	config := &BootstrapConfig{
		Seeds:       []*SeedEndpoint{{Address: "seed1:8080"}},
		AdminPubKey: pubKey,
		Logger:      zap.NewNop(),
	}

	_, err := Bootstrap(config)
	assert.ErrorIs(t, err, ErrInsufficientSeeds)
}

func TestBootstrapWithValidSeeds(t *testing.T) {
	pubKey, _, _ := ed25519.GenerateKey(nil)

	seeds := []*SeedEndpoint{
		{Address: "seed1:8080", RegionTag: "us-west", ASNTag: "AS13335", PublicKey: pubKey},
		{Address: "seed2:8080", RegionTag: "us-east", ASNTag: "AS15169", PublicKey: pubKey},
		{Address: "seed3:8080", RegionTag: "eu-central", ASNTag: "AS24940", PublicKey: pubKey},
	}

	config := &BootstrapConfig{
		Seeds:        seeds,
		AdminPubKey:  pubKey,
		MinDiversity: 3,
		Logger:       zap.NewNop(),
	}

	result, err := Bootstrap(config)
	require.NoError(t, err)
	assert.NotNil(t, result)
	assert.NotNil(t, result.AdminState)
	assert.NotNil(t, result.SeedUsed)
}

func TestBootstrapWithOwnAddNode(t *testing.T) {
	pubKey, privKey, _ := ed25519.GenerateKey(nil)

	// Create own AddNode update
	ownIdentity, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	addNode := &controlplane.AddNodePayload{
		NodeID:      ownIdentity.NodeID(),
		IdentityPub: ownIdentity.PublicKey,
		Role:        "client",
	}

	payload, err := json.Marshal(addNode)
	require.NoError(t, err)

	now := time.Now()
	addNodeUpdate := &controlplane.AdminUpdate{
		Proto:     1,
		Type:      controlplane.UpdateTypeAddNode,
		Epoch:     1,
		NotBefore: now.Add(-time.Hour),
		NotAfter:  now.Add(time.Hour * 24 * 365), // 1 year
		Payload:   payload,
	}

	err = controlplane.SignUpdate(privKey, addNodeUpdate)
	require.NoError(t, err)

	seeds := []*SeedEndpoint{
		{Address: "seed1:8080", RegionTag: "us-west", ASNTag: "AS13335", PublicKey: pubKey},
		{Address: "seed2:8080", RegionTag: "us-east", ASNTag: "AS15169", PublicKey: pubKey},
		{Address: "seed3:8080", RegionTag: "eu-central", ASNTag: "AS24940", PublicKey: pubKey},
	}

	config := &BootstrapConfig{
		Seeds:        seeds,
		OwnAddNode:   addNodeUpdate,
		AdminPubKey:  pubKey,
		MinDiversity: 3,
		Logger:       zap.NewNop(),
	}

	result, err := Bootstrap(config)
	require.NoError(t, err)
	assert.NotNil(t, result)
}

func TestRequestBootstrapSnapshot(t *testing.T) {
	req := &BootstrapSnapshotReq{
		WantMaxUpdates: 100,
		MinEpoch:       0,
		WantLatestSUH:  true,
	}

	resp, err := requestBootstrapSnapshot("seed1:8080", req)
	require.NoError(t, err)
	assert.NotNil(t, resp)
	assert.NotNil(t, resp.Updates)
	assert.NotNil(t, resp.ContactHints)
}

func TestRequestBootstrapSnapshotInvalidAddress(t *testing.T) {
	req := &BootstrapSnapshotReq{
		WantMaxUpdates: 100,
		MinEpoch:       0,
		WantLatestSUH:  true,
	}

	_, err := requestBootstrapSnapshot("invalid-address", req)
	assert.Error(t, err)
}

func TestServeBootstrapRequest(t *testing.T) {
	pubKey, _, _ := ed25519.GenerateKey(nil)

	adminState, err := controlplane.NewAdminState(pubKey, 1000)
	require.NoError(t, err)
	neighborManager := NewNeighborManager(5, 10, zap.NewNop())

	req := &BootstrapSnapshotReq{
		WantMaxUpdates: 100,
		MinEpoch:       0,
		WantLatestSUH:  true,
	}

	resp, err := ServeBootstrapRequest(req, adminState, neighborManager)
	require.NoError(t, err)
	assert.NotNil(t, resp)
	assert.NotNil(t, resp.Updates)
	assert.NotNil(t, resp.ContactHints)
}

func TestBootstrapSnapshotRespJSON(t *testing.T) {
	resp := &BootstrapSnapshotResp{
		Updates:      make([]*controlplane.AdminUpdate, 0),
		ContactHints: make([]*ContactHint, 0),
	}

	data, err := resp.MarshalJSON()
	require.NoError(t, err)
	assert.NotEmpty(t, data)

	var decoded BootstrapSnapshotResp
	err = decoded.UnmarshalJSON(data)
	require.NoError(t, err)
}
