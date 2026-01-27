package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"
)

// AuditLog maintains a tamper-evident, append-only log of all admin actions.
// Each entry is hash-chained to the previous entry, providing integrity verification.
type AuditLog struct {
	entries    []*AuditEntry
	currentSeq uint64
	lastHash   [32]byte
}

// AuditEntry represents a single logged admin action.
type AuditEntry struct {
	Sequence     uint64        // Monotonically increasing sequence number
	Timestamp    time.Time     // When the action was logged
	ArtifactID   ArtifactID    // ID of the artifact (if applicable)
	ArtifactType ArtifactType  // Type of artifact
	AdminKeyID   KeyID         // Key that signed the artifact
	Action       string        // Human-readable action description
	PreviousHash [32]byte      // Hash of previous entry (chain integrity)
	EntryHash    [32]byte      // Hash of this entry
	Metadata     map[string]string // Optional metadata
}

// NewAuditLog creates a new audit log with a genesis entry.
func NewAuditLog() *AuditLog {
	genesis := &AuditEntry{
		Sequence:     0,
		Timestamp:    time.Now().UTC(),
		Action:       "AUDIT_LOG_CREATED",
		PreviousHash: [32]byte{}, // All zeros for genesis
		Metadata:     make(map[string]string),
	}
	genesis.EntryHash = computeEntryHash(genesis)

	return &AuditLog{
		entries:    []*AuditEntry{genesis},
		currentSeq: 0,
		lastHash:   genesis.EntryHash,
	}
}

// Append adds a new entry to the audit log.
// The entry is automatically chained to the previous entry.
func (al *AuditLog) Append(artifact *Artifact, adminKeyID KeyID, action string, metadata map[string]string) (*AuditEntry, error) {
	if artifact == nil {
		return nil, errors.New("artifact cannot be nil")
	}

	al.currentSeq++

	if metadata == nil {
		metadata = make(map[string]string)
	}

	entry := &AuditEntry{
		Sequence:     al.currentSeq,
		Timestamp:    time.Now().UTC(),
		ArtifactID:   artifact.ID(),
		ArtifactType: artifact.Type,
		AdminKeyID:   adminKeyID,
		Action:       action,
		PreviousHash: al.lastHash,
		Metadata:     metadata,
	}

	// Compute entry hash
	entry.EntryHash = computeEntryHash(entry)

	// Append to log
	al.entries = append(al.entries, entry)
	al.lastHash = entry.EntryHash

	return entry, nil
}

// AppendAction adds a non-artifact action to the audit log.
// Used for actions like key generation, log exports, etc.
func (al *AuditLog) AppendAction(action string, metadata map[string]string) (*AuditEntry, error) {
	al.currentSeq++

	if metadata == nil {
		metadata = make(map[string]string)
	}

	entry := &AuditEntry{
		Sequence:     al.currentSeq,
		Timestamp:    time.Now().UTC(),
		Action:       action,
		PreviousHash: al.lastHash,
		Metadata:     metadata,
	}

	// Compute entry hash
	entry.EntryHash = computeEntryHash(entry)

	// Append to log
	al.entries = append(al.entries, entry)
	al.lastHash = entry.EntryHash

	return entry, nil
}

// Verify verifies the integrity of the entire audit log.
// Returns an error if any hash chain link is broken.
func (al *AuditLog) Verify() error {
	if len(al.entries) == 0 {
		return errors.New("audit log is empty")
	}

	// Verify genesis entry
	genesis := al.entries[0]
	if genesis.Sequence != 0 {
		return fmt.Errorf("genesis entry has invalid sequence: %d", genesis.Sequence)
	}

	var previousHash [32]byte // All zeros for genesis

	for i, entry := range al.entries {
		// Verify sequence monotonicity
		if entry.Sequence != uint64(i) {
			return fmt.Errorf("entry %d has invalid sequence: expected %d, got %d",
				i, i, entry.Sequence)
		}

		// Verify hash chain
		if entry.PreviousHash != previousHash {
			return fmt.Errorf("entry %d has broken hash chain: expected previous hash %s, got %s",
				i, hex.EncodeToString(previousHash[:]), hex.EncodeToString(entry.PreviousHash[:]))
		}

		// Verify entry hash
		computedHash := computeEntryHash(entry)
		if entry.EntryHash != computedHash {
			return fmt.Errorf("entry %d has invalid hash: expected %s, got %s",
				i, hex.EncodeToString(computedHash[:]), hex.EncodeToString(entry.EntryHash[:]))
		}

		previousHash = entry.EntryHash
	}

	return nil
}

// GetEntries returns all audit entries.
func (al *AuditLog) GetEntries() []*AuditEntry {
	// Return a copy to prevent external modification
	entries := make([]*AuditEntry, len(al.entries))
	copy(entries, al.entries)
	return entries
}

// GetEntry returns the entry at the given sequence number.
func (al *AuditLog) GetEntry(sequence uint64) (*AuditEntry, error) {
	if sequence >= uint64(len(al.entries)) {
		return nil, fmt.Errorf("entry %d not found", sequence)
	}
	return al.entries[sequence], nil
}

// GetEntriesByType returns all entries for a given artifact type.
func (al *AuditLog) GetEntriesByType(artifactType ArtifactType) []*AuditEntry {
	var results []*AuditEntry
	for _, entry := range al.entries {
		if entry.ArtifactType == artifactType {
			results = append(results, entry)
		}
	}
	return results
}

// GetEntriesByKeyID returns all entries signed by a given admin key.
func (al *AuditLog) GetEntriesByKeyID(keyID KeyID) []*AuditEntry {
	var results []*AuditEntry
	for _, entry := range al.entries {
		if entry.AdminKeyID == keyID {
			results = append(results, entry)
		}
	}
	return results
}

// GetEntriesSince returns all entries after the given sequence number.
func (al *AuditLog) GetEntriesSince(sequence uint64) []*AuditEntry {
	var results []*AuditEntry
	for _, entry := range al.entries {
		if entry.Sequence > sequence {
			results = append(results, entry)
		}
	}
	return results
}

// Size returns the number of entries in the audit log.
func (al *AuditLog) Size() int {
	return len(al.entries)
}

// LatestSequence returns the sequence number of the latest entry.
func (al *AuditLog) LatestSequence() uint64 {
	return al.currentSeq
}

// LatestHash returns the hash of the latest entry.
func (al *AuditLog) LatestHash() [32]byte {
	return al.lastHash
}

// ExportHumanReadable exports the audit log in a human-readable format.
func (al *AuditLog) ExportHumanReadable() string {
	var buf bytes.Buffer

	buf.WriteString("MESHX AUDIT LOG\n")
	buf.WriteString("===============\n\n")
	buf.WriteString(fmt.Sprintf("Total Entries: %d\n", len(al.entries)))
	buf.WriteString(fmt.Sprintf("Latest Sequence: %d\n", al.currentSeq))
	buf.WriteString(fmt.Sprintf("Latest Hash: %s\n\n", hex.EncodeToString(al.lastHash[:])))

	for _, entry := range al.entries {
		buf.WriteString(fmt.Sprintf("--- Entry %d ---\n", entry.Sequence))
		buf.WriteString(fmt.Sprintf("Timestamp: %s\n", entry.Timestamp.Format(time.RFC3339)))
		buf.WriteString(fmt.Sprintf("Action: %s\n", entry.Action))

		if entry.ArtifactType != ArtifactTypeUnknown {
			buf.WriteString(fmt.Sprintf("Artifact Type: %s\n", entry.ArtifactType))
			buf.WriteString(fmt.Sprintf("Artifact ID: %s\n", entry.ArtifactID.String()))
			buf.WriteString(fmt.Sprintf("Admin Key ID: %s\n", entry.AdminKeyID.String()))
		}

		if len(entry.Metadata) > 0 {
			buf.WriteString("Metadata:\n")

			// Sort keys for deterministic output
			keys := make([]string, 0, len(entry.Metadata))
			for k := range entry.Metadata {
				keys = append(keys, k)
			}
			sort.Strings(keys)

			for _, k := range keys {
				buf.WriteString(fmt.Sprintf("  %s: %s\n", k, entry.Metadata[k]))
			}
		}

		buf.WriteString(fmt.Sprintf("Previous Hash: %s\n", hex.EncodeToString(entry.PreviousHash[:])))
		buf.WriteString(fmt.Sprintf("Entry Hash: %s\n\n", hex.EncodeToString(entry.EntryHash[:])))
	}

	return buf.String()
}

// computeEntryHash computes the hash of an audit entry.
// Hash = SHA256(Sequence || Timestamp || ArtifactID || ArtifactType || AdminKeyID || Action || PreviousHash || Metadata)
func computeEntryHash(entry *AuditEntry) [32]byte {
	buf := new(bytes.Buffer)

	// Sequence (8 bytes)
	seqBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(seqBytes, entry.Sequence)
	buf.Write(seqBytes)

	// Timestamp (8 bytes, Unix seconds)
	timestampBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(timestampBytes, uint64(entry.Timestamp.Unix()))
	buf.Write(timestampBytes)

	// ArtifactID (32 bytes)
	buf.Write(entry.ArtifactID[:])

	// ArtifactType (1 byte)
	buf.WriteByte(byte(entry.ArtifactType))

	// AdminKeyID (8 bytes)
	buf.Write(entry.AdminKeyID[:])

	// Action (length-prefixed string)
	actionLenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(actionLenBytes, uint32(len(entry.Action)))
	buf.Write(actionLenBytes)
	buf.WriteString(entry.Action)

	// PreviousHash (32 bytes)
	buf.Write(entry.PreviousHash[:])

	// Metadata (sorted keys for determinism)
	if len(entry.Metadata) > 0 {
		keys := make([]string, 0, len(entry.Metadata))
		for k := range entry.Metadata {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			v := entry.Metadata[k]
			// Key
			keyLenBytes := make([]byte, 4)
			binary.BigEndian.PutUint32(keyLenBytes, uint32(len(k)))
			buf.Write(keyLenBytes)
			buf.WriteString(k)

			// Value
			valLenBytes := make([]byte, 4)
			binary.BigEndian.PutUint32(valLenBytes, uint32(len(v)))
			buf.Write(valLenBytes)
			buf.WriteString(v)
		}
	}

	return sha256.Sum256(buf.Bytes())
}

// SerializeAuditLog serializes the entire audit log to bytes.
func SerializeAuditLog(al *AuditLog) ([]byte, error) {
	buf := new(bytes.Buffer)

	// Number of entries (4 bytes)
	entryCountBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(entryCountBytes, uint32(len(al.entries)))
	buf.Write(entryCountBytes)

	// Serialize each entry
	for _, entry := range al.entries {
		entryBytes, err := serializeAuditEntry(entry)
		if err != nil {
			return nil, fmt.Errorf("failed to serialize entry %d: %w", entry.Sequence, err)
		}

		// Entry length (4 bytes)
		entryLenBytes := make([]byte, 4)
		binary.BigEndian.PutUint32(entryLenBytes, uint32(len(entryBytes)))
		buf.Write(entryLenBytes)

		// Entry data
		buf.Write(entryBytes)
	}

	return buf.Bytes(), nil
}

// serializeAuditEntry serializes a single audit entry.
func serializeAuditEntry(entry *AuditEntry) ([]byte, error) {
	buf := new(bytes.Buffer)

	// Sequence (8 bytes)
	seqBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(seqBytes, entry.Sequence)
	buf.Write(seqBytes)

	// Timestamp (8 bytes)
	timestampBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(timestampBytes, uint64(entry.Timestamp.Unix()))
	buf.Write(timestampBytes)

	// ArtifactID (32 bytes)
	buf.Write(entry.ArtifactID[:])

	// ArtifactType (1 byte)
	buf.WriteByte(byte(entry.ArtifactType))

	// AdminKeyID (8 bytes)
	buf.Write(entry.AdminKeyID[:])

	// Action
	if err := writeString(buf, entry.Action); err != nil {
		return nil, err
	}

	// PreviousHash (32 bytes)
	buf.Write(entry.PreviousHash[:])

	// EntryHash (32 bytes)
	buf.Write(entry.EntryHash[:])

	// Metadata count (4 bytes)
	metadataCountBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(metadataCountBytes, uint32(len(entry.Metadata)))
	buf.Write(metadataCountBytes)

	// Metadata (sorted for determinism)
	if len(entry.Metadata) > 0 {
		keys := make([]string, 0, len(entry.Metadata))
		for k := range entry.Metadata {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			if err := writeString(buf, k); err != nil {
				return nil, err
			}
			if err := writeString(buf, entry.Metadata[k]); err != nil {
				return nil, err
			}
		}
	}

	return buf.Bytes(), nil
}
