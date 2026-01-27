package node

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSeedNodes(t *testing.T) {
	tests := []struct {
		name    string
		input   []string
		wantLen int
		wantErr bool
	}{
		{
			name:    "empty list",
			input:   []string{},
			wantLen: 0,
			wantErr: false,
		},
		{
			name: "valid single seed",
			input: []string{
				"a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2@seed1.example.com:4433?region=us-west&role=relay",
			},
			wantLen: 1,
			wantErr: false,
		},
		{
			name: "valid multiple seeds",
			input: []string{
				"a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2@seed1.example.com:4433?region=us-west",
				"b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2c3@seed2.example.com:4433?region=eu-west&asn=AS12345",
			},
			wantLen: 2,
			wantErr: false,
		},
		{
			name:    "missing @ separator",
			input:   []string{"invalidformat"},
			wantErr: true,
		},
		{
			name:    "invalid node ID hex",
			input:   []string{"GGGGGG@seed1.example.com:4433"},
			wantErr: true,
		},
		{
			name:    "node ID wrong length",
			input:   []string{"a1b2c3d4@seed1.example.com:4433"},
			wantErr: true,
		},
		{
			name:    "missing endpoint",
			input:   []string{"a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2@"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseSeedNodes(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.Len(t, got, tt.wantLen)
		})
	}
}

func TestParseSeed_Detailed(t *testing.T) {
	nodeIDHex := "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	seedStr := nodeIDHex + "@seed1.example.com:4433?region=us-west&role=relay&asn=AS12345"

	desc, err := parseSeed(seedStr)
	require.NoError(t, err)

	// Check NodeID
	expectedNodeID, err := hex.DecodeString(nodeIDHex)
	require.NoError(t, err)
	assert.Equal(t, expectedNodeID, desc.NodeID[:])

	// Check Endpoint
	assert.Len(t, desc.Endpoints, 1)
	assert.Equal(t, "quic://seed1.example.com:4433", desc.Endpoints[0])

	// Check tags
	assert.Equal(t, "us-west", desc.Region)
	assert.Equal(t, "relay", desc.Role)
	assert.Equal(t, "AS12345", desc.ASN)
}

func TestParseSeed_MinimalFormat(t *testing.T) {
	// Minimal format without query params
	nodeIDHex := "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	seedStr := nodeIDHex + "@seed1.example.com:4433"

	desc, err := parseSeed(seedStr)
	require.NoError(t, err)

	// Should have empty tags
	assert.Equal(t, "", desc.Region)
	assert.Equal(t, "", desc.Role)
	assert.Equal(t, "", desc.ASN)

	// But endpoint should be set
	assert.Len(t, desc.Endpoints, 1)
	assert.Equal(t, "quic://seed1.example.com:4433", desc.Endpoints[0])
}
