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
// Uses standard ChaCha20-Poly1305 with 12-byte nonces (RFC 8439)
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

	// Use standard ChaCha20-Poly1305 (12-byte nonces, RFC 8439)
	aead, err := chacha20poly1305.New(encKey[:])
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

// constructNonce builds a deterministic 12-byte nonce from (flowID, seq, direction)
// Derivation: nonce12 = SHA256(flowID || seq || direction)[0:12]
// This ensures:
//   - Determinism: same inputs always produce the same nonce
//   - Uniqueness: different seq => different nonce (for fixed flowID/direction)
//   - Direction separation: uplink/downlink use different nonces
// Nonce size: 12 bytes (required by ChaCha20-Poly1305, RFC 8439)
func (cc *ChunkCrypto) constructNonce(seq uint64) [12]byte {
	// Build input: flowID(16) || seq(8) || direction(1)
	input := make([]byte, 16+8+1)
	copy(input[0:16], cc.flowID[:])
	binary.BigEndian.PutUint64(input[16:24], seq)
	input[24] = byte(cc.direction)

	// Hash and truncate to 12 bytes
	hash := sha256.Sum256(input)
	var nonce [12]byte
	copy(nonce[:], hash[0:12])

	return nonce
}

// constructAD builds authenticated associated data from immutable fields
// AD includes: flowID || seq || direction || payload_len
// This binds the ciphertext to specific context, preventing:
//   - Ciphertext reuse across flows
//   - Seq number manipulation
//   - Direction confusion
//   - Length manipulation
func (cc *ChunkCrypto) constructAD(seq uint64, payloadLen int) []byte {
	ad := make([]byte, 16+8+1+4)
	copy(ad[0:16], cc.flowID[:])
	binary.BigEndian.PutUint64(ad[16:24], seq)
	ad[24] = byte(cc.direction)
	binary.BigEndian.PutUint32(ad[25:29], uint32(payloadLen))
	return ad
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

	// Construct AD from immutable fields (ignore provided AD if any)
	ad := cc.constructAD(seq, len(payload))

	// AEAD encrypt (appends auth tag automatically)
	ciphertext := cc.aead.Seal(nil, nonce[:], payload, ad)

	return ciphertext, nil
}

// Decrypt decrypts and authenticates a chunk payload
// Returns: plaintext, error
func (cc *ChunkCrypto) Decrypt(seq uint64, ciphertext []byte, additionalData []byte) ([]byte, error) {
	if len(ciphertext) < cc.aead.Overhead() {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce := cc.constructNonce(seq)

	// Compute expected payload length from ciphertext
	payloadLen := len(ciphertext) - cc.aead.Overhead()

	// Construct AD from immutable fields (ignore provided AD if any)
	ad := cc.constructAD(seq, payloadLen)

	// AEAD decrypt (verifies auth tag automatically)
	plaintext, err := cc.aead.Open(nil, nonce[:], ciphertext, ad)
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
// Uses standard ChaCha20-Poly1305 with random 12-byte nonces
type HopCrypto struct {
	hopKey [32]byte
	aead   cipher.AEAD
}

// NewHopCrypto creates a new hop crypto instance
func NewHopCrypto(hopKey [32]byte) (*HopCrypto, error) {
	// Use standard ChaCha20-Poly1305 (12-byte nonces)
	aead, err := chacha20poly1305.New(hopKey[:])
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
	// Generate random 12-byte nonce for hop header
	nonce := make([]byte, chacha20poly1305.NonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	// Encrypt header (nonce prepended to ciphertext)
	ciphertext := hc.aead.Seal(nonce, nonce, header, nil)

	return ciphertext, nil
}

// DecryptHopHeader decrypts a hop header at relay
func (hc *HopCrypto) DecryptHopHeader(ciphertext []byte) ([]byte, error) {
	nonceSize := chacha20poly1305.NonceSize
	if len(ciphertext) < nonceSize+hc.aead.Overhead() {
		return nil, fmt.Errorf("ciphertext too short")
	}

	// Extract nonce (prepended)
	nonce := ciphertext[:nonceSize]
	encrypted := ciphertext[nonceSize:]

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
