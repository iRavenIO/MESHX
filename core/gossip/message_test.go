package gossip

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ===========================
// Message Envelope Tests
// ===========================

func TestNewMessageEnvelope(t *testing.T) {
	var senderID NodeID
	rand.Read(senderID[:])

	payload := []byte("test payload")

	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)

	assert.Equal(t, uint8(ProtocolVersion), msg.Version)
	assert.Equal(t, MessageTypePeerAnnounce, msg.Type)
	assert.Equal(t, uint8(10), msg.TTL)
	assert.Equal(t, senderID, msg.SenderID)
	assert.NotZero(t, msg.Timestamp)
	assert.NotZero(t, msg.Nonce)
	assert.Equal(t, payload, msg.Payload)
}

func TestMessageEnvelope_SignAndVerify(t *testing.T) {
	// Generate Ed25519 keypair
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	payload := []byte("test payload")
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)

	// Sign message
	err = msg.Sign(privateKey)
	require.NoError(t, err)
	assert.Len(t, msg.Signature, ed25519.SignatureSize)

	// Verify signature
	err = msg.Verify(publicKey)
	require.NoError(t, err)
}

func TestMessageEnvelope_VerifyFails_WrongKey(t *testing.T) {
	// Generate two keypairs
	publicKey1, privateKey1, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	publicKey2, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey1)

	payload := []byte("test payload")
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)

	// Sign with key1
	err = msg.Sign(privateKey1)
	require.NoError(t, err)

	// Verify with key2 (should fail)
	err = msg.Verify(publicKey2)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

func TestMessageEnvelope_EncodeAndDecode(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	payload := []byte("test payload for encoding")
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)

	// Sign message
	err = msg.Sign(privateKey)
	require.NoError(t, err)

	// Encode
	encoded, err := msg.Encode()
	require.NoError(t, err)
	assert.Greater(t, len(encoded), 0)

	// Decode
	decoded, err := Decode(encoded)
	require.NoError(t, err)

	// Verify decoded message matches original
	assert.Equal(t, msg.Version, decoded.Version)
	assert.Equal(t, msg.Type, decoded.Type)
	assert.Equal(t, msg.TTL, decoded.TTL)
	assert.Equal(t, msg.SenderID, decoded.SenderID)
	assert.Equal(t, msg.Timestamp, decoded.Timestamp)
	assert.Equal(t, msg.Nonce, decoded.Nonce)
	assert.Equal(t, msg.Payload, decoded.Payload)
	assert.Equal(t, msg.Signature, decoded.Signature)

	// Verify signature still valid after decode
	err = decoded.Verify(publicKey)
	require.NoError(t, err)
}

func TestMessageEnvelope_Decode_TooShort(t *testing.T) {
	shortData := make([]byte, 50)

	_, err := Decode(shortData)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too short")
}

func TestMessageEnvelope_Decode_TooLarge(t *testing.T) {
	largeData := make([]byte, MaxMessageSize+1)

	_, err := Decode(largeData)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too large")
}

func TestMessageEnvelope_DecrementTTL(t *testing.T) {
	var senderID NodeID
	payload := []byte("test")

	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 3, payload)

	// TTL = 3
	assert.True(t, msg.DecrementTTL())
	assert.Equal(t, uint8(2), msg.TTL)

	// TTL = 2
	assert.True(t, msg.DecrementTTL())
	assert.Equal(t, uint8(1), msg.TTL)

	// TTL = 1
	assert.False(t, msg.DecrementTTL()) // Returns false when TTL reaches 0
	assert.Equal(t, uint8(0), msg.TTL)

	// TTL = 0
	assert.False(t, msg.DecrementTTL())
}

func TestMessageEnvelope_IsExpired(t *testing.T) {
	var senderID NodeID
	payload := []byte("test")

	// Recent message
	msg1 := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)
	assert.False(t, msg1.IsExpired(5*time.Minute))

	// Old message
	msg2 := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)
	msg2.Timestamp = uint64(time.Now().Add(-10 * time.Minute).UnixMilli())
	assert.True(t, msg2.IsExpired(5*time.Minute))
}

func TestMessageEnvelope_Validate(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Valid message
	msg1 := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
	msg1.Sign(privateKey)
	err = msg1.Validate()
	assert.NoError(t, err)

	// Invalid version
	msg2 := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
	msg2.Version = 99
	msg2.Sign(privateKey)
	err = msg2.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported protocol version")

	// Invalid message type
	msg3 := NewMessageEnvelope(MessageTypeUnknown, senderID, 10, []byte("test"))
	msg3.Sign(privateKey)
	err = msg3.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unknown message type")

	// TTL expired
	msg4 := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 0, []byte("test"))
	msg4.Sign(privateKey)
	err = msg4.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "TTL expired")

	// Payload too large
	largePayload := make([]byte, MaxMessageSize)
	msg5 := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, largePayload)
	msg5.Sign(privateKey)
	err = msg5.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "payload too large")
}

func TestMessageType_String(t *testing.T) {
	assert.Equal(t, "PeerAnnounce", MessageTypePeerAnnounce.String())
	assert.Equal(t, "PeerLeave", MessageTypePeerLeave.String())
	assert.Equal(t, "PeerSuspect", MessageTypePeerSuspect.String())
	assert.Equal(t, "PathHint", MessageTypePathHint.String())
	assert.Equal(t, "AntiEntropy", MessageTypeAntiEntropy.String())
	assert.Equal(t, "Ping", MessageTypePing.String())
	assert.Equal(t, "Pong", MessageTypePong.String())
	assert.Equal(t, "Unknown", MessageTypeUnknown.String())
}

func TestMessageEnvelope_TamperDetection(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	payload := []byte("original payload")
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)

	// Sign message
	err = msg.Sign(privateKey)
	require.NoError(t, err)

	// Verify original
	err = msg.Verify(publicKey)
	require.NoError(t, err)

	// Tamper with payload
	msg.Payload = []byte("tampered payload")

	// Verification should fail
	err = msg.Verify(publicKey)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

func TestMessageEnvelope_ReplayWithDifferentNonce(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	payload := []byte("test payload")
	msg1 := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)
	msg1.Sign(privateKey)

	msg2 := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)
	msg2.Sign(privateKey)

	// Different nonces (generated by NewMessageEnvelope)
	assert.NotEqual(t, msg1.Nonce, msg2.Nonce)

	// Both should verify
	assert.NoError(t, msg1.Verify(publicKey))
	assert.NoError(t, msg2.Verify(publicKey))
}

func BenchmarkMessageEnvelope_Sign(b *testing.B) {
	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)

	var senderID NodeID
	copy(senderID[:], publicKey)

	payload := []byte("benchmark payload")
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		msg.Sign(privateKey)
	}
}

func BenchmarkMessageEnvelope_Verify(b *testing.B) {
	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)

	var senderID NodeID
	copy(senderID[:], publicKey)

	payload := []byte("benchmark payload")
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)
	msg.Sign(privateKey)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		msg.Verify(publicKey)
	}
}

func BenchmarkMessageEnvelope_Encode(b *testing.B) {
	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)

	var senderID NodeID
	copy(senderID[:], publicKey)

	payload := []byte("benchmark payload")
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)
	msg.Sign(privateKey)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		msg.Encode()
	}
}

func BenchmarkMessageEnvelope_Decode(b *testing.B) {
	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)

	var senderID NodeID
	copy(senderID[:], publicKey)

	payload := []byte("benchmark payload")
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, payload)
	msg.Sign(privateKey)
	encoded, _ := msg.Encode()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Decode(encoded)
	}
}
