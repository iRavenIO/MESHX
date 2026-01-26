package observability

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultConfig(t *testing.T) {
	config := DefaultConfig()

	assert.False(t, config.Enabled, "Should be disabled by default")
	assert.Equal(t, 10*time.Minute, config.WindowSize)
	assert.Equal(t, 10000, config.MaxEntries)
	assert.Equal(t, 1*time.Minute, config.PruneInterval)
	assert.Equal(t, "coarse", config.IPPrivacyMode)
	assert.False(t, config.CollectASN)
	assert.False(t, config.CollectRegion)
	assert.False(t, config.CollectRTT)
	assert.Equal(t, 5000, config.MaxEntriesPerReport)
}

func TestConfig_Validate_Valid(t *testing.T) {
	config := DefaultConfig()
	err := config.Validate()
	assert.NoError(t, err, "Default config should be valid")
}

func TestConfig_Validate_InvalidWindowSize(t *testing.T) {
	config := DefaultConfig()
	config.WindowSize = 0
	err := config.Validate()
	assert.ErrorIs(t, err, ErrInvalidWindowSize)

	config.WindowSize = -1 * time.Minute
	err = config.Validate()
	assert.ErrorIs(t, err, ErrInvalidWindowSize)
}

func TestConfig_Validate_InvalidMaxEntries(t *testing.T) {
	config := DefaultConfig()
	config.MaxEntries = 0
	err := config.Validate()
	assert.ErrorIs(t, err, ErrInvalidMaxEntries)

	config.MaxEntries = -1
	err = config.Validate()
	assert.ErrorIs(t, err, ErrInvalidMaxEntries)
}

func TestConfig_Validate_InvalidPruneInterval(t *testing.T) {
	config := DefaultConfig()
	config.PruneInterval = 0
	err := config.Validate()
	assert.ErrorIs(t, err, ErrInvalidPruneInterval)

	config.PruneInterval = -1 * time.Second
	err = config.Validate()
	assert.ErrorIs(t, err, ErrInvalidPruneInterval)
}

func TestConfig_Validate_InvalidMaxEntriesPerReport(t *testing.T) {
	config := DefaultConfig()
	config.MaxEntriesPerReport = 0
	err := config.Validate()
	assert.ErrorIs(t, err, ErrInvalidMaxEntriesPerReport)

	// MaxEntriesPerReport > MaxEntries
	config.MaxEntriesPerReport = config.MaxEntries + 1
	err = config.Validate()
	assert.ErrorIs(t, err, ErrInvalidMaxEntriesPerReport)
}

func TestConfig_Validate_InvalidIPPrivacyMode(t *testing.T) {
	config := DefaultConfig()
	config.IPPrivacyMode = "invalid"
	err := config.Validate()
	assert.ErrorIs(t, err, ErrInvalidIPPrivacyMode)
}

func TestConfig_Validate_ValidIPPrivacyModes(t *testing.T) {
	validModes := []string{"disabled", "coarse", "hashed"}

	for _, mode := range validModes {
		t.Run(mode, func(t *testing.T) {
			config := DefaultConfig()
			config.IPPrivacyMode = mode
			err := config.Validate()
			assert.NoError(t, err, "IPPrivacyMode '%s' should be valid", mode)
		})
	}
}

func TestConvertPresenceStateToProto(t *testing.T) {
	tests := []struct {
		name     string
		state    PresenceState
		expected proto.PresenceState
	}{
		{
			name:     "Connected",
			state:    PresenceStateConnected,
			expected: proto.PresenceState_PRESENCE_STATE_CONNECTED,
		},
		{
			name:     "RecentlySeen",
			state:    PresenceStateRecentlySeen,
			expected: proto.PresenceState_PRESENCE_STATE_RECENTLY_SEEN,
		},
		{
			name:     "Invalid (defaults to unspecified)",
			state:    PresenceState(99),
			expected: proto.PresenceState_PRESENCE_STATE_UNSPECIFIED,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ConvertPresenceStateToProto(tt.state)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestConvertPresenceStateFromProto(t *testing.T) {
	tests := []struct {
		name     string
		state    proto.PresenceState
		expected PresenceState
	}{
		{
			name:     "Connected",
			state:    proto.PresenceState_PRESENCE_STATE_CONNECTED,
			expected: PresenceStateConnected,
		},
		{
			name:     "RecentlySeen",
			state:    proto.PresenceState_PRESENCE_STATE_RECENTLY_SEEN,
			expected: PresenceStateRecentlySeen,
		},
		{
			name:     "Unspecified (defaults to RecentlySeen)",
			state:    proto.PresenceState_PRESENCE_STATE_UNSPECIFIED,
			expected: PresenceStateRecentlySeen,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ConvertPresenceStateFromProto(tt.state)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestPresenceState_String(t *testing.T) {
	tests := []struct {
		state    PresenceState
		expected string
	}{
		{PresenceStateConnected, "Connected"},
		{PresenceStateRecentlySeen, "RecentlySeen"},
		{PresenceState(99), "Unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			result := tt.state.String()
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestNodeID_String(t *testing.T) {
	nodeID := NodeID{}
	testBytes := []byte("test-node-id-32-bytes-padded")
	copy(nodeID[:], testBytes)

	result := nodeID.String()
	// Should contain the test bytes (rest will be null bytes)
	assert.Contains(t, result, "test-node-id-32-bytes-padded")
	assert.Len(t, result, 32)
}

func TestPresenceEntry_Creation(t *testing.T) {
	nodeID := NodeID{}
	copy(nodeID[:], []byte("test-node-123"))

	entry := &PresenceEntry{
		NodeID:        nodeID,
		Role:          proto.NodeRole_NODE_ROLE_CLIENT,
		FirstSeen:     time.Now(),
		LastSeen:      time.Now(),
		State:         PresenceStateConnected,
		ObservedSrcIP: "1.2.3.0/24",
		ASN:           12345,
		Region:        "us-west",
		SRTT_ms:       50,
	}

	require.NotNil(t, entry)
	assert.Equal(t, nodeID, entry.NodeID)
	assert.Equal(t, proto.NodeRole_NODE_ROLE_CLIENT, entry.Role)
	assert.Equal(t, PresenceStateConnected, entry.State)
	assert.Equal(t, "1.2.3.0/24", entry.ObservedSrcIP)
	assert.Equal(t, uint32(12345), entry.ASN)
	assert.Equal(t, "us-west", entry.Region)
	assert.Equal(t, int64(50), entry.SRTT_ms)
}

func TestProtoRoundtrip_PresenceState(t *testing.T) {
	// Test roundtrip: internal -> proto -> internal
	states := []PresenceState{
		PresenceStateConnected,
		PresenceStateRecentlySeen,
	}

	for _, originalState := range states {
		t.Run(originalState.String(), func(t *testing.T) {
			protoState := ConvertPresenceStateToProto(originalState)
			roundtrippedState := ConvertPresenceStateFromProto(protoState)
			assert.Equal(t, originalState, roundtrippedState)
		})
	}
}
