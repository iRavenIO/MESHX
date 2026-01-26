package dataplane

import (
	"fmt"

	"github.com/iRavenIO/MESHX/core/proto"
	protobuf "google.golang.org/protobuf/proto"
)

// EncryptedChunk represents a fully encrypted chunk ready for transmission
type EncryptedChunk struct {
	HopHeaderCiphertext []byte
	E2ECiphertext       []byte
}

// ChunkBuilder builds encrypted chunks for transmission
type ChunkBuilder struct {
	flowID     FlowID
	e2eCrypto  *ChunkCrypto
	hopCrypto  *HopCrypto // For hop header encryption
}

// NewChunkBuilder creates a new chunk builder
func NewChunkBuilder(flowID FlowID, direction Direction, chainKey [32]byte, hopKey [32]byte) (*ChunkBuilder, error) {
	e2eCrypto, err := NewChunkCrypto(flowID, direction, chainKey)
	if err != nil {
		return nil, fmt.Errorf("create E2E crypto: %w", err)
	}

	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		return nil, fmt.Errorf("create hop crypto: %w", err)
	}

	return &ChunkBuilder{
		flowID:    flowID,
		e2eCrypto: e2eCrypto,
		hopCrypto: hopCrypto,
	}, nil
}

// BuildChunk constructs an encrypted chunk
func (cb *ChunkBuilder) BuildChunk(seq uint64, offset uint64, payload []byte, flags uint32, hopParams *HopParams) (*EncryptedChunk, error) {
	// Validate payload size
	if len(payload) > MaxChunkPayloadSize {
		return nil, fmt.Errorf("payload too large: %d > %d", len(payload), MaxChunkPayloadSize)
	}

	// Build E2E payload
	chunkPayload := &proto.ChunkPayload{
		Seq:     seq,
		Offset:  offset,
		Payload: payload,
		Flags:   flags,
	}

	e2ePayloadBytes, err := protobuf.Marshal(chunkPayload)
	if err != nil {
		return nil, fmt.Errorf("marshal E2E payload: %w", err)
	}

	// Encrypt E2E payload (AEAD)
	e2eCiphertext, err := cb.e2eCrypto.Encrypt(seq, e2ePayloadBytes, nil)
	if err != nil {
		return nil, fmt.Errorf("encrypt E2E payload: %w", err)
	}

	// Build hop header
	hopHeader := &proto.HopHeader{
		LocalFlowId:   hopParams.LocalFlowID,
		PathId:        hopParams.PathID,
		ChunkSeq:      seq,
		Ttl:           hopParams.TTL,
		Flags:         hopParams.Flags,
		NextHopToken:  hopParams.NextHopToken,
		E2ELen:        uint32(len(e2eCiphertext)),
		HopAuthTag:    nil, // Will be computed by relay
	}

	hopHeaderBytes, err := protobuf.Marshal(hopHeader)
	if err != nil {
		return nil, fmt.Errorf("marshal hop header: %w", err)
	}

	// Encrypt hop header
	hopHeaderCiphertext, err := cb.hopCrypto.EncryptHopHeader(hopHeaderBytes)
	if err != nil {
		return nil, fmt.Errorf("encrypt hop header: %w", err)
	}

	return &EncryptedChunk{
		HopHeaderCiphertext: hopHeaderCiphertext,
		E2ECiphertext:       e2eCiphertext,
	}, nil
}

// HopParams contains per-hop routing parameters
type HopParams struct {
	LocalFlowID  []byte // 8 bytes
	PathID       uint32
	TTL          uint32
	Flags        uint32
	NextHopToken []byte // 16 bytes
}

// ChunkParser parses and decrypts incoming chunks
type ChunkParser struct {
	flowID    FlowID
	e2eCrypto *ChunkCrypto
	hopCrypto *HopCrypto
}

// NewChunkParser creates a new chunk parser
func NewChunkParser(flowID FlowID, direction Direction, chainKey [32]byte, hopKey [32]byte) (*ChunkParser, error) {
	e2eCrypto, err := NewChunkCrypto(flowID, direction, chainKey)
	if err != nil {
		return nil, fmt.Errorf("create E2E crypto: %w", err)
	}

	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		return nil, fmt.Errorf("create hop crypto: %w", err)
	}

	return &ChunkParser{
		flowID:    flowID,
		e2eCrypto: e2eCrypto,
		hopCrypto: hopCrypto,
	}, nil
}

// ParseChunk decrypts and validates an incoming chunk
// Returns: (hop header, E2E payload, error)
func (cp *ChunkParser) ParseChunk(chunk *proto.Chunk) (*proto.HopHeader, *proto.ChunkPayload, error) {
	// Decrypt hop header
	hopHeaderBytes, err := cp.hopCrypto.DecryptHopHeader(chunk.HopHeaderCiphertext)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt hop header: %w", err)
	}

	var hopHeader proto.HopHeader
	if err := protobuf.Unmarshal(hopHeaderBytes, &hopHeader); err != nil {
		return nil, nil, fmt.Errorf("unmarshal hop header: %w", err)
	}

	// Validate E2E length
	if uint32(len(chunk.E2ECiphertext)) != hopHeader.E2ELen {
		return nil, nil, fmt.Errorf("E2E length mismatch: got %d, expected %d", len(chunk.E2ECiphertext), hopHeader.E2ELen)
	}

	// Decrypt E2E payload
	e2ePayloadBytes, err := cp.e2eCrypto.Decrypt(hopHeader.ChunkSeq, chunk.E2ECiphertext, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt E2E payload: %w", err)
	}

	var chunkPayload proto.ChunkPayload
	if err := protobuf.Unmarshal(e2ePayloadBytes, &chunkPayload); err != nil {
		return nil, nil, fmt.Errorf("unmarshal E2E payload: %w", err)
	}

	// Validate seq consistency
	if chunkPayload.Seq != hopHeader.ChunkSeq {
		return nil, nil, fmt.Errorf("seq mismatch: hop=%d, e2e=%d", hopHeader.ChunkSeq, chunkPayload.Seq)
	}

	return &hopHeader, &chunkPayload, nil
}

// VerifyChunkIntegrity performs basic integrity checks without full decryption
// This is used by relays to validate chunks before forwarding
func VerifyChunkIntegrity(chunk *proto.Chunk) error {
	if len(chunk.HopHeaderCiphertext) == 0 {
		return fmt.Errorf("empty hop header")
	}

	if len(chunk.E2ECiphertext) == 0 {
		return fmt.Errorf("empty E2E payload")
	}

	// Check total size limit
	totalSize := len(chunk.HopHeaderCiphertext) + len(chunk.E2ECiphertext)
	if totalSize > MaxChunkTotalSize {
		return fmt.Errorf("chunk too large: %d > %d", totalSize, MaxChunkTotalSize)
	}

	return nil
}
