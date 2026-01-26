package dataplane

import (
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

// ChunkCrypto handles E2E chunk encryption/decryption using ChaCha20-Poly1305 AEAD
type ChunkCrypto struct {
	flowID     FlowID
	direction  Direction
	chainKey   [32]byte  // CK_up or CK_down
	nextNonce  uint64    // Nonce counter (deterministic)
	aead       cipher.AEAD
}

// NewChunkCrypto creates a new chunk crypto instance for a flow direction
func NewChunkCrypto(flowID FlowID, direction Direction, chainKey [32]byte) (*ChunkCrypto, error) {
	// Derive encryption key from chain key using HKDF
	info := fmt.Sprintf("meshx-chunk-v1:%s:%d", flowID, direction)
	kdf := hkdf.New(sha256.New, chainKey[:], nil, []byte(info))

	var encKey [32]byte
	if _, err := io.ReadFull(kdf, encKey[:]); err != nil {
		return nil, fmt.Errorf("derive encryption key: %w", err)
	}

	aead, err := chacha20poly1305.NewX(encKey[:])
	if err != nil {
		return nil, fmt.Errorf("create AEAD: %w", err)
	}

	return &ChunkCrypto{
		flowID:    flowID,
		direction: direction,
		chainKey:  chainKey,
		nextNonce: 0,
		aead:      aead,
	}, nil
}

// constructNonce builds a deterministic nonce from flowID + seq + direction
// Nonce format: flowID[0:8] || seq(8 bytes) || direction(1 byte) || padding(7 bytes)
// This ensures uniqueness: same (flowID, seq, direction) never reused
func (cc *ChunkCrypto) constructNonce(seq uint64) []byte {
	nonce := make([]byte, chacha20poly1305.NonceSizeX) // 24 bytes for XChaCha20

	// FlowID prefix (first 8 bytes)
	copy(nonce[0:8], cc.flowID[:8])

	// Sequence number (8 bytes)
	binary.BigEndian.PutUint64(nonce[8:16], seq)

	// Direction (1 byte)
	nonce[16] = byte(cc.direction)

	// Remaining 7 bytes are zero (padding)

	return nonce
}

// Encrypt encrypts a chunk payload with AEAD
// Returns: ciphertext (includes auth tag)
func (cc *ChunkCrypto) Encrypt(seq uint64, payload []byte, additionalData []byte) ([]byte, error) {
	if len(payload) == 0 {
		return nil, fmt.Errorf("empty payload")
	}

	if len(payload) > MaxChunkPayloadSize {
		return nil, fmt.Errorf("payload too large: %d > %d", len(payload), MaxChunkPayloadSize)
	}

	nonce := cc.constructNonce(seq)

	// AEAD encrypt (appends auth tag automatically)
	ciphertext := cc.aead.Seal(nil, nonce, payload, additionalData)

	return ciphertext, nil
}

// Decrypt decrypts and authenticates a chunk payload
// Returns: plaintext, error
func (cc *ChunkCrypto) Decrypt(seq uint64, ciphertext []byte, additionalData []byte) ([]byte, error) {
	if len(ciphertext) < cc.aead.Overhead() {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce := cc.constructNonce(seq)

	// AEAD decrypt (verifies auth tag automatically)
	plaintext, err := cc.aead.Open(nil, nonce, ciphertext, additionalData)
	if err != nil {
		return nil, fmt.Errorf("authentication failed: %w", err)
	}

	return plaintext, nil
}

// Constants for chunk size limits
const (
	MaxChunkPayloadSize = 16 * 1024 // 16 KB max payload (before encryption)
	MaxChunkTotalSize   = 18 * 1024 // 18 KB max total (after encryption + overhead)
	ChunkOverhead       = 16        // AEAD auth tag size
)

// HopCrypto handles per-hop header encryption for relay forwarding
// This is a simplified version - full implementation would derive per-hop keys
type HopCrypto struct {
	hopKey [32]byte
	aead   cipher.AEAD
}

// NewHopCrypto creates a new hop crypto instance
func NewHopCrypto(hopKey [32]byte) (*HopCrypto, error) {
	aead, err := chacha20poly1305.NewX(hopKey[:])
	if err != nil {
		return nil, fmt.Errorf("create AEAD: %w", err)
	}

	return &HopCrypto{
		hopKey: hopKey,
		aead:   aead,
	}, nil
}

// EncryptHopHeader encrypts a hop header for relay forwarding
func (hc *HopCrypto) EncryptHopHeader(header []byte) ([]byte, error) {
	// Generate random nonce for hop header (not deterministic, fine for relay layer)
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	// Encrypt header
	ciphertext := hc.aead.Seal(nonce, nonce, header, nil)

	return ciphertext, nil
}

// DecryptHopHeader decrypts a hop header at relay
func (hc *HopCrypto) DecryptHopHeader(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) < chacha20poly1305.NonceSizeX+hc.aead.Overhead() {
		return nil, fmt.Errorf("ciphertext too short")
	}

	// Extract nonce (prepended)
	nonce := ciphertext[:chacha20poly1305.NonceSizeX]
	encrypted := ciphertext[chacha20poly1305.NonceSizeX:]

	// Decrypt
	plaintext, err := hc.aead.Open(nil, nonce, encrypted, nil)
	if err != nil {
		return nil, fmt.Errorf("hop header authentication failed: %w", err)
	}

	return plaintext, nil
}

// DeriveFlowKeys derives E2E encryption keys from master key
// Returns: (CK_up, CK_down)
func DeriveFlowKeys(masterKey [32]byte, flowID FlowID) ([32]byte, [32]byte, error) {
	var ckUp, ckDown [32]byte

	// Derive CK_up (client -> exit)
	infoUp := fmt.Sprintf("meshx-flow-v1:%s:uplink", flowID)
	kdfUp := hkdf.New(sha256.New, masterKey[:], nil, []byte(infoUp))
	if _, err := io.ReadFull(kdfUp, ckUp[:]); err != nil {
		return ckUp, ckDown, fmt.Errorf("derive CK_up: %w", err)
	}

	// Derive CK_down (exit -> client)
	infoDown := fmt.Sprintf("meshx-flow-v1:%s:downlink", flowID)
	kdfDown := hkdf.New(sha256.New, masterKey[:], nil, []byte(infoDown))
	if _, err := io.ReadFull(kdfDown, ckDown[:]); err != nil {
		return ckUp, ckDown, fmt.Errorf("derive CK_down: %w", err)
	}

	return ckUp, ckDown, nil
}
