package crypto

import (
	"crypto/ed25519"
	"errors"
)

// Sign signs a message using the provided private key
func Sign(privateKey ed25519.PrivateKey, message []byte) ([]byte, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid private key size")
	}

	signature := ed25519.Sign(privateKey, message)
	return signature, nil
}

// Verify verifies a signature using the provided public key
func Verify(publicKey ed25519.PublicKey, message, signature []byte) bool {
	if len(publicKey) != ed25519.PublicKeySize {
		return false
	}
	if len(signature) != ed25519.SignatureSize {
		return false
	}

	return ed25519.Verify(publicKey, message, signature)
}

// SignWithIdentity signs a message using an IdentityKey
func SignWithIdentity(key *IdentityKey, message []byte) ([]byte, error) {
	return Sign(key.PrivateKey, message)
}

// VerifyWithIdentity verifies a signature using an IdentityKey's public key
func VerifyWithIdentity(key *IdentityKey, message, signature []byte) bool {
	return Verify(key.PublicKey, message, signature)
}
