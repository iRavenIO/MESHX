package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"time"
)

// CanonicalEncoding returns the deterministic canonical encoding of an artifact.
// This is used for signature generation and verification.
//
// Format (all big-endian):
//   - Type (1 byte)
//   - Epoch (8 bytes)
//   - Timestamp (8 bytes, Unix seconds)
//   - PayloadLength (4 bytes)
//   - Payload (variable)
//
// Signature is NOT included in canonical encoding.
func (a *Artifact) CanonicalEncoding() []byte {
	buf := new(bytes.Buffer)

	// Type (1 byte)
	buf.WriteByte(byte(a.Type))

	// Epoch (8 bytes, big-endian)
	epochBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(epochBytes, a.Epoch)
	buf.Write(epochBytes)

	// Timestamp (8 bytes, Unix seconds)
	timestampBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(timestampBytes, uint64(a.Timestamp.Unix()))
	buf.Write(timestampBytes)

	// Payload length (4 bytes)
	payloadLenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(payloadLenBytes, uint32(len(a.Payload)))
	buf.Write(payloadLenBytes)

	// Payload
	buf.Write(a.Payload)

	return buf.Bytes()
}

// ComputeArtifactID computes the unique identifier for an artifact.
// ID = SHA256(canonical_encoding)
func ComputeArtifactID(a *Artifact) ArtifactID {
	canonical := a.CanonicalEncoding()
	hash := sha256.Sum256(canonical)
	return ArtifactID(hash)
}

// EncodeAddNodePayload encodes an AddNodePayload to bytes.
// Uses simple deterministic encoding.
func EncodeAddNodePayload(p *AddNodePayload) ([]byte, error) {
	buf := new(bytes.Buffer)

	// NodeID (32 bytes)
	buf.Write(p.NodeID[:])

	// PublicKey (32 bytes)
	buf.Write(p.PublicKey)

	// Role (1 byte)
	buf.WriteByte(byte(p.Role))

	// RegionTag (length-prefixed string)
	if err := writeString(buf, p.RegionTag); err != nil {
		return nil, err
	}

	// ASNTag (length-prefixed string)
	if err := writeString(buf, p.ASNTag); err != nil {
		return nil, err
	}

	// MaxBandwidth (8 bytes)
	bandwidthBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(bandwidthBytes, p.MaxBandwidth)
	buf.Write(bandwidthBytes)

	// Notes (length-prefixed string)
	if err := writeString(buf, p.Notes); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// DecodeAddNodePayload decodes an AddNodePayload from bytes.
func DecodeAddNodePayload(data []byte) (*AddNodePayload, error) {
	buf := bytes.NewReader(data)
	p := &AddNodePayload{}

	// NodeID (32 bytes)
	if _, err := buf.Read(p.NodeID[:]); err != nil {
		return nil, fmt.Errorf("failed to read NodeID: %w", err)
	}

	// PublicKey (32 bytes)
	publicKeyBytes := make([]byte, 32)
	if _, err := buf.Read(publicKeyBytes); err != nil {
		return nil, fmt.Errorf("failed to read PublicKey: %w", err)
	}
	p.PublicKey = publicKeyBytes

	// Role (1 byte)
	roleByte, err := buf.ReadByte()
	if err != nil {
		return nil, fmt.Errorf("failed to read Role: %w", err)
	}
	p.Role = NodeRole(roleByte)

	// RegionTag
	p.RegionTag, err = readString(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to read RegionTag: %w", err)
	}

	// ASNTag
	p.ASNTag, err = readString(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to read ASNTag: %w", err)
	}

	// MaxBandwidth (8 bytes)
	bandwidthBytes := make([]byte, 8)
	if _, err := buf.Read(bandwidthBytes); err != nil {
		return nil, fmt.Errorf("failed to read MaxBandwidth: %w", err)
	}
	p.MaxBandwidth = binary.BigEndian.Uint64(bandwidthBytes)

	// Notes
	p.Notes, err = readString(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to read Notes: %w", err)
	}

	return p, nil
}

// EncodeRevokeNodePayload encodes a RevokeNodePayload to bytes.
func EncodeRevokeNodePayload(p *RevokeNodePayload) ([]byte, error) {
	buf := new(bytes.Buffer)

	// NodeID (32 bytes)
	buf.Write(p.NodeID[:])

	// Reason (length-prefixed string)
	if err := writeString(buf, p.Reason); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// DecodeRevokeNodePayload decodes a RevokeNodePayload from bytes.
func DecodeRevokeNodePayload(data []byte) (*RevokeNodePayload, error) {
	buf := bytes.NewReader(data)
	p := &RevokeNodePayload{}

	// NodeID (32 bytes)
	if _, err := buf.Read(p.NodeID[:]); err != nil {
		return nil, fmt.Errorf("failed to read NodeID: %w", err)
	}

	// Reason
	reason, err := readString(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to read Reason: %w", err)
	}
	p.Reason = reason

	return p, nil
}

// EncodeUpdatePolicyPayload encodes an UpdatePolicyPayload to bytes.
func EncodeUpdatePolicyPayload(p *UpdatePolicyPayload) ([]byte, error) {
	buf := new(bytes.Buffer)

	// PolicyKey (length-prefixed string)
	if err := writeString(buf, p.PolicyKey); err != nil {
		return nil, err
	}

	// PolicyValue (length-prefixed bytes)
	if err := writeBytes(buf, p.PolicyValue); err != nil {
		return nil, err
	}

	// Description (length-prefixed string)
	if err := writeString(buf, p.Description); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// DecodeUpdatePolicyPayload decodes an UpdatePolicyPayload from bytes.
func DecodeUpdatePolicyPayload(data []byte) (*UpdatePolicyPayload, error) {
	buf := bytes.NewReader(data)
	p := &UpdatePolicyPayload{}

	// PolicyKey
	policyKey, err := readString(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to read PolicyKey: %w", err)
	}
	p.PolicyKey = policyKey

	// PolicyValue
	p.PolicyValue, err = readBytes(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to read PolicyValue: %w", err)
	}

	// Description
	p.Description, err = readString(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to read Description: %w", err)
	}

	return p, nil
}

// EncodeBootstrapBundlePayload encodes a BootstrapBundlePayload to bytes.
// Format version 2 includes algorithm byte and variable-length admin key.
func EncodeBootstrapBundlePayload(p *BootstrapBundlePayload) ([]byte, error) {
	buf := new(bytes.Buffer)

	// Number of seed nodes (4 bytes)
	seedCountBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(seedCountBytes, uint32(len(p.SeedNodes)))
	buf.Write(seedCountBytes)

	// Seed nodes (deterministic order - sorted by NodeID)
	sortedSeeds := make([]SeedNodeDescriptor, len(p.SeedNodes))
	copy(sortedSeeds, p.SeedNodes)
	sort.Slice(sortedSeeds, func(i, j int) bool {
		return bytes.Compare(sortedSeeds[i].NodeID[:], sortedSeeds[j].NodeID[:]) < 0
	})

	for _, seed := range sortedSeeds {
		// NodeID (32 bytes)
		buf.Write(seed.NodeID[:])

		// PublicKey (32 bytes) - node keys remain Ed25519
		buf.Write(seed.PublicKey)

		// RegionTag
		if err := writeString(buf, seed.RegionTag); err != nil {
			return nil, err
		}

		// ASNTag
		if err := writeString(buf, seed.ASNTag); err != nil {
			return nil, err
		}

		// Endpoints count (4 bytes)
		endpointCountBytes := make([]byte, 4)
		binary.BigEndian.PutUint32(endpointCountBytes, uint32(len(seed.Endpoints)))
		buf.Write(endpointCountBytes)

		// Endpoints (sorted for determinism)
		sortedEndpoints := make([]string, len(seed.Endpoints))
		copy(sortedEndpoints, seed.Endpoints)
		sort.Strings(sortedEndpoints)

		for _, endpoint := range sortedEndpoints {
			if err := writeString(buf, endpoint); err != nil {
				return nil, err
			}
		}
	}

	// Admin key algorithm (1 byte)
	buf.WriteByte(byte(p.AdminKeyAlgorithm))

	// Admin key (length-prefixed for variable-length support)
	if err := writeBytes(buf, p.AdminKey); err != nil {
		return nil, err
	}

	// NetworkID (32 bytes)
	buf.Write(p.NetworkID[:])

	// Version (4 bytes) - use version 2 to indicate new format
	version := p.Version
	if version < 2 {
		version = 2 // Force version 2 for new format
	}
	versionBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(versionBytes, version)
	buf.Write(versionBytes)

	return buf.Bytes(), nil
}

// DecodeBootstrapBundlePayload decodes a BootstrapBundlePayload from bytes.
// Supports both legacy format (version 1, Ed25519 only) and new format (version 2+).
func DecodeBootstrapBundlePayload(data []byte) (*BootstrapBundlePayload, error) {
	buf := bytes.NewReader(data)
	p := &BootstrapBundlePayload{}

	// Number of seed nodes (4 bytes)
	seedCountBytes := make([]byte, 4)
	if _, err := buf.Read(seedCountBytes); err != nil {
		return nil, fmt.Errorf("failed to read seed count: %w", err)
	}
	seedCount := binary.BigEndian.Uint32(seedCountBytes)

	// Read seed nodes
	p.SeedNodes = make([]SeedNodeDescriptor, seedCount)
	for i := uint32(0); i < seedCount; i++ {
		seed := &p.SeedNodes[i]

		// NodeID (32 bytes)
		if _, err := buf.Read(seed.NodeID[:]); err != nil {
			return nil, fmt.Errorf("failed to read seed node ID: %w", err)
		}

		// PublicKey (32 bytes)
		publicKeyBytes := make([]byte, 32)
		if _, err := buf.Read(publicKeyBytes); err != nil {
			return nil, fmt.Errorf("failed to read seed public key: %w", err)
		}
		seed.PublicKey = publicKeyBytes

		// RegionTag
		var err error
		seed.RegionTag, err = readString(buf)
		if err != nil {
			return nil, fmt.Errorf("failed to read region tag: %w", err)
		}

		// ASNTag
		seed.ASNTag, err = readString(buf)
		if err != nil {
			return nil, fmt.Errorf("failed to read ASN tag: %w", err)
		}

		// Endpoints count
		endpointCountBytes := make([]byte, 4)
		if _, err := buf.Read(endpointCountBytes); err != nil {
			return nil, fmt.Errorf("failed to read endpoint count: %w", err)
		}
		endpointCount := binary.BigEndian.Uint32(endpointCountBytes)

		// Endpoints
		seed.Endpoints = make([]string, endpointCount)
		for j := uint32(0); j < endpointCount; j++ {
			seed.Endpoints[j], err = readString(buf)
			if err != nil {
				return nil, fmt.Errorf("failed to read endpoint: %w", err)
			}
		}
	}

	// Check remaining bytes to determine format
	remaining := buf.Len()

	// Legacy format (version 1): 32 (AdminKey) + 32 (NetworkID) + 4 (Version) = 68 bytes
	// New format (version 2+): 1 (Algorithm) + 4 (KeyLen) + Key + 32 (NetworkID) + 4 (Version)
	if remaining == 68 {
		// Legacy format - Ed25519 admin key
		adminKeyBytes := make([]byte, 32)
		if _, err := buf.Read(adminKeyBytes); err != nil {
			return nil, fmt.Errorf("failed to read admin key: %w", err)
		}
		p.AdminKey = adminKeyBytes
		p.AdminKeyAlgorithm = KeyAlgorithmEd25519
	} else {
		// New format - algorithm + length-prefixed key
		algByte, err := buf.ReadByte()
		if err != nil {
			return nil, fmt.Errorf("failed to read admin key algorithm: %w", err)
		}
		p.AdminKeyAlgorithm = KeyAlgorithm(algByte)

		p.AdminKey, err = readBytes(buf)
		if err != nil {
			return nil, fmt.Errorf("failed to read admin key: %w", err)
		}
	}

	// NetworkID (32 bytes)
	if _, err := buf.Read(p.NetworkID[:]); err != nil {
		return nil, fmt.Errorf("failed to read network ID: %w", err)
	}

	// Version (4 bytes)
	versionBytes := make([]byte, 4)
	if _, err := buf.Read(versionBytes); err != nil {
		return nil, fmt.Errorf("failed to read version: %w", err)
	}
	p.Version = binary.BigEndian.Uint32(versionBytes)

	return p, nil
}

// Helper: write length-prefixed string
func writeString(buf *bytes.Buffer, s string) error {
	lenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBytes, uint32(len(s)))
	buf.Write(lenBytes)
	buf.WriteString(s)
	return nil
}

// Helper: read length-prefixed string
func readString(buf *bytes.Reader) (string, error) {
	lenBytes := make([]byte, 4)
	if _, err := buf.Read(lenBytes); err != nil {
		return "", err
	}
	length := binary.BigEndian.Uint32(lenBytes)

	if length > 1024*1024 { // 1MB safety limit
		return "", fmt.Errorf("string length too large: %d", length)
	}

	if length == 0 {
		return "", nil
	}

	strBytes := make([]byte, length)
	if _, err := buf.Read(strBytes); err != nil {
		return "", err
	}

	return string(strBytes), nil
}

// Helper: write length-prefixed bytes
func writeBytes(buf *bytes.Buffer, b []byte) error {
	lenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBytes, uint32(len(b)))
	buf.Write(lenBytes)
	buf.Write(b)
	return nil
}

// Helper: read length-prefixed bytes
func readBytes(buf *bytes.Reader) ([]byte, error) {
	lenBytes := make([]byte, 4)
	if _, err := buf.Read(lenBytes); err != nil {
		return nil, err
	}
	length := binary.BigEndian.Uint32(lenBytes)

	if length > 10*1024*1024 { // 10MB safety limit
		return nil, fmt.Errorf("bytes length too large: %d", length)
	}

	if length == 0 {
		return []byte{}, nil
	}

	result := make([]byte, length)
	if _, err := buf.Read(result); err != nil {
		return nil, err
	}

	return result, nil
}

// SerializeArtifact serializes an artifact to bytes (including signature).
// Used for storage and transmission.
func SerializeArtifact(a *Artifact) ([]byte, error) {
	buf := new(bytes.Buffer)

	// Canonical encoding (Type, Epoch, Timestamp, Payload)
	canonical := a.CanonicalEncoding()
	buf.Write(canonical)

	// Signature (length-prefixed)
	if err := writeBytes(buf, a.Signature); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// DeserializeArtifact deserializes an artifact from bytes.
func DeserializeArtifact(data []byte) (*Artifact, error) {
	buf := bytes.NewReader(data)

	// Type (1 byte)
	typeByte, err := buf.ReadByte()
	if err != nil {
		return nil, fmt.Errorf("failed to read type: %w", err)
	}

	// Epoch (8 bytes)
	epochBytes := make([]byte, 8)
	if _, err := buf.Read(epochBytes); err != nil {
		return nil, fmt.Errorf("failed to read epoch: %w", err)
	}
	epoch := binary.BigEndian.Uint64(epochBytes)

	// Timestamp (8 bytes)
	timestampBytes := make([]byte, 8)
	if _, err := buf.Read(timestampBytes); err != nil {
		return nil, fmt.Errorf("failed to read timestamp: %w", err)
	}
	timestamp := time.Unix(int64(binary.BigEndian.Uint64(timestampBytes)), 0).UTC()

	// Payload length (4 bytes)
	payloadLenBytes := make([]byte, 4)
	if _, err := buf.Read(payloadLenBytes); err != nil {
		return nil, fmt.Errorf("failed to read payload length: %w", err)
	}
	payloadLen := binary.BigEndian.Uint32(payloadLenBytes)

	// Payload
	payload := make([]byte, payloadLen)
	if _, err := buf.Read(payload); err != nil {
		return nil, fmt.Errorf("failed to read payload: %w", err)
	}

	// Signature (length-prefixed)
	signature, err := readBytes(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to read signature: %w", err)
	}

	return &Artifact{
		Type:      ArtifactType(typeByte),
		Epoch:     epoch,
		Timestamp: timestamp,
		Payload:   payload,
		Signature: signature,
	}, nil
}
