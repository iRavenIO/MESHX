package gossip

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewGossipMessage(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	payload := &CPDigest{
		MaxEpoch: 1000,
	}

	msg, err := NewGossipMessage(MsgTypeCPDigest, key.NodeID(), payload)
	require.NoError(t, err)
	assert.Equal(t, MsgTypeCPDigest, msg.Type)
	assert.Equal(t, key.NodeID(), msg.Sender)
	assert.NotEmpty(t, msg.Payload)
}

func TestEncodeDecodeCPDigest(t *testing.T) {
	digest := &CPDigest{
		MaxEpoch:       1000,
		MaxPolicyEpoch: 500,
		LatestSUHHash:  []byte("hash"),
		MerkleFrontier: map[uint64][]byte{
			100: []byte("hash1"),
			200: []byte("hash2"),
		},
	}

	encoded, err := EncodePayload(digest)
	require.NoError(t, err)

	decoded, err := DecodeCPDigest(encoded)
	require.NoError(t, err)
	assert.Equal(t, digest.MaxEpoch, decoded.MaxEpoch)
	assert.Equal(t, digest.MaxPolicyEpoch, decoded.MaxPolicyEpoch)
	assert.Equal(t, digest.LatestSUHHash, decoded.LatestSUHHash)
	assert.Len(t, decoded.MerkleFrontier, 2)
}

func TestEncodeDecodeCPGetRange(t *testing.T) {
	req := &CPGetRange{
		EpochFrom: 100,
		EpochTo:   200,
	}

	encoded, err := EncodePayload(req)
	require.NoError(t, err)

	decoded, err := DecodeCPGetRange(encoded)
	require.NoError(t, err)
	assert.Equal(t, req.EpochFrom, decoded.EpochFrom)
	assert.Equal(t, req.EpochTo, decoded.EpochTo)
}

func TestEncodeDecodeCPRangeResp(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	payload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}

	update, err := controlplane.NewAddNodeUpdate(1000, time.Now(), time.Now().Add(24*time.Hour), payload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	resp := &CPRangeResp{
		Updates:      []*controlplane.AdminUpdate{update},
		MerkleProofs: []*controlplane.MerkleProof{},
	}

	encoded, err := EncodePayload(resp)
	require.NoError(t, err)

	decoded, err := DecodeCPRangeResp(encoded)
	require.NoError(t, err)
	assert.Len(t, decoded.Updates, 1)
	assert.Equal(t, update.Epoch, decoded.Updates[0].Epoch)
}

func TestEncodeDecodePing(t *testing.T) {
	ping := &Ping{
		SeqNo:       42,
		Incarnation: 5,
	}

	encoded, err := EncodePayload(ping)
	require.NoError(t, err)

	decoded, err := DecodePing(encoded)
	require.NoError(t, err)
	assert.Equal(t, ping.SeqNo, decoded.SeqNo)
	assert.Equal(t, ping.Incarnation, decoded.Incarnation)
}

func TestEncodeDecodePingReq(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	pingReq := &PingReq{
		SeqNo:       42,
		Target:      key.NodeID(),
		Incarnation: 5,
	}

	encoded, err := EncodePayload(pingReq)
	require.NoError(t, err)

	decoded, err := DecodePingReq(encoded)
	require.NoError(t, err)
	assert.Equal(t, pingReq.SeqNo, decoded.SeqNo)
	assert.Equal(t, pingReq.Target, decoded.Target)
	assert.Equal(t, pingReq.Incarnation, decoded.Incarnation)
}

func TestEncodeDecodeAck(t *testing.T) {
	ack := &Ack{
		SeqNo:       42,
		Incarnation: 5,
		Piggyback:   []byte("extra data"),
	}

	encoded, err := EncodePayload(ack)
	require.NoError(t, err)

	decoded, err := DecodeAck(encoded)
	require.NoError(t, err)
	assert.Equal(t, ack.SeqNo, decoded.SeqNo)
	assert.Equal(t, ack.Incarnation, decoded.Incarnation)
	assert.Equal(t, ack.Piggyback, decoded.Piggyback)
}
