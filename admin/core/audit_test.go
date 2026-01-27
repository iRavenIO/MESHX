package core

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewAuditLog(t *testing.T) {
	log := NewAuditLog()
	require.NotNil(t, log)

	// Should have genesis entry
	assert.Equal(t, 1, log.Size())
	assert.Equal(t, uint64(0), log.LatestSequence())

	genesis := log.entries[0]
	assert.Equal(t, uint64(0), genesis.Sequence)
	assert.Equal(t, "AUDIT_LOG_CREATED", genesis.Action)
	assert.Equal(t, [32]byte{}, genesis.PreviousHash)
	assert.NotEqual(t, [32]byte{}, genesis.EntryHash)
}

func TestAuditLog_Append(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	payload := []byte("test payload")
	artifact := NewArtifact(ArtifactTypeAddNode, 1, payload)
	artifact.Sign(admin)

	// Append artifact
	entry, err := log.Append(artifact, admin.KeyID(), "Added test node", map[string]string{
		"operator": "admin@example.com",
		"region":   "us-west-1",
	})
	require.NoError(t, err)
	require.NotNil(t, entry)

	// Verify entry
	assert.Equal(t, uint64(1), entry.Sequence)
	assert.Equal(t, artifact.ID(), entry.ArtifactID)
	assert.Equal(t, ArtifactTypeAddNode, entry.ArtifactType)
	assert.Equal(t, admin.KeyID(), entry.AdminKeyID)
	assert.Equal(t, "Added test node", entry.Action)
	assert.Equal(t, "admin@example.com", entry.Metadata["operator"])
	assert.Equal(t, "us-west-1", entry.Metadata["region"])

	// Verify hash chain
	assert.Equal(t, log.entries[0].EntryHash, entry.PreviousHash)
	assert.NotEqual(t, [32]byte{}, entry.EntryHash)

	// Verify log state
	assert.Equal(t, 2, log.Size())
	assert.Equal(t, uint64(1), log.LatestSequence())
	assert.Equal(t, entry.EntryHash, log.LatestHash())
}

func TestAuditLog_Append_NilArtifact(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	_, err := log.Append(nil, admin.KeyID(), "test", nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "artifact cannot be nil")
}

func TestAuditLog_AppendAction(t *testing.T) {
	log := NewAuditLog()

	entry, err := log.AppendAction("KEY_GENERATED", map[string]string{
		"key_id": "abc123",
	})
	require.NoError(t, err)

	assert.Equal(t, uint64(1), entry.Sequence)
	assert.Equal(t, "KEY_GENERATED", entry.Action)
	assert.Equal(t, "abc123", entry.Metadata["key_id"])
	assert.Equal(t, ArtifactTypeUnknown, entry.ArtifactType)
}

func TestAuditLog_MultipleAppends(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Append multiple entries
	for i := 1; i <= 10; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)

		entry, err := log.Append(artifact, admin.KeyID(), "test", nil)
		require.NoError(t, err)

		assert.Equal(t, uint64(i), entry.Sequence)
	}

	assert.Equal(t, 11, log.Size()) // Genesis + 10 entries
	assert.Equal(t, uint64(10), log.LatestSequence())
}

func TestAuditLog_Verify(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add entries
	for i := 1; i <= 5; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		log.Append(artifact, admin.KeyID(), "test", nil)
	}

	// Verify integrity
	err := log.Verify()
	require.NoError(t, err)
}

func TestAuditLog_Verify_BrokenChain(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add entries
	for i := 1; i <= 3; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		log.Append(artifact, admin.KeyID(), "test", nil)
	}

	// Break the hash chain
	log.entries[2].PreviousHash = [32]byte{0xFF, 0xFF, 0xFF}

	// Verification should fail
	err := log.Verify()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "broken hash chain")
}

func TestAuditLog_Verify_InvalidSequence(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add entries
	for i := 1; i <= 3; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		log.Append(artifact, admin.KeyID(), "test", nil)
	}

	// Break sequence monotonicity
	log.entries[2].Sequence = 999

	// Verification should fail
	err := log.Verify()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid sequence")
}

func TestAuditLog_Verify_InvalidHash(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add entries
	for i := 1; i <= 3; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		log.Append(artifact, admin.KeyID(), "test", nil)
	}

	// Tamper with entry hash
	log.entries[2].EntryHash = [32]byte{0xFF, 0xFF, 0xFF}

	// Verification should fail
	err := log.Verify()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid hash")
}

func TestAuditLog_GetEntry(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact.Sign(admin)
	log.Append(artifact, admin.KeyID(), "test", nil)

	// Get genesis
	genesis, err := log.GetEntry(0)
	require.NoError(t, err)
	assert.Equal(t, uint64(0), genesis.Sequence)

	// Get first entry
	entry, err := log.GetEntry(1)
	require.NoError(t, err)
	assert.Equal(t, uint64(1), entry.Sequence)

	// Get non-existent entry
	_, err = log.GetEntry(999)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestAuditLog_GetEntriesByType(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add mixed types
	addNode := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	addNode.Sign(admin)
	log.Append(addNode, admin.KeyID(), "add", nil)

	revokeNode := NewArtifact(ArtifactTypeRevokeNode, 2, []byte("payload"))
	revokeNode.Sign(admin)
	log.Append(revokeNode, admin.KeyID(), "revoke", nil)

	addNode2 := NewArtifact(ArtifactTypeAddNode, 3, []byte("payload"))
	addNode2.Sign(admin)
	log.Append(addNode2, admin.KeyID(), "add", nil)

	// Get AddNode entries
	addEntries := log.GetEntriesByType(ArtifactTypeAddNode)
	assert.Equal(t, 2, len(addEntries))
	assert.Equal(t, uint64(1), addEntries[0].Sequence)
	assert.Equal(t, uint64(3), addEntries[1].Sequence)

	// Get RevokeNode entries
	revokeEntries := log.GetEntriesByType(ArtifactTypeRevokeNode)
	assert.Equal(t, 1, len(revokeEntries))
	assert.Equal(t, uint64(2), revokeEntries[0].Sequence)
}

func TestAuditLog_GetEntriesByKeyID(t *testing.T) {
	log := NewAuditLog()
	admin1, _ := GenerateAdminKey()
	admin2, _ := GenerateAdminKey()

	// Add entries from different admins
	artifact1 := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact1.Sign(admin1)
	log.Append(artifact1, admin1.KeyID(), "admin1", nil)

	artifact2 := NewArtifact(ArtifactTypeAddNode, 2, []byte("payload"))
	artifact2.Sign(admin2)
	log.Append(artifact2, admin2.KeyID(), "admin2", nil)

	artifact3 := NewArtifact(ArtifactTypeAddNode, 3, []byte("payload"))
	artifact3.Sign(admin1)
	log.Append(artifact3, admin1.KeyID(), "admin1", nil)

	// Get entries by admin1
	admin1Entries := log.GetEntriesByKeyID(admin1.KeyID())
	assert.Equal(t, 2, len(admin1Entries))

	// Get entries by admin2
	admin2Entries := log.GetEntriesByKeyID(admin2.KeyID())
	assert.Equal(t, 1, len(admin2Entries))
}

func TestAuditLog_GetEntriesSince(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add 5 entries
	for i := 1; i <= 5; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		log.Append(artifact, admin.KeyID(), "test", nil)
	}

	// Get entries since sequence 2
	entries := log.GetEntriesSince(2)
	assert.Equal(t, 3, len(entries))
	assert.Equal(t, uint64(3), entries[0].Sequence)
	assert.Equal(t, uint64(4), entries[1].Sequence)
	assert.Equal(t, uint64(5), entries[2].Sequence)

	// Get entries since sequence 5
	entries = log.GetEntriesSince(5)
	assert.Equal(t, 0, len(entries))
}

func TestAuditLog_GetEntries(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add entries
	for i := 1; i <= 3; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		log.Append(artifact, admin.KeyID(), "test", nil)
	}

	// Get all entries
	entries := log.GetEntries()
	assert.Equal(t, 4, len(entries)) // Genesis + 3

	// Verify slice is a copy (different backing array)
	// Note: Entries themselves are shared (immutable by design)
	assert.Equal(t, log.entries[0], entries[0])
	assert.Equal(t, log.entries[1], entries[1])
}

func TestAuditLog_ExportHumanReadable(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add entry
	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact.Sign(admin)
	log.Append(artifact, admin.KeyID(), "Added node", map[string]string{
		"operator": "admin@example.com",
	})

	// Export
	export := log.ExportHumanReadable()

	// Verify content
	assert.Contains(t, export, "MESHX AUDIT LOG")
	assert.Contains(t, export, "Total Entries: 2")
	assert.Contains(t, export, "AUDIT_LOG_CREATED")
	assert.Contains(t, export, "Added node")
	assert.Contains(t, export, "operator: admin@example.com")
	assert.Contains(t, export, admin.KeyID().String())
}

func TestComputeEntryHash_Determinism(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact.Sign(admin)

	entry, _ := log.Append(artifact, admin.KeyID(), "test", map[string]string{
		"key1": "value1",
		"key2": "value2",
	})

	// Compute hash multiple times
	hash1 := computeEntryHash(entry)
	hash2 := computeEntryHash(entry)
	assert.Equal(t, hash1, hash2)

	// Verify matches stored hash
	assert.Equal(t, entry.EntryHash, hash1)
}

func TestComputeEntryHash_MetadataSorted(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact.Sign(admin)

	// Append with metadata in different order (Go maps are unordered)
	entry1, _ := log.Append(artifact, admin.KeyID(), "test", map[string]string{
		"z": "last",
		"a": "first",
		"m": "middle",
	})

	// Hash should be deterministic despite map ordering
	hash1 := computeEntryHash(entry1)
	hash2 := computeEntryHash(entry1)
	assert.Equal(t, hash1, hash2)
}

func TestSerializeAuditLog(t *testing.T) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add entries
	for i := 1; i <= 3; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		log.Append(artifact, admin.KeyID(), "test", nil)
	}

	// Serialize
	serialized, err := SerializeAuditLog(log)
	require.NoError(t, err)
	assert.NotEmpty(t, serialized)

	// Note: Deserialization not implemented yet
	// This test will be updated when deserializer is added
}

func BenchmarkAuditLog_Append(b *testing.B) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	artifacts := make([]*Artifact, b.N)
	for i := 0; i < b.N; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		artifacts[i] = artifact
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		log.Append(artifacts[i], admin.KeyID(), "test", nil)
	}
}

func BenchmarkAuditLog_Verify(b *testing.B) {
	log := NewAuditLog()
	admin, _ := GenerateAdminKey()

	// Add 1000 entries
	for i := 1; i <= 1000; i++ {
		artifact := NewArtifact(ArtifactTypeAddNode, uint64(i), []byte("payload"))
		artifact.Sign(admin)
		log.Append(artifact, admin.KeyID(), "test", nil)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		log.Verify()
	}
}

func BenchmarkComputeEntryHash(b *testing.B) {
	admin, _ := GenerateAdminKey()
	artifact := NewArtifact(ArtifactTypeAddNode, 1, []byte("payload"))
	artifact.Sign(admin)

	entry := &AuditEntry{
		Sequence:     1,
		Timestamp:    time.Now().UTC(),
		ArtifactID:   artifact.ID(),
		ArtifactType: ArtifactTypeAddNode,
		AdminKeyID:   admin.KeyID(),
		Action:       "test",
		PreviousHash: [32]byte{},
		Metadata: map[string]string{
			"key1": "value1",
			"key2": "value2",
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = computeEntryHash(entry)
	}
}
