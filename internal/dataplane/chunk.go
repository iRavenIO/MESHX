package dataplane

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
)

const (
	MaxChunkSize     = 1280 // MTU-friendly size
	HopHeaderSize    = 64   // Fixed size hop header
	NonceSize        = 12   // GCM nonce size
	TagSize          = 16   // GCM tag size
)

var (
	ErrInvalidChunkSize = errors.New("invalid chunk size")
	ErrDecryptionFailed = errors.New("decryption failed")
	ErrAuthFailed       = errors.New("authentication failed")
)

// HopHeader contains per-hop routing information
type HopHeader struct {
	LocalFlowID   [8]byte // Flow ID for this hop
	PathID        uint8   // Path identifier
	ChunkSeq      uint64  // Chunk sequence number
	TTL           uint8   // Time to live
	Flags         uint8   // Flags for special handling
	NextHopToken  [16]byte // Token for next hop lookup
	E2ELen        uint16  // Length of E2E encrypted payload
}

// Chunk represents an encrypted data chunk
type Chunk struct {
	HopHeaderCiphertext []byte // Encrypted hop header
	E2ECiphertext       []byte // E2E encrypted payload
}

// EncodeHopHeader encodes a hop header to bytes
func EncodeHopHeader(h *HopHeader) []byte {
	buf := make([]byte, HopHeaderSize)
	offset := 0

	copy(buf[offset:], h.LocalFlowID[:])
	offset += 8

	buf[offset] = h.PathID
	offset++

	binary.BigEndian.PutUint64(buf[offset:], h.ChunkSeq)
	offset += 8

	buf[offset] = h.TTL
	offset++

	buf[offset] = h.Flags
	offset++

	copy(buf[offset:], h.NextHopToken[:])
	offset += 16

	binary.BigEndian.PutUint16(buf[offset:], h.E2ELen)
	offset += 2

	// Pad remaining bytes
	return buf
}

// DecodeHopHeader decodes a hop header from bytes
func DecodeHopHeader(buf []byte) (*HopHeader, error) {
	if len(buf) < HopHeaderSize {
		return nil, errors.New("buffer too small for hop header")
	}

	h := &HopHeader{}
	offset := 0

	copy(h.LocalFlowID[:], buf[offset:offset+8])
	offset += 8

	h.PathID = buf[offset]
	offset++

	h.ChunkSeq = binary.BigEndian.Uint64(buf[offset : offset+8])
	offset += 8

	h.TTL = buf[offset]
	offset++

	h.Flags = buf[offset]
	offset++

	copy(h.NextHopToken[:], buf[offset:offset+16])
	offset += 16

	h.E2ELen = binary.BigEndian.Uint16(buf[offset : offset+2])

	return h, nil
}

// EncryptHopHeader encrypts a hop header using AES-GCM
func EncryptHopHeader(hopKey []byte, header *HopHeader) ([]byte, error) {
	plaintext := EncodeHopHeader(header)

	block, err := aes.NewCipher(hopKey)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

// DecryptHopHeader decrypts a hop header using AES-GCM
func DecryptHopHeader(hopKey []byte, ciphertext []byte) (*HopHeader, error) {
	block, err := aes.NewCipher(hopKey)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	if len(ciphertext) < gcm.NonceSize() {
		return nil, ErrInvalidChunkSize
	}

	nonce := ciphertext[:gcm.NonceSize()]
	ciphertext = ciphertext[gcm.NonceSize():]

	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, ErrDecryptionFailed
	}

	return DecodeHopHeader(plaintext)
}

// EncryptE2EPayload encrypts the E2E payload using the message key
func EncryptE2EPayload(messageKey []byte, seqNum uint64, payload []byte) ([]byte, error) {
	encKey, authKey, err := DeriveChunkKeys(messageKey)
	if err != nil {
		return nil, err
	}

	// Encrypt with AES-GCM
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// Use sequence number as part of nonce
	nonce := make([]byte, gcm.NonceSize())
	binary.BigEndian.PutUint64(nonce[4:], seqNum)

	// Encrypt
	ciphertext := gcm.Seal(nil, nonce, payload, nil)

	// Add HMAC for additional authentication
	mac := hmac.New(sha256.New, authKey)
	mac.Write(nonce)
	mac.Write(ciphertext)
	tag := mac.Sum(nil)

	// Return: nonce || ciphertext || tag
	result := make([]byte, 0, len(nonce)+len(ciphertext)+32)
	result = append(result, nonce...)
	result = append(result, ciphertext...)
	result = append(result, tag...)

	return result, nil
}

// DecryptE2EPayload decrypts the E2E payload using the message key
func DecryptE2EPayload(messageKey []byte, seqNum uint64, ciphertext []byte) ([]byte, error) {
	encKey, authKey, err := DeriveChunkKeys(messageKey)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	tagSize := 32 // HMAC-SHA256

	if len(ciphertext) < nonceSize+tagSize {
		return nil, ErrInvalidChunkSize
	}

	// Extract components
	nonce := ciphertext[:nonceSize]
	tag := ciphertext[len(ciphertext)-tagSize:]
	ct := ciphertext[nonceSize : len(ciphertext)-tagSize]

	// Verify HMAC
	mac := hmac.New(sha256.New, authKey)
	mac.Write(nonce)
	mac.Write(ct)
	expectedTag := mac.Sum(nil)

	if !hmac.Equal(tag, expectedTag) {
		return nil, ErrAuthFailed
	}

	// Decrypt
	plaintext, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, ErrDecryptionFailed
	}

	return plaintext, nil
}

// EncryptChunk encrypts a complete chunk (hop header + E2E payload)
func EncryptChunk(hopKey, messageKey []byte, header *HopHeader, payload []byte) (*Chunk, error) {
	// Encrypt hop header
	hopCiphertext, err := EncryptHopHeader(hopKey, header)
	if err != nil {
		return nil, err
	}

	// Encrypt E2E payload
	e2eCiphertext, err := EncryptE2EPayload(messageKey, header.ChunkSeq, payload)
	if err != nil {
		return nil, err
	}

	return &Chunk{
		HopHeaderCiphertext: hopCiphertext,
		E2ECiphertext:       e2eCiphertext,
	}, nil
}

// DecryptChunkHop decrypts only the hop header (for relay nodes)
func DecryptChunkHop(hopKey []byte, chunk *Chunk) (*HopHeader, error) {
	return DecryptHopHeader(hopKey, chunk.HopHeaderCiphertext)
}

// DecryptChunkE2E decrypts the E2E payload (for exit nodes)
func DecryptChunkE2E(messageKey []byte, seqNum uint64, chunk *Chunk) ([]byte, error) {
	return DecryptE2EPayload(messageKey, seqNum, chunk.E2ECiphertext)
}

// SerializeChunk serializes a chunk to bytes
func SerializeChunk(chunk *Chunk) []byte {
	// Format: [2 bytes hop_len] [hop_ciphertext] [2 bytes e2e_len] [e2e_ciphertext]
	hopLen := uint16(len(chunk.HopHeaderCiphertext))
	e2eLen := uint16(len(chunk.E2ECiphertext))

	buf := make([]byte, 4+hopLen+e2eLen)
	offset := 0

	binary.BigEndian.PutUint16(buf[offset:], hopLen)
	offset += 2

	copy(buf[offset:], chunk.HopHeaderCiphertext)
	offset += int(hopLen)

	binary.BigEndian.PutUint16(buf[offset:], e2eLen)
	offset += 2

	copy(buf[offset:], chunk.E2ECiphertext)

	return buf
}

// DeserializeChunk deserializes a chunk from bytes
func DeserializeChunk(buf []byte) (*Chunk, error) {
	if len(buf) < 4 {
		return nil, ErrInvalidChunkSize
	}

	offset := 0

	hopLen := binary.BigEndian.Uint16(buf[offset:])
	offset += 2

	if len(buf) < offset+int(hopLen)+2 {
		return nil, ErrInvalidChunkSize
	}

	hopCiphertext := make([]byte, hopLen)
	copy(hopCiphertext, buf[offset:offset+int(hopLen)])
	offset += int(hopLen)

	e2eLen := binary.BigEndian.Uint16(buf[offset:])
	offset += 2

	if len(buf) < offset+int(e2eLen) {
		return nil, ErrInvalidChunkSize
	}

	e2eCiphertext := make([]byte, e2eLen)
	copy(e2eCiphertext, buf[offset:offset+int(e2eLen)])

	return &Chunk{
		HopHeaderCiphertext: hopCiphertext,
		E2ECiphertext:       e2eCiphertext,
	}, nil
}
