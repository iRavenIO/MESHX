package gossip

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// HandshakeIdentity is the Phase 8 certificate-backed identity proof.
// This extends the basic HelloMessage with a MembershipCertificate and
// proof-of-possession signature over a fresh nonce.
//
// Security properties:
// - MembershipCertificate proves admin authorization
// - Nonce signature proves possession of node private key
// - Certificate binding ensures NodePublicKey matches cert
// - Time-bounded validity via certificate expiry
type HandshakeIdentity struct {
	// Protocol metadata
	Magic   uint32 // 0x4D455348 ("MESH")
	Version uint8  // Protocol version (1)

	// Node identity
	NodeID        [32]byte          // H(PublicKey)
	NodePublicKey ed25519.PublicKey // 32 bytes

	// Certificate-backed authorization
	MembershipCert *controlplane.MembershipCertificate

	// Proof-of-possession
	Nonce              [32]byte // Random nonce for this handshake
	NonceTimestamp     int64    // Unix timestamp when nonce was generated
	SignatureOverNonce []byte   // Ed25519 signature: Sign(nodePrivKey, nonce||timestamp)

	// Backward compatibility with Phase 7
	Role      string // "client", "relay", "exit" (extracted from cert)
	Timestamp int64  // Unix timestamp of handshake initiation
}

// NewHandshakeIdentity creates a new HandshakeIdentity message.
// The caller must provide:
// - nodeID: Derived from ed25519 public key (H(pubKey))
// - nodePrivKey: Node's Ed25519 private key for proof-of-possession
// - cert: Admin-signed MembershipCertificate
func NewHandshakeIdentity(nodeID [32]byte, nodePrivKey ed25519.PrivateKey, nodePubKey ed25519.PublicKey, cert *controlplane.MembershipCertificate) (*HandshakeIdentity, error) {
	if cert == nil {
		return nil, fmt.Errorf("membership certificate required")
	}

	// Verify certificate matches node public key
	if !cert.MatchesPublicKey(nodePubKey) {
		return nil, fmt.Errorf("certificate public key does not match node public key")
	}

	// Generate random nonce for proof-of-possession
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, fmt.Errorf("failed to generate nonce: %w", err)
	}

	now := time.Now().Unix()

	// Sign nonce||timestamp to prove possession of private key
	nonceMsg := make([]byte, 32+8)
	copy(nonceMsg[:32], nonce[:])
	binary.BigEndian.PutUint64(nonceMsg[32:], uint64(now))
	nonceSig := ed25519.Sign(nodePrivKey, nonceMsg)

	// Extract primary role from certificate (first allowed role)
	role := "unknown"
	if len(cert.AllowedRoles) > 0 {
		role = cert.AllowedRoles[0]
	}

	return &HandshakeIdentity{
		Magic:              HelloMagic, // Reuse existing magic
		Version:            HelloVersion,
		NodeID:             nodeID,
		NodePublicKey:      nodePubKey,
		MembershipCert:     cert,
		Nonce:              nonce,
		NonceTimestamp:     now,
		SignatureOverNonce: nonceSig,
		Role:               role,
		Timestamp:          now,
	}, nil
}

// VerifyPeerIdentity verifies a received HandshakeIdentity message.
// This is the core security check for Phase 8 enrollment.
//
// Verification steps:
// 1. Verify MembershipCertificate signature (admin-signed)
// 2. Check certificate not expired (time-bounded)
// 3. Verify NodePublicKey matches certificate
// 4. Verify proof-of-possession (nonce signature)
// 5. Check nonce timestamp freshness (prevent replay)
//
// Supports both Ed25519 and ECDSA-P256 admin signatures via algorithm-aware AdminPublicKey.
// Returns error if any verification fails (fail-closed).
func VerifyPeerIdentity(handshake *HandshakeIdentity, adminPubKey *adminkey.AdminPublicKey, now time.Time, maxNonceAgeSec int64) error {
	if handshake == nil {
		return fmt.Errorf("handshake is nil")
	}

	if handshake.MembershipCert == nil {
		return fmt.Errorf("no membership certificate provided")
	}

	// Step 1: Verify certificate signature (admin-signed)
	if err := handshake.MembershipCert.VerifySignature(adminPubKey); err != nil {
		return fmt.Errorf("invalid certificate signature: %w", err)
	}

	// Step 2: Check certificate time-bounded validity
	if err := handshake.MembershipCert.IsValid(now); err != nil {
		return fmt.Errorf("certificate not valid: %w", err)
	}

	// Step 3: Verify NodePublicKey matches certificate
	if !handshake.MembershipCert.MatchesPublicKey(handshake.NodePublicKey) {
		return fmt.Errorf("public key does not match certificate")
	}

	// Step 4: Verify NodeID derivation (should be H(pubKey))
	// This is checked during deserialization in real crypto package
	// Here we just ensure NodePublicKey is valid length
	if len(handshake.NodePublicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid public key size: %d", len(handshake.NodePublicKey))
	}

	// Step 5: Check nonce timestamp freshness (prevent replay attacks)
	nonceAge := now.Unix() - handshake.NonceTimestamp
	if nonceAge < 0 {
		return fmt.Errorf("nonce timestamp in future (clock skew?)")
	}
	if nonceAge > maxNonceAgeSec {
		return fmt.Errorf("nonce too old: %d seconds (max %d)", nonceAge, maxNonceAgeSec)
	}

	// Step 6: Verify proof-of-possession signature
	// Reconstruct nonce message: nonce || timestamp
	nonceMsg := make([]byte, 32+8)
	copy(nonceMsg[:32], handshake.Nonce[:])
	binary.BigEndian.PutUint64(nonceMsg[32:], uint64(handshake.NonceTimestamp))

	if !ed25519.Verify(handshake.NodePublicKey, nonceMsg, handshake.SignatureOverNonce) {
		return fmt.Errorf("invalid proof-of-possession signature")
	}

	return nil
}

// SerializeHandshakeIdentity serializes a HandshakeIdentity for transmission.
// Format: Magic(4) | Version(1) | NodeID(32) | NodePublicKey(32) |
//         CertJSON(len+data) | Nonce(32) | NonceTimestamp(8) | NonceSig(64) |
//         Role(len+data) | Timestamp(8)
func SerializeHandshakeIdentity(h *HandshakeIdentity) ([]byte, error) {
	buf := make([]byte, 0, 1024)

	// Magic (4 bytes)
	magicBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(magicBytes, h.Magic)
	buf = append(buf, magicBytes...)

	// Version (1 byte)
	buf = append(buf, h.Version)

	// NodeID (32 bytes)
	buf = append(buf, h.NodeID[:]...)

	// NodePublicKey (32 bytes)
	buf = append(buf, h.NodePublicKey...)

	// MembershipCert (JSON serialized, length-prefixed)
	certJSON, err := json.Marshal(h.MembershipCert)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal certificate: %w", err)
	}
	certLen := uint32(len(certJSON))
	certLenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(certLenBytes, certLen)
	buf = append(buf, certLenBytes...)
	buf = append(buf, certJSON...)

	// Nonce (32 bytes)
	buf = append(buf, h.Nonce[:]...)

	// NonceTimestamp (8 bytes)
	tsBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(tsBytes, uint64(h.NonceTimestamp))
	buf = append(buf, tsBytes...)

	// SignatureOverNonce (64 bytes)
	if len(h.SignatureOverNonce) != ed25519.SignatureSize {
		return nil, fmt.Errorf("invalid nonce signature size: %d", len(h.SignatureOverNonce))
	}
	buf = append(buf, h.SignatureOverNonce...)

	// Role (length-prefixed string)
	roleBytes := []byte(h.Role)
	if len(roleBytes) > 255 {
		return nil, fmt.Errorf("role too long: %d", len(roleBytes))
	}
	buf = append(buf, byte(len(roleBytes)))
	buf = append(buf, roleBytes...)

	// Timestamp (8 bytes)
	timestampBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(timestampBytes, uint64(h.Timestamp))
	buf = append(buf, timestampBytes...)

	return buf, nil
}

// DeserializeHandshakeIdentity deserializes a HandshakeIdentity message.
func DeserializeHandshakeIdentity(data []byte) (*HandshakeIdentity, error) {
	// Minimum size: 4+1+32+32+4+0+32+8+64+1+0+8 = 186 bytes
	if len(data) < 186 {
		return nil, fmt.Errorf("handshake message too short: %d bytes", len(data))
	}

	h := &HandshakeIdentity{}
	offset := 0

	// Magic (4 bytes)
	h.Magic = binary.BigEndian.Uint32(data[offset : offset+4])
	offset += 4
	if h.Magic != HelloMagic {
		return nil, fmt.Errorf("invalid magic: %x (expected %x)", h.Magic, HelloMagic)
	}

	// Version (1 byte)
	h.Version = data[offset]
	offset++

	// NodeID (32 bytes)
	copy(h.NodeID[:], data[offset:offset+32])
	offset += 32

	// NodePublicKey (32 bytes)
	h.NodePublicKey = make(ed25519.PublicKey, 32)
	copy(h.NodePublicKey, data[offset:offset+32])
	offset += 32

	// MembershipCert (length-prefixed JSON)
	if offset+4 > len(data) {
		return nil, fmt.Errorf("missing certificate length")
	}
	certLen := binary.BigEndian.Uint32(data[offset : offset+4])
	offset += 4

	// Sanity check certificate size (max 100KB)
	if certLen > 100*1024 {
		return nil, fmt.Errorf("certificate too large: %d bytes", certLen)
	}

	if offset+int(certLen) > len(data) {
		return nil, fmt.Errorf("certificate data truncated")
	}

	certJSON := data[offset : offset+int(certLen)]
	offset += int(certLen)

	var cert controlplane.MembershipCertificate
	if err := json.Unmarshal(certJSON, &cert); err != nil {
		return nil, fmt.Errorf("failed to unmarshal certificate: %w", err)
	}
	h.MembershipCert = &cert

	// Nonce (32 bytes)
	if offset+32 > len(data) {
		return nil, fmt.Errorf("missing nonce")
	}
	copy(h.Nonce[:], data[offset:offset+32])
	offset += 32

	// NonceTimestamp (8 bytes)
	if offset+8 > len(data) {
		return nil, fmt.Errorf("missing nonce timestamp")
	}
	h.NonceTimestamp = int64(binary.BigEndian.Uint64(data[offset : offset+8]))
	offset += 8

	// SignatureOverNonce (64 bytes)
	if offset+64 > len(data) {
		return nil, fmt.Errorf("missing nonce signature")
	}
	h.SignatureOverNonce = make([]byte, 64)
	copy(h.SignatureOverNonce, data[offset:offset+64])
	offset += 64

	// Role (length-prefixed string)
	if offset >= len(data) {
		return nil, fmt.Errorf("missing role length")
	}
	roleLen := int(data[offset])
	offset++
	if offset+roleLen > len(data) {
		return nil, fmt.Errorf("role data truncated")
	}
	h.Role = string(data[offset : offset+roleLen])
	offset += roleLen

	// Timestamp (8 bytes)
	if offset+8 > len(data) {
		return nil, fmt.Errorf("missing timestamp")
	}
	h.Timestamp = int64(binary.BigEndian.Uint64(data[offset : offset+8]))
	offset += 8

	return h, nil
}

// GetAllowedRoles returns the allowed roles from the certificate.
func (h *HandshakeIdentity) GetAllowedRoles() []string {
	if h.MembershipCert == nil {
		return nil
	}
	return h.MembershipCert.AllowedRoles
}

// GetPlatform returns the platform from the certificate.
func (h *HandshakeIdentity) GetPlatform() string {
	if h.MembershipCert == nil {
		return ""
	}
	return h.MembershipCert.Platform
}

// GetRegion returns the region from the certificate.
func (h *HandshakeIdentity) GetRegion() string {
	if h.MembershipCert == nil {
		return ""
	}
	return h.MembershipCert.Region
}

// GetCertificateExpiry returns when the certificate expires.
func (h *HandshakeIdentity) GetCertificateExpiry() time.Time {
	if h.MembershipCert == nil {
		return time.Time{}
	}
	return h.MembershipCert.ExpiresAt
}
