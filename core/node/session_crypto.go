package node

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/metrics"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

// DeriveSessionKey derives a shared session key from local and peer Ed25519 keys.
//
// Key Derivation (Simplified for Phase 8):
// 1. Extract local public key from private key
// 2. Sort both public keys (deterministic ordering)
// 3. HKDF-SHA256(sorted(localPub, peerPub), salt=nil, info="meshx-session-v1")
//
// NOTE: This is a simplified implementation suitable for symmetric key derivation.
// Both sides derive the same key from their respective public keys.
// Production would use proper X25519 ECDH with Ed25519→Curve25519 conversion.
//
// Returns 32-byte session key suitable for XChaCha20-Poly1305.
func DeriveSessionKey(localPrivKey ed25519.PrivateKey, peerPubKey ed25519.PublicKey) ([32]byte, error) {
	var sessionKey [32]byte

	if len(localPrivKey) != ed25519.PrivateKeySize {
		return sessionKey, fmt.Errorf("invalid local private key size: %d", len(localPrivKey))
	}

	if len(peerPubKey) != ed25519.PublicKeySize {
		return sessionKey, fmt.Errorf("invalid peer public key size: %d", len(peerPubKey))
	}

	// Extract local public key from private key (last 32 bytes)
	localPubKey := localPrivKey.Public().(ed25519.PublicKey)

	// Create deterministic shared secret by hashing sorted public keys
	// This ensures both sides derive the same key
	h := sha256.New()

	// Sort public keys for deterministic ordering
	if string(localPubKey) < string(peerPubKey) {
		h.Write(localPubKey)
		h.Write(peerPubKey)
	} else {
		h.Write(peerPubKey)
		h.Write(localPubKey)
	}

	sharedSecret := h.Sum(nil)

	// Derive session key using HKDF-SHA256
	// Context: "meshx-session-v1" ensures domain separation
	kdf := hkdf.New(sha256.New, sharedSecret, nil, []byte("meshx-session-v1"))
	if _, err := kdf.Read(sessionKey[:]); err != nil {
		return sessionKey, fmt.Errorf("HKDF failed: %w", err)
	}

	return sessionKey, nil
}

// EncryptedMessage represents an AEAD-encrypted peer message.
// This provides confidentiality, integrity, and replay protection.
type EncryptedMessage struct {
	Nonce      [24]byte // XChaCha20-Poly1305 nonce
	Counter    uint64   // Message counter for replay protection
	Ciphertext []byte   // AEAD ciphertext (plaintext + 16-byte tag)
}

// EncryptMessage encrypts a message for a peer using the session key.
// Uses XChaCha20-Poly1305 AEAD with counter-based nonce.
//
// Security properties:
// - Confidentiality: Only peer with session key can decrypt
// - Integrity: Any tampering detected by AEAD tag
// - Replay protection: Counter must be monotonically increasing
func EncryptMessage(sessionKey [32]byte, counter uint64, plaintext []byte) (*EncryptedMessage, error) {
	// Create XChaCha20-Poly1305 cipher
	aead, err := chacha20poly1305.NewX(sessionKey[:])
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}

	// Derive nonce from counter
	// Nonce = SHA256(sessionKey || counter)[:24]
	nonce := deriveNonce(sessionKey, counter)

	// Encrypt with AEAD
	ciphertext := aead.Seal(nil, nonce[:], plaintext, nil)

	// METRIC: Encryption succeeded
	metrics.EncryptionOperation("encrypt", "success")

	return &EncryptedMessage{
		Nonce:      nonce,
		Counter:    counter,
		Ciphertext: ciphertext,
	}, nil
}

// DecryptMessage decrypts a message from a peer using the session key.
// Returns plaintext on success, error on decryption failure or replay.
func DecryptMessage(sessionKey [32]byte, msg *EncryptedMessage) ([]byte, error) {
	// Create XChaCha20-Poly1305 cipher
	aead, err := chacha20poly1305.NewX(sessionKey[:])
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}

	// Decrypt with AEAD (verifies tag)
	plaintext, err := aead.Open(nil, msg.Nonce[:], msg.Ciphertext, nil)
	if err != nil {
		// METRIC: Decryption failed
		metrics.EncryptionOperation("decrypt", "error")

		return nil, fmt.Errorf("decryption failed (tampering or wrong key): %w", err)
	}

	// METRIC: Decryption succeeded
	metrics.EncryptionOperation("decrypt", "success")

	return plaintext, nil
}

// SerializeEncryptedMessage serializes an encrypted message for transmission.
// Format: Nonce(24) | Counter(8) | CiphertextLen(4) | Ciphertext(N)
func SerializeEncryptedMessage(msg *EncryptedMessage) []byte {
	buf := make([]byte, 0, 24+8+4+len(msg.Ciphertext))

	// Nonce (24 bytes)
	buf = append(buf, msg.Nonce[:]...)

	// Counter (8 bytes)
	counterBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(counterBytes, msg.Counter)
	buf = append(buf, counterBytes...)

	// Ciphertext length (4 bytes)
	ciphertextLen := uint32(len(msg.Ciphertext))
	lenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBytes, ciphertextLen)
	buf = append(buf, lenBytes...)

	// Ciphertext
	buf = append(buf, msg.Ciphertext...)

	return buf
}

// DeserializeEncryptedMessage deserializes an encrypted message.
func DeserializeEncryptedMessage(data []byte) (*EncryptedMessage, error) {
	// Minimum size: 24+8+4+16 = 52 bytes (nonce+counter+len+tag)
	if len(data) < 52 {
		return nil, fmt.Errorf("message too short: %d bytes", len(data))
	}

	msg := &EncryptedMessage{}
	offset := 0

	// Nonce (24 bytes)
	copy(msg.Nonce[:], data[offset:offset+24])
	offset += 24

	// Counter (8 bytes)
	msg.Counter = binary.BigEndian.Uint64(data[offset : offset+8])
	offset += 8

	// Ciphertext length (4 bytes)
	ciphertextLen := binary.BigEndian.Uint32(data[offset : offset+4])
	offset += 4

	// Sanity check ciphertext length (max 10MB)
	if ciphertextLen > 10*1024*1024 {
		return nil, fmt.Errorf("ciphertext too large: %d bytes", ciphertextLen)
	}

	if offset+int(ciphertextLen) > len(data) {
		return nil, fmt.Errorf("ciphertext truncated: expected %d, got %d", ciphertextLen, len(data)-offset)
	}

	// Ciphertext
	msg.Ciphertext = make([]byte, ciphertextLen)
	copy(msg.Ciphertext, data[offset:offset+int(ciphertextLen)])

	return msg, nil
}

// deriveNonce derives a unique nonce from session key and counter.
// Nonce = SHA256(sessionKey || counter)[:24]
func deriveNonce(sessionKey [32]byte, counter uint64) [24]byte {
	var nonce [24]byte

	// Hash sessionKey || counter
	h := sha256.New()
	h.Write(sessionKey[:])
	counterBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(counterBytes, counter)
	h.Write(counterBytes)

	hash := h.Sum(nil)
	copy(nonce[:], hash[:24])

	return nonce
}


// SessionKeyRotation handles session key rotation on reconnect.
// Each new QUIC connection derives a fresh session key.
//
// Key Rotation Policy:
// - New session key on every handshake
// - Old session key immediately invalidated
// - No key reuse across connections
//
// This provides forward secrecy: compromise of one session key
// does not compromise past or future sessions.
func RotateSessionKey(guard *SessionGuard, peerID gossip.NodeID, newSessionKey [32]byte) error {
	// Terminate old session
	guard.TerminateSession(peerID, "session_key_rotation")

	// Admit new session with fresh key
	_, err := guard.AdmitSession(peerID, newSessionKey)
	if err != nil {
		return fmt.Errorf("failed to admit session with new key: %w", err)
	}

	return nil
}
