package core

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestArtifact_CanonicalEncoding_Determinism(t *testing.T) {
	admin, _ := GenerateAdminKey()
	payload := []byte("test payload")

	// Create artifact with fixed timestamp
	timestamp := time.Date(2026, 1, 27, 12, 0, 0, 0, time.UTC)
	artifact := &Artifact{
		Type:      ArtifactTypeAddNode,
		Epoch:     42,
		Timestamp: timestamp,
		Payload:   payload,
	}
	artifact.Sign(admin)

	// Canonical encoding should be deterministic
	encoding1 := artifact.CanonicalEncoding()
	encoding2 := artifact.CanonicalEncoding()
	assert.Equal(t, encoding1, encoding2)

	// Create identical artifact
	artifact2 := &Artifact{
		Type:      ArtifactTypeAddNode,
		Epoch:     42,
		Timestamp: timestamp,
		Payload:   payload,
	}
	artifact2.Sign(admin)

	encoding3 := artifact2.CanonicalEncoding()
	assert.Equal(t, encoding1, encoding3)
}

func TestArtifact_CanonicalEncoding_SignatureNotIncluded(t *testing.T) {
	admin, _ := GenerateAdminKey()
	payload := []byte("test payload")
	timestamp := time.Date(2026, 1, 27, 12, 0, 0, 0, time.UTC)

	artifact := &Artifact{
		Type:      ArtifactTypeAddNode,
		Epoch:     42,
		Timestamp: timestamp,
		Payload:   payload,
	}

	// Encoding before signing
	encodingBefore := artifact.CanonicalEncoding()

	// Sign
	artifact.Sign(admin)

	// Encoding after signing (should be identical)
	encodingAfter := artifact.CanonicalEncoding()

	assert.Equal(t, encodingBefore, encodingAfter,
		"Canonical encoding should not include signature")
}

func TestComputeArtifactID_Determinism(t *testing.T) {
	admin, _ := GenerateAdminKey()
	payload := []byte("test payload")
	timestamp := time.Date(2026, 1, 27, 12, 0, 0, 0, time.UTC)

	artifact := &Artifact{
		Type:      ArtifactTypeAddNode,
		Epoch:     42,
		Timestamp: timestamp,
		Payload:   payload,
	}
	artifact.Sign(admin)

	// ID should be deterministic
	id1 := ComputeArtifactID(artifact)
	id2 := ComputeArtifactID(artifact)
	assert.Equal(t, id1, id2)

	// ID should match artifact.ID()
	id3 := artifact.ID()
	assert.Equal(t, id1, id3)
}

func TestComputeArtifactID_Uniqueness(t *testing.T) {
	admin, _ := GenerateAdminKey()
	timestamp := time.Date(2026, 1, 27, 12, 0, 0, 0, time.UTC)

	artifact1 := &Artifact{
		Type:      ArtifactTypeAddNode,
		Epoch:     42,
		Timestamp: timestamp,
		Payload:   []byte("payload1"),
	}
	artifact1.Sign(admin)

	artifact2 := &Artifact{
		Type:      ArtifactTypeAddNode,
		Epoch:     42,
		Timestamp: timestamp,
		Payload:   []byte("payload2"),
	}
	artifact2.Sign(admin)

	// Different payloads → different IDs
	id1 := artifact1.ID()
	id2 := artifact2.ID()
	assert.NotEqual(t, id1, id2)
}

func TestSerializeDeserializeArtifact(t *testing.T) {
	admin, _ := GenerateAdminKey()
	payload := []byte("test payload")

	original := NewArtifact(ArtifactTypeRevokeNode, 123, payload)
	original.Sign(admin)

	// Serialize
	serialized, err := SerializeArtifact(original)
	require.NoError(t, err)
	assert.NotEmpty(t, serialized)

	// Deserialize
	deserialized, err := DeserializeArtifact(serialized)
	require.NoError(t, err)

	// Verify match
	assert.Equal(t, original.Type, deserialized.Type)
	assert.Equal(t, original.Epoch, deserialized.Epoch)
	assert.Equal(t, original.Timestamp.Unix(), deserialized.Timestamp.Unix())
	assert.Equal(t, original.Payload, deserialized.Payload)
	assert.Equal(t, original.Signature, deserialized.Signature)

	// Verify signature still valid
	err = deserialized.Verify(admin.PublicOnly())
	require.NoError(t, err)

	// IDs should match
	assert.Equal(t, original.ID(), deserialized.ID())
}

func TestSerializeDeserializeArtifact_AllTypes(t *testing.T) {
	admin, _ := GenerateAdminKey()

	types := []ArtifactType{
		ArtifactTypeAddNode,
		ArtifactTypeRevokeNode,
		ArtifactTypeUpdatePolicy,
		ArtifactTypeBootstrapBundle,
		ArtifactTypeKeyRotation,
		ArtifactTypeEmergencyFreeze,
	}

	for _, artifactType := range types {
		t.Run(artifactType.String(), func(t *testing.T) {
			artifact := NewArtifact(artifactType, 1, []byte("payload"))
			artifact.Sign(admin)

			serialized, err := SerializeArtifact(artifact)
			require.NoError(t, err)

			deserialized, err := DeserializeArtifact(serialized)
			require.NoError(t, err)

			assert.Equal(t, artifact.Type, deserialized.Type)
			assert.Equal(t, artifact.ID(), deserialized.ID())
		})
	}
}

func TestArtifactID_String(t *testing.T) {
	admin, _ := GenerateAdminKey()
	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact.Sign(admin)

	id := artifact.ID()
	idStr := id.String()

	// Should be 64 hex characters (32 bytes)
	assert.Equal(t, 64, len(idStr))

	// Should be valid hex
	for _, c := range idStr {
		assert.True(t, (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'),
			"Character %c is not valid hex", c)
	}
}

func TestEncodeDecodeHelpers_String(t *testing.T) {
	tests := []string{
		"",
		"short",
		"longer string with spaces and punctuation!",
		"unicode: 你好世界 🌍",
	}

	for _, original := range tests {
		t.Run(original, func(t *testing.T) {
			buf := new(bytes.Buffer)
			err := writeString(buf, original)
			require.NoError(t, err)

			reader := bytes.NewReader(buf.Bytes())
			decoded, err := readString(reader)
			require.NoError(t, err)

			assert.Equal(t, original, decoded)
		})
	}
}

func TestEncodeDecodeHelpers_Bytes(t *testing.T) {
	tests := [][]byte{
		{},
		{0x01, 0x02, 0x03},
		{0xFF, 0xFE, 0xFD, 0xFC},
		make([]byte, 1024), // Large payload
	}

	for i, original := range tests {
		t.Run(fmt.Sprintf("test_%d", i), func(t *testing.T) {
			buf := new(bytes.Buffer)
			err := writeBytes(buf, original)
			require.NoError(t, err)

			reader := bytes.NewReader(buf.Bytes())
			decoded, err := readBytes(reader)
			require.NoError(t, err)

			assert.Equal(t, original, decoded)
		})
	}
}

func TestReadString_LengthLimit(t *testing.T) {
	// Create a string that claims to be too large
	buf := new(bytes.Buffer)

	// Write length: 2MB (exceeds 1MB limit)
	lenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBytes, 2*1024*1024)
	buf.Write(lenBytes)

	reader := bytes.NewReader(buf.Bytes())
	_, err := readString(reader)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "string length too large")
}

func TestReadBytes_LengthLimit(t *testing.T) {
	// Create bytes that claim to be too large
	buf := new(bytes.Buffer)

	// Write length: 20MB (exceeds 10MB limit)
	lenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBytes, 20*1024*1024)
	buf.Write(lenBytes)

	reader := bytes.NewReader(buf.Bytes())
	_, err := readBytes(reader)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "bytes length too large")
}

func BenchmarkCanonicalEncoding(b *testing.B) {
	admin, _ := GenerateAdminKey()
	payload := make([]byte, 1024)
	artifact := NewArtifact(ArtifactTypeAddNode, 1, payload)
	artifact.Sign(admin)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = artifact.CanonicalEncoding()
	}
}

func BenchmarkComputeArtifactID(b *testing.B) {
	admin, _ := GenerateAdminKey()
	payload := make([]byte, 1024)
	artifact := NewArtifact(ArtifactTypeAddNode, 1, payload)
	artifact.Sign(admin)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ComputeArtifactID(artifact)
	}
}

func BenchmarkSerializeArtifact(b *testing.B) {
	admin, _ := GenerateAdminKey()
	payload := make([]byte, 1024)
	artifact := NewArtifact(ArtifactTypeAddNode, 1, payload)
	artifact.Sign(admin)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = SerializeArtifact(artifact)
	}
}

func BenchmarkDeserializeArtifact(b *testing.B) {
	admin, _ := GenerateAdminKey()
	payload := make([]byte, 1024)
	artifact := NewArtifact(ArtifactTypeAddNode, 1, payload)
	artifact.Sign(admin)
	serialized, _ := SerializeArtifact(artifact)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = DeserializeArtifact(serialized)
	}
}
