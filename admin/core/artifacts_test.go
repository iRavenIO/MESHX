package core

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
)

func TestArtifactType_String(t *testing.T) {
	tests := []struct {
		artifactType ArtifactType
		expected     string
	}{
		{ArtifactTypeAddNode, "AddNode"},
		{ArtifactTypeRevokeNode, "RevokeNode"},
		{ArtifactTypeUpdatePolicy, "UpdatePolicy"},
		{ArtifactTypeBootstrapBundle, "BootstrapBundle"},
		{ArtifactTypeKeyRotation, "KeyRotation"},
		{ArtifactTypeEmergencyFreeze, "EmergencyFreeze"},
		{ArtifactTypeUnknown, "Unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.artifactType.String())
		})
	}
}

func TestNodeRole_String(t *testing.T) {
	tests := []struct {
		role     NodeRole
		expected string
	}{
		{NodeRoleClient, "client"},
		{NodeRoleRelay, "relay"},
		{NodeRoleExit, "exit"},
		{NodeRoleUnknown, "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.role.String())
		})
	}
}

func TestParseNodeRole(t *testing.T) {
	tests := []struct {
		input    string
		expected NodeRole
		wantErr  bool
	}{
		{"client", NodeRoleClient, false},
		{"relay", NodeRoleRelay, false},
		{"exit", NodeRoleExit, false},
		{"invalid", NodeRoleUnknown, true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			role, err := ParseNodeRole(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.expected, role)
			}
		})
	}
}

func TestNewArtifact(t *testing.T) {
	payload := []byte("test payload")
	artifact := NewArtifact(ArtifactTypeAddNode, 1, payload)

	require.NotNil(t, artifact)
	assert.Equal(t, ArtifactTypeAddNode, artifact.Type)
	assert.Equal(t, uint64(1), artifact.Epoch)
	assert.Equal(t, payload, artifact.Payload)
	assert.Nil(t, artifact.Signature)
	assert.False(t, artifact.Timestamp.IsZero())
}

func TestArtifact_Sign_Verify(t *testing.T) {
	admin, err := GenerateAdminKey()
	require.NoError(t, err)

	payload := []byte("test payload")
	artifact := NewArtifact(ArtifactTypeAddNode, 1, payload)

	// Sign artifact
	err = artifact.Sign(admin)
	require.NoError(t, err)
	assert.NotNil(t, artifact.Signature)
	assert.Equal(t, ed25519.SignatureSize, len(artifact.Signature))

	// Verify with correct key
	err = artifact.Verify(admin.PublicOnly())
	require.NoError(t, err)

	// Verify with wrong key
	wrongAdmin, _ := GenerateAdminKey()
	err = artifact.Verify(wrongAdmin.PublicOnly())
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

func TestArtifact_Sign_NilAdmin(t *testing.T) {
	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	err := artifact.Sign(nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "admin identity cannot be nil")
}

func TestArtifact_Verify_NilKey(t *testing.T) {
	admin, _ := GenerateAdminKey()
	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact.Sign(admin)

	err := artifact.Verify(nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "admin public key cannot be nil")
}

func TestArtifact_Verify_NotSigned(t *testing.T) {
	admin, _ := GenerateAdminKey()
	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))

	err := artifact.Verify(admin.PublicOnly())
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "artifact is not signed")
}

func TestArtifact_ID(t *testing.T) {
	admin, _ := GenerateAdminKey()
	payload := []byte("test payload")

	// Create artifacts with explicitly different timestamps
	artifact1 := NewArtifact(ArtifactTypeAddNode, 1, payload)
	artifact1.Timestamp = time.Date(2026, 1, 27, 12, 0, 0, 0, time.UTC)
	artifact1.Sign(admin)

	artifact2 := NewArtifact(ArtifactTypeAddNode, 1, payload)
	artifact2.Timestamp = time.Date(2026, 1, 27, 13, 0, 0, 0, time.UTC) // 1 hour later
	artifact2.Sign(admin)

	// Same payload, different timestamps → different IDs
	// (because timestamp is part of canonical encoding)
	id1 := artifact1.ID()
	id2 := artifact2.ID()

	// IDs should be deterministic for same artifact
	assert.Equal(t, id1, artifact1.ID())
	assert.Equal(t, id2, artifact2.ID())

	// Different timestamps → different IDs
	assert.NotEqual(t, id1, id2)
}

func TestArtifact_Validate(t *testing.T) {
	admin, _ := GenerateAdminKey()

	tests := []struct {
		name        string
		artifact    *Artifact
		wantErr     bool
		errContains string
	}{
		{
			name: "valid artifact",
			artifact: func() *Artifact {
				a := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
				a.Sign(admin)
				return a
			}(),
			wantErr: false,
		},
		{
			name: "unknown type",
			artifact: func() *Artifact {
				a := NewArtifact(ArtifactTypeUnknown, 1, []byte("payload"))
				a.Sign(admin)
				return a
			}(),
			wantErr:     true,
			errContains: "invalid artifact type",
		},
		{
			name: "zero epoch",
			artifact: func() *Artifact {
				a := NewArtifact(ArtifactTypeAddNode, 0, []byte("payload"))
				a.Sign(admin)
				return a
			}(),
			wantErr:     true,
			errContains: "epoch cannot be zero",
		},
		{
			name: "empty payload",
			artifact: func() *Artifact {
				a := NewArtifact(ArtifactTypeAddNode, 1, []byte{})
				a.Sign(admin)
				return a
			}(),
			wantErr:     true,
			errContains: "payload cannot be empty",
		},
		{
			name: "not signed",
			artifact: func() *Artifact {
				return NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
			}(),
			wantErr:     true,
			errContains: "artifact must be signed",
		},
		{
			name: "future timestamp",
			artifact: func() *Artifact {
				a := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
				a.Timestamp = time.Now().UTC().Add(1 * time.Hour)
				a.Sign(admin)
				return a
			}(),
			wantErr:     true,
			errContains: "timestamp too far in future",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.artifact.Validate()
			if tt.wantErr {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tt.errContains)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestArtifact_IsExpired(t *testing.T) {
	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact.Timestamp = time.Now().UTC().Add(-2 * time.Hour)

	// 1 hour TTL → expired
	assert.True(t, artifact.IsExpired(1*time.Hour))

	// 3 hour TTL → not expired
	assert.False(t, artifact.IsExpired(3*time.Hour))
}

func TestArtifact_Summary(t *testing.T) {
	admin, _ := GenerateAdminKey()
	artifact := NewArtifact(ArtifactTypeAddNode, 42, []byte("test payload"))
	artifact.Sign(admin)

	summary := artifact.Summary()
	assert.Contains(t, summary, "Type=AddNode")
	assert.Contains(t, summary, "Epoch=42")
	assert.Contains(t, summary, "PayloadSize=12")
	assert.Contains(t, summary, "Signed=true")
}

func TestAddNodePayload_EncodeDecodeRoundtrip(t *testing.T) {
	// Create test payload
	pub, _, _ := ed25519.GenerateKey(nil)
	var nodeID gossip.NodeID
	copy(nodeID[:], pub)

	original := &AddNodePayload{
		NodeID:       nodeID,
		PublicKey:    pub,
		Role:         NodeRoleRelay,
		RegionTag:    "us-west-1",
		ASNTag:       "AS12345",
		MaxBandwidth: 1000000,
		Notes:        "Test node",
	}

	// Encode
	encoded, err := EncodeAddNodePayload(original)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded)

	// Decode
	decoded, err := DecodeAddNodePayload(encoded)
	require.NoError(t, err)

	// Verify match
	assert.Equal(t, original.NodeID, decoded.NodeID)
	assert.Equal(t, original.PublicKey, decoded.PublicKey)
	assert.Equal(t, original.Role, decoded.Role)
	assert.Equal(t, original.RegionTag, decoded.RegionTag)
	assert.Equal(t, original.ASNTag, decoded.ASNTag)
	assert.Equal(t, original.MaxBandwidth, decoded.MaxBandwidth)
	assert.Equal(t, original.Notes, decoded.Notes)
}

func TestRevokeNodePayload_EncodeDecodeRoundtrip(t *testing.T) {
	var nodeID gossip.NodeID
	copy(nodeID[:], []byte("test-node-id-123456789012345"))

	original := &RevokeNodePayload{
		NodeID: nodeID,
		Reason: "Operator requested removal",
	}

	// Encode
	encoded, err := EncodeRevokeNodePayload(original)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded)

	// Decode
	decoded, err := DecodeRevokeNodePayload(encoded)
	require.NoError(t, err)

	// Verify match
	assert.Equal(t, original.NodeID, decoded.NodeID)
	assert.Equal(t, original.Reason, decoded.Reason)
}

func TestUpdatePolicyPayload_EncodeDecodeRoundtrip(t *testing.T) {
	original := &UpdatePolicyPayload{
		PolicyKey:   "max_degree",
		PolicyValue: []byte{0x01, 0x02, 0x03, 0x04},
		Description: "Update maximum peer degree to 16",
	}

	// Encode
	encoded, err := EncodeUpdatePolicyPayload(original)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded)

	// Decode
	decoded, err := DecodeUpdatePolicyPayload(encoded)
	require.NoError(t, err)

	// Verify match
	assert.Equal(t, original.PolicyKey, decoded.PolicyKey)
	assert.Equal(t, original.PolicyValue, decoded.PolicyValue)
	assert.Equal(t, original.Description, decoded.Description)
}

func TestBootstrapBundlePayload_EncodeDecode(t *testing.T) {
	// Create test seeds
	pub1, _, _ := ed25519.GenerateKey(nil)
	pub2, _, _ := ed25519.GenerateKey(nil)

	var nodeID1, nodeID2 gossip.NodeID
	copy(nodeID1[:], pub1)
	copy(nodeID2[:], pub2)

	original := &BootstrapBundlePayload{
		SeedNodes: []SeedNodeDescriptor{
			{
				NodeID:    nodeID1,
				PublicKey: pub1,
				Endpoints: []string{"192.0.2.1:9000", "192.0.2.1:9001"},
				RegionTag: "us-west-1",
				ASNTag:    "AS12345",
			},
			{
				NodeID:    nodeID2,
				PublicKey: pub2,
				Endpoints: []string{"192.0.2.2:9000"},
				RegionTag: "eu-central-1",
				ASNTag:    "AS67890",
			},
		},
		AdminKey:  pub1,
		NetworkID: [32]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32},
		Version:   1,
	}

	// Encode
	encoded, err := EncodeBootstrapBundlePayload(original)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded)

	// Note: DecodeBootstrapBundlePayload not implemented yet
	// This test will be updated when decoder is added
}

func BenchmarkArtifact_Sign(b *testing.B) {
	admin, _ := GenerateAdminKey()
	payload := []byte("benchmark payload")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), payload)
		artifact.Sign(admin)
	}
}

func BenchmarkArtifact_Verify(b *testing.B) {
	admin, _ := GenerateAdminKey()
	payload := []byte("benchmark payload")
	artifact := NewArtifact(ArtifactTypeAddNode, 1, payload)
	artifact.Sign(admin)
	publicKey := admin.PublicOnly()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		artifact.Verify(publicKey)
	}
}
