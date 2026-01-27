package gossip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// AdminArtifactMessage carries admin-signed artifacts via gossip.
// These are high-priority (P0) messages that disseminate admin updates
// (node additions, revocations, policy changes) across the network.
type AdminArtifactMessage struct {
	// Artifacts contains the serialized admin artifacts
	// Maximum 10 artifacts per message to prevent abuse
	Artifacts [][]byte

	// TotalSize tracks total bytes (for enforcement)
	// Not serialized - computed on decode
	TotalSize int
}

const (
	// MaxArtifactsPerMessage limits the number of artifacts in a single gossip message
	MaxArtifactsPerMessage = 10

	// MaxArtifactMessageSize limits total size of all artifacts in one message
	// This prevents memory exhaustion attacks
	MaxArtifactMessageSize = 16 * 1024 // 16KB
)

var (
	ErrTooManyArtifacts   = errors.New("too many artifacts in message")
	ErrMessageTooLarge    = errors.New("artifact message exceeds size limit")
	ErrInvalidArtifactMsg = errors.New("invalid artifact message")
)

// NewAdminArtifactMessage creates a new admin artifact message.
func NewAdminArtifactMessage(artifacts [][]byte) (*AdminArtifactMessage, error) {
	if len(artifacts) == 0 {
		return nil, errors.New("at least one artifact required")
	}

	if len(artifacts) > MaxArtifactsPerMessage {
		return nil, ErrTooManyArtifacts
	}

	// Calculate total size
	totalSize := 0
	for _, artifact := range artifacts {
		totalSize += len(artifact)
	}

	if totalSize > MaxArtifactMessageSize {
		return nil, ErrMessageTooLarge
	}

	return &AdminArtifactMessage{
		Artifacts: artifacts,
		TotalSize: totalSize,
	}, nil
}

// EncodeAdminArtifactMessage encodes an AdminArtifactMessage to bytes.
//
// Format:
//   - Count (4 bytes, big-endian uint32)
//   - For each artifact:
//     - Length (4 bytes, big-endian uint32)
//     - Data (variable)
func EncodeAdminArtifactMessage(msg *AdminArtifactMessage) ([]byte, error) {
	if msg == nil {
		return nil, errors.New("message cannot be nil")
	}

	if len(msg.Artifacts) == 0 {
		return nil, errors.New("no artifacts to encode")
	}

	if len(msg.Artifacts) > MaxArtifactsPerMessage {
		return nil, ErrTooManyArtifacts
	}

	buf := new(bytes.Buffer)

	// Write artifact count
	countBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(countBytes, uint32(len(msg.Artifacts)))
	buf.Write(countBytes)

	// Write each artifact
	for i, artifact := range msg.Artifacts {
		if len(artifact) == 0 {
			return nil, fmt.Errorf("artifact %d is empty", i)
		}

		// Write length
		lengthBytes := make([]byte, 4)
		binary.BigEndian.PutUint32(lengthBytes, uint32(len(artifact)))
		buf.Write(lengthBytes)

		// Write data
		buf.Write(artifact)
	}

	// Check total size
	if buf.Len() > MaxArtifactMessageSize {
		return nil, ErrMessageTooLarge
	}

	return buf.Bytes(), nil
}

// DecodeAdminArtifactMessage decodes an AdminArtifactMessage from bytes.
func DecodeAdminArtifactMessage(data []byte) (*AdminArtifactMessage, error) {
	if len(data) == 0 {
		return nil, ErrInvalidArtifactMsg
	}

	if len(data) > MaxArtifactMessageSize {
		return nil, ErrMessageTooLarge
	}

	buf := bytes.NewReader(data)

	// Read artifact count
	countBytes := make([]byte, 4)
	if _, err := buf.Read(countBytes); err != nil {
		return nil, fmt.Errorf("failed to read count: %w", err)
	}
	count := binary.BigEndian.Uint32(countBytes)

	if count == 0 {
		return nil, errors.New("artifact count cannot be zero")
	}

	if count > MaxArtifactsPerMessage {
		return nil, ErrTooManyArtifacts
	}

	// Read each artifact
	artifacts := make([][]byte, 0, count)
	totalSize := 0

	for i := uint32(0); i < count; i++ {
		// Read length
		lengthBytes := make([]byte, 4)
		if _, err := buf.Read(lengthBytes); err != nil {
			return nil, fmt.Errorf("failed to read artifact %d length: %w", i, err)
		}
		length := binary.BigEndian.Uint32(lengthBytes)

		if length == 0 {
			return nil, fmt.Errorf("artifact %d has zero length", i)
		}

		if length > MaxArtifactMessageSize {
			return nil, fmt.Errorf("artifact %d exceeds size limit: %d", i, length)
		}

		// Read data
		artifactData := make([]byte, length)
		if _, err := buf.Read(artifactData); err != nil {
			return nil, fmt.Errorf("failed to read artifact %d data: %w", i, err)
		}

		artifacts = append(artifacts, artifactData)
		totalSize += len(artifactData)
	}

	// Final size check
	if totalSize > MaxArtifactMessageSize {
		return nil, ErrMessageTooLarge
	}

	return &AdminArtifactMessage{
		Artifacts: artifacts,
		TotalSize: totalSize,
	}, nil
}

// AddArtifact adds an artifact to the message if it fits within size limits.
// Returns an error if adding would exceed limits.
func (msg *AdminArtifactMessage) AddArtifact(artifact []byte) error {
	if len(msg.Artifacts) >= MaxArtifactsPerMessage {
		return ErrTooManyArtifacts
	}

	newSize := msg.TotalSize + len(artifact)
	if newSize > MaxArtifactMessageSize {
		return ErrMessageTooLarge
	}

	msg.Artifacts = append(msg.Artifacts, artifact)
	msg.TotalSize = newSize

	return nil
}

// Count returns the number of artifacts in the message.
func (msg *AdminArtifactMessage) Count() int {
	return len(msg.Artifacts)
}

// Size returns the total size of all artifacts in bytes.
func (msg *AdminArtifactMessage) Size() int {
	return msg.TotalSize
}
