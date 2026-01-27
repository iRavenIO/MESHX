package gossip

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewAdminArtifactMessage(t *testing.T) {
	artifacts := [][]byte{
		[]byte("artifact1"),
		[]byte("artifact2"),
	}

	msg, err := NewAdminArtifactMessage(artifacts)
	require.NoError(t, err)
	assert.Equal(t, 2, msg.Count())
	assert.Equal(t, len("artifact1")+len("artifact2"), msg.Size())
}

func TestNewAdminArtifactMessage_Empty(t *testing.T) {
	_, err := NewAdminArtifactMessage([][]byte{})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "at least one artifact required")
}

func TestNewAdminArtifactMessage_TooMany(t *testing.T) {
	// Create 11 artifacts (exceeds MaxArtifactsPerMessage = 10)
	artifacts := make([][]byte, 11)
	for i := range artifacts {
		artifacts[i] = []byte("artifact")
	}

	_, err := NewAdminArtifactMessage(artifacts)
	assert.Error(t, err)
	assert.Equal(t, ErrTooManyArtifacts, err)
}

func TestNewAdminArtifactMessage_TooLarge(t *testing.T) {
	// Create a single artifact larger than 16KB
	largeArtifact := make([]byte, MaxArtifactMessageSize+1)
	artifacts := [][]byte{largeArtifact}

	_, err := NewAdminArtifactMessage(artifacts)
	assert.Error(t, err)
	assert.Equal(t, ErrMessageTooLarge, err)
}

func TestEncodeDecodeAdminArtifactMessage(t *testing.T) {
	original := &AdminArtifactMessage{
		Artifacts: [][]byte{
			[]byte("artifact1"),
			[]byte("artifact2"),
			[]byte("artifact3"),
		},
		TotalSize: len("artifact1") + len("artifact2") + len("artifact3"),
	}

	// Encode
	encoded, err := EncodeAdminArtifactMessage(original)
	require.NoError(t, err)
	assert.NotEmpty(t, encoded)

	// Decode
	decoded, err := DecodeAdminArtifactMessage(encoded)
	require.NoError(t, err)

	// Verify
	assert.Equal(t, original.Count(), decoded.Count())
	assert.Equal(t, original.Size(), decoded.Size())
	assert.Equal(t, original.Artifacts, decoded.Artifacts)
}

func TestEncodeAdminArtifactMessage_NilMessage(t *testing.T) {
	_, err := EncodeAdminArtifactMessage(nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "message cannot be nil")
}

func TestEncodeAdminArtifactMessage_NoArtifacts(t *testing.T) {
	msg := &AdminArtifactMessage{
		Artifacts: [][]byte{},
	}

	_, err := EncodeAdminArtifactMessage(msg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no artifacts to encode")
}

func TestEncodeAdminArtifactMessage_TooMany(t *testing.T) {
	artifacts := make([][]byte, 11)
	for i := range artifacts {
		artifacts[i] = []byte("artifact")
	}

	msg := &AdminArtifactMessage{Artifacts: artifacts}

	_, err := EncodeAdminArtifactMessage(msg)
	assert.Error(t, err)
	assert.Equal(t, ErrTooManyArtifacts, err)
}

func TestDecodeAdminArtifactMessage_Empty(t *testing.T) {
	_, err := DecodeAdminArtifactMessage([]byte{})
	assert.Error(t, err)
	assert.Equal(t, ErrInvalidArtifactMsg, err)
}

func TestDecodeAdminArtifactMessage_TooLarge(t *testing.T) {
	// Create data larger than MaxArtifactMessageSize
	largeData := make([]byte, MaxArtifactMessageSize+1)

	_, err := DecodeAdminArtifactMessage(largeData)
	assert.Error(t, err)
	assert.Equal(t, ErrMessageTooLarge, err)
}

func TestDecodeAdminArtifactMessage_ZeroCount(t *testing.T) {
	// Manually construct message with zero count
	data := []byte{0, 0, 0, 0} // count = 0

	_, err := DecodeAdminArtifactMessage(data)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "artifact count cannot be zero")
}

func TestDecodeAdminArtifactMessage_CountTooLarge(t *testing.T) {
	// Manually construct message with count > MaxArtifactsPerMessage
	data := []byte{0, 0, 0, 11} // count = 11

	_, err := DecodeAdminArtifactMessage(data)
	assert.Error(t, err)
	assert.Equal(t, ErrTooManyArtifacts, err)
}

func TestAdminArtifactMessage_AddArtifact(t *testing.T) {
	msg := &AdminArtifactMessage{
		Artifacts: [][]byte{
			[]byte("artifact1"),
		},
		TotalSize: len("artifact1"),
	}

	// Add another artifact
	err := msg.AddArtifact([]byte("artifact2"))
	require.NoError(t, err)

	assert.Equal(t, 2, msg.Count())
	assert.Equal(t, len("artifact1")+len("artifact2"), msg.Size())
}

func TestAdminArtifactMessage_AddArtifact_TooMany(t *testing.T) {
	// Create message with 10 artifacts (at limit)
	artifacts := make([][]byte, MaxArtifactsPerMessage)
	for i := range artifacts {
		artifacts[i] = []byte("artifact")
	}

	msg := &AdminArtifactMessage{
		Artifacts: artifacts,
		TotalSize: len("artifact") * MaxArtifactsPerMessage,
	}

	// Try to add one more
	err := msg.AddArtifact([]byte("extra"))
	assert.Error(t, err)
	assert.Equal(t, ErrTooManyArtifacts, err)
}

func TestAdminArtifactMessage_AddArtifact_TooLarge(t *testing.T) {
	msg := &AdminArtifactMessage{
		Artifacts: [][]byte{
			make([]byte, MaxArtifactMessageSize-100),
		},
		TotalSize: MaxArtifactMessageSize - 100,
	}

	// Try to add artifact that would exceed size limit
	err := msg.AddArtifact(make([]byte, 200))
	assert.Error(t, err)
	assert.Equal(t, ErrMessageTooLarge, err)
}

func TestEncodeDecodeAdminArtifactMessage_LargeArtifacts(t *testing.T) {
	// Create 5 artifacts of 3KB each (total 15KB, just under 16KB limit)
	artifacts := make([][]byte, 5)
	for i := range artifacts {
		artifacts[i] = make([]byte, 3*1024)
		// Fill with unique data
		for j := range artifacts[i] {
			artifacts[i][j] = byte((i*1000 + j) % 256)
		}
	}

	msg, err := NewAdminArtifactMessage(artifacts)
	require.NoError(t, err)

	// Encode
	encoded, err := EncodeAdminArtifactMessage(msg)
	require.NoError(t, err)

	// Decode
	decoded, err := DecodeAdminArtifactMessage(encoded)
	require.NoError(t, err)

	// Verify all artifacts match
	assert.Equal(t, len(artifacts), len(decoded.Artifacts))
	for i := range artifacts {
		assert.Equal(t, artifacts[i], decoded.Artifacts[i])
	}
}

func TestMessageType_AdminArtifact_String(t *testing.T) {
	assert.Equal(t, "AdminArtifact", MessageTypeAdminArtifact.String())
}

func BenchmarkEncodeAdminArtifactMessage(b *testing.B) {
	artifacts := [][]byte{
		make([]byte, 1024),
		make([]byte, 1024),
		make([]byte, 1024),
	}

	msg := &AdminArtifactMessage{
		Artifacts: artifacts,
		TotalSize: 3 * 1024,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = EncodeAdminArtifactMessage(msg)
	}
}

func BenchmarkDecodeAdminArtifactMessage(b *testing.B) {
	artifacts := [][]byte{
		make([]byte, 1024),
		make([]byte, 1024),
		make([]byte, 1024),
	}

	msg := &AdminArtifactMessage{
		Artifacts: artifacts,
		TotalSize: 3 * 1024,
	}

	encoded, _ := EncodeAdminArtifactMessage(msg)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = DecodeAdminArtifactMessage(encoded)
	}
}
