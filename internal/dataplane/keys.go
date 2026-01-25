package dataplane

import (
	"crypto/sha256"
	"errors"
	"io"

	"golang.org/x/crypto/hkdf"
)

// DeriveE2EMasterKey derives the E2E master key from DH shared secret
func DeriveE2EMasterKey(sharedSecret []byte, info []byte) ([]byte, error) {
	if len(sharedSecret) != 32 {
		return nil, errors.New("shared secret must be 32 bytes")
	}

	// Use HKDF to derive master key
	hash := sha256.New
	hkdf := hkdf.New(hash, sharedSecret, nil, info)

	masterKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdf, masterKey); err != nil {
		return nil, err
	}

	return masterKey, nil
}

// RatchetChainKey ratchets the chain key forward
// Returns (new_chain_key, message_key)
func RatchetChainKey(chainKey []byte) ([]byte, []byte, error) {
	if len(chainKey) != 32 {
		return nil, nil, errors.New("chain key must be 32 bytes")
	}

	// Simple ratchet: new_ck = H(ck || 0x01), mk = H(ck || 0x02)
	h1 := sha256.New()
	h1.Write(chainKey)
	h1.Write([]byte{0x01})
	newChainKey := h1.Sum(nil)

	h2 := sha256.New()
	h2.Write(chainKey)
	h2.Write([]byte{0x02})
	messageKey := h2.Sum(nil)

	return newChainKey, messageKey, nil
}

// DeriveChunkKeys derives encryption and authentication keys from message key
func DeriveChunkKeys(messageKey []byte) (encKey, authKey []byte, err error) {
	if len(messageKey) != 32 {
		return nil, nil, errors.New("message key must be 32 bytes")
	}

	// Derive 32-byte encryption key and 32-byte auth key
	hash := sha256.New
	hkdf := hkdf.New(hash, messageKey, nil, []byte("meshx-chunk-keys"))

	keys := make([]byte, 64)
	if _, err := io.ReadFull(hkdf, keys); err != nil {
		return nil, nil, err
	}

	encKey = keys[:32]
	authKey = keys[32:64]

	return encKey, authKey, nil
}

// DeriveHopKey derives a hop-level encryption key for relay forwarding
func DeriveHopKey(sessionKey []byte, hopIndex int) ([]byte, error) {
	if len(sessionKey) != 32 {
		return nil, errors.New("session key must be 32 bytes")
	}

	// Derive hop key using HKDF with hop index as info
	hash := sha256.New
	info := append([]byte("hop-key-"), byte(hopIndex))
	hkdf := hkdf.New(hash, sessionKey, nil, info)

	hopKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdf, hopKey); err != nil {
		return nil, err
	}

	return hopKey, nil
}
