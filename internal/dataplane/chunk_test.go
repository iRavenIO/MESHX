package dataplane

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodeDecodeHopHeader(t *testing.T) {
	header := &HopHeader{
		LocalFlowID:  [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
		PathID:       42,
		ChunkSeq:     1000,
		TTL:          64,
		Flags:        0x01,
		NextHopToken: [16]byte{9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24},
		E2ELen:       1200,
	}

	encoded := EncodeHopHeader(header)
	assert.Len(t, encoded, HopHeaderSize)

	decoded, err := DecodeHopHeader(encoded)
	require.NoError(t, err)
	assert.Equal(t, header.LocalFlowID, decoded.LocalFlowID)
	assert.Equal(t, header.PathID, decoded.PathID)
	assert.Equal(t, header.ChunkSeq, decoded.ChunkSeq)
	assert.Equal(t, header.TTL, decoded.TTL)
	assert.Equal(t, header.Flags, decoded.Flags)
	assert.Equal(t, header.NextHopToken, decoded.NextHopToken)
	assert.Equal(t, header.E2ELen, decoded.E2ELen)
}

func TestEncryptDecryptHopHeader(t *testing.T) {
	hopKey := make([]byte, 32)
	for i := range hopKey {
		hopKey[i] = byte(i)
	}

	header := &HopHeader{
		LocalFlowID:  [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
		PathID:       42,
		ChunkSeq:     1000,
		TTL:          64,
		Flags:        0,
		NextHopToken: [16]byte{},
		E2ELen:       1200,
	}

	ciphertext, err := EncryptHopHeader(hopKey, header)
	require.NoError(t, err)
	assert.NotEmpty(t, ciphertext)

	decrypted, err := DecryptHopHeader(hopKey, ciphertext)
	require.NoError(t, err)
	assert.Equal(t, header.ChunkSeq, decrypted.ChunkSeq)
	assert.Equal(t, header.TTL, decrypted.TTL)
}

func TestEncryptDecryptE2EPayload(t *testing.T) {
	messageKey := make([]byte, 32)
	for i := range messageKey {
		messageKey[i] = byte(i)
	}

	seqNum := uint64(42)
	payload := []byte("test payload data")

	ciphertext, err := EncryptE2EPayload(messageKey, seqNum, payload)
	require.NoError(t, err)
	assert.NotEmpty(t, ciphertext)

	decrypted, err := DecryptE2EPayload(messageKey, seqNum, ciphertext)
	require.NoError(t, err)
	assert.Equal(t, payload, decrypted)
}

func TestEncryptDecryptE2EPayloadWrongKey(t *testing.T) {
	messageKey1 := make([]byte, 32)
	for i := range messageKey1 {
		messageKey1[i] = byte(i)
	}

	messageKey2 := make([]byte, 32)
	for i := range messageKey2 {
		messageKey2[i] = byte(i + 1)
	}

	seqNum := uint64(42)
	payload := []byte("test payload data")

	ciphertext, err := EncryptE2EPayload(messageKey1, seqNum, payload)
	require.NoError(t, err)

	// Try to decrypt with wrong key
	_, err = DecryptE2EPayload(messageKey2, seqNum, ciphertext)
	assert.Error(t, err)
}

func TestEncryptDecryptChunk(t *testing.T) {
	hopKey := make([]byte, 32)
	for i := range hopKey {
		hopKey[i] = byte(i)
	}

	messageKey := make([]byte, 32)
	for i := range messageKey {
		messageKey[i] = byte(i + 32)
	}

	header := &HopHeader{
		LocalFlowID:  [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
		PathID:       1,
		ChunkSeq:     100,
		TTL:          64,
		Flags:        0,
		NextHopToken: [16]byte{},
		E2ELen:       uint16(len("test data")),
	}

	payload := []byte("test data")

	chunk, err := EncryptChunk(hopKey, messageKey, header, payload)
	require.NoError(t, err)
	assert.NotNil(t, chunk)

	// Decrypt hop header
	decryptedHeader, err := DecryptChunkHop(hopKey, chunk)
	require.NoError(t, err)
	assert.Equal(t, header.ChunkSeq, decryptedHeader.ChunkSeq)

	// Decrypt E2E payload
	decryptedPayload, err := DecryptChunkE2E(messageKey, header.ChunkSeq, chunk)
	require.NoError(t, err)
	assert.Equal(t, payload, decryptedPayload)
}

func TestSerializeDeserializeChunk(t *testing.T) {
	chunk := &Chunk{
		HopHeaderCiphertext: []byte("hop header ciphertext"),
		E2ECiphertext:       []byte("e2e ciphertext data"),
	}

	serialized := SerializeChunk(chunk)
	assert.NotEmpty(t, serialized)

	deserialized, err := DeserializeChunk(serialized)
	require.NoError(t, err)
	assert.Equal(t, chunk.HopHeaderCiphertext, deserialized.HopHeaderCiphertext)
	assert.Equal(t, chunk.E2ECiphertext, deserialized.E2ECiphertext)
}

func TestRatchetChainKey(t *testing.T) {
	chainKey := make([]byte, 32)
	for i := range chainKey {
		chainKey[i] = byte(i)
	}

	newCK, msgKey, err := RatchetChainKey(chainKey)
	require.NoError(t, err)
	assert.Len(t, newCK, 32)
	assert.Len(t, msgKey, 32)

	// Keys should be different from input
	assert.NotEqual(t, chainKey, newCK)
	assert.NotEqual(t, chainKey, msgKey)
	assert.NotEqual(t, newCK, msgKey)

	// Ratchet should be deterministic
	newCK2, msgKey2, err := RatchetChainKey(chainKey)
	require.NoError(t, err)
	assert.Equal(t, newCK, newCK2)
	assert.Equal(t, msgKey, msgKey2)
}

func TestDeriveE2EMasterKey(t *testing.T) {
	sharedSecret := make([]byte, 32)
	for i := range sharedSecret {
		sharedSecret[i] = byte(i)
	}

	info := []byte("test flow")

	masterKey, err := DeriveE2EMasterKey(sharedSecret, info)
	require.NoError(t, err)
	assert.Len(t, masterKey, 32)

	// Should be deterministic
	masterKey2, err := DeriveE2EMasterKey(sharedSecret, info)
	require.NoError(t, err)
	assert.Equal(t, masterKey, masterKey2)

	// Different info should produce different key
	masterKey3, err := DeriveE2EMasterKey(sharedSecret, []byte("different info"))
	require.NoError(t, err)
	assert.NotEqual(t, masterKey, masterKey3)
}

func TestDeriveChunkKeys(t *testing.T) {
	messageKey := make([]byte, 32)
	for i := range messageKey {
		messageKey[i] = byte(i)
	}

	encKey, authKey, err := DeriveChunkKeys(messageKey)
	require.NoError(t, err)
	assert.Len(t, encKey, 32)
	assert.Len(t, authKey, 32)
	assert.NotEqual(t, encKey, authKey)
}
