package controlplane

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
)

// CanonicalEncode serializes an AdminUpdate for signing/verification
// Format: proto || type || epoch || notBefore || notAfter || payload
func CanonicalEncode(update *AdminUpdate) ([]byte, error) {
	buf := new(bytes.Buffer)

	// Proto (4 bytes)
	if err := binary.Write(buf, binary.BigEndian, update.Proto); err != nil {
		return nil, err
	}

	// Type (variable length, prefixed with length)
	typeBytes := []byte(update.Type)
	if err := binary.Write(buf, binary.BigEndian, uint32(len(typeBytes))); err != nil {
		return nil, err
	}
	buf.Write(typeBytes)

	// Epoch (8 bytes)
	if err := binary.Write(buf, binary.BigEndian, update.Epoch); err != nil {
		return nil, err
	}

	// NotBefore (8 bytes, Unix timestamp)
	if err := binary.Write(buf, binary.BigEndian, update.NotBefore.Unix()); err != nil {
		return nil, err
	}

	// NotAfter (8 bytes, Unix timestamp)
	if err := binary.Write(buf, binary.BigEndian, update.NotAfter.Unix()); err != nil {
		return nil, err
	}

	// Payload (variable length, prefixed with length)
	if err := binary.Write(buf, binary.BigEndian, uint32(len(update.Payload))); err != nil {
		return nil, err
	}
	buf.Write(update.Payload)

	return buf.Bytes(), nil
}

// ComputeUpdateID computes the unique ID for an update
func ComputeUpdateID(update *AdminUpdate) (UpdateID, error) {
	canonical, err := CanonicalEncode(update)
	if err != nil {
		return UpdateID{}, err
	}
	return UpdateID(sha256.Sum256(canonical)), nil
}

// SignUpdate signs an AdminUpdate using the provided private key
func SignUpdate(privateKey ed25519.PrivateKey, update *AdminUpdate) error {
	canonical, err := CanonicalEncode(update)
	if err != nil {
		return err
	}

	signature, err := crypto.Sign(privateKey, canonical)
	if err != nil {
		return err
	}

	update.Signature = signature
	return nil
}

// VerifyUpdate verifies an AdminUpdate signature using the provided public key.
// Supports both Ed25519 and ECDSA-P256 signatures via algorithm-aware AdminPublicKey.
func VerifyUpdate(update *AdminUpdate, publicKey *adminkey.AdminPublicKey) error {
	if publicKey == nil {
		return errors.New("admin public key is nil")
	}

	if len(update.Signature) == 0 {
		return errors.New("update has no signature")
	}

	canonical, err := CanonicalEncode(update)
	if err != nil {
		return err
	}

	if !publicKey.Verify(canonical, update.Signature) {
		return fmt.Errorf("invalid signature (algorithm: %s)", publicKey.Algorithm())
	}

	return nil
}

// CanonicalEncodeBatch serializes an AdminBatch for signing/verification
func CanonicalEncodeBatch(batch *AdminBatch) ([]byte, error) {
	buf := new(bytes.Buffer)

	// BatchID (variable length, prefixed with length)
	batchIDBytes := []byte(batch.BatchID)
	if err := binary.Write(buf, binary.BigEndian, uint32(len(batchIDBytes))); err != nil {
		return nil, err
	}
	buf.Write(batchIDBytes)

	// EpochMin (8 bytes)
	if err := binary.Write(buf, binary.BigEndian, batch.EpochMin); err != nil {
		return nil, err
	}

	// EpochMax (8 bytes)
	if err := binary.Write(buf, binary.BigEndian, batch.EpochMax); err != nil {
		return nil, err
	}

	// MerkleRoot (variable length, prefixed with length)
	if err := binary.Write(buf, binary.BigEndian, uint32(len(batch.MerkleRoot))); err != nil {
		return nil, err
	}
	buf.Write(batch.MerkleRoot)

	// Timestamp (8 bytes, Unix timestamp)
	if err := binary.Write(buf, binary.BigEndian, batch.Timestamp.Unix()); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// SignBatch signs an AdminBatch using the provided private key
func SignBatch(privateKey ed25519.PrivateKey, batch *AdminBatch) error {
	canonical, err := CanonicalEncodeBatch(batch)
	if err != nil {
		return err
	}

	signature, err := crypto.Sign(privateKey, canonical)
	if err != nil {
		return err
	}

	batch.Signature = signature
	return nil
}

// VerifyBatch verifies an AdminBatch signature using the provided public key.
// Supports both Ed25519 and ECDSA-P256 signatures via algorithm-aware AdminPublicKey.
func VerifyBatch(batch *AdminBatch, publicKey *adminkey.AdminPublicKey) error {
	if publicKey == nil {
		return errors.New("admin public key is nil")
	}

	if len(batch.Signature) == 0 {
		return errors.New("batch has no signature")
	}

	canonical, err := CanonicalEncodeBatch(batch)
	if err != nil {
		return err
	}

	if !publicKey.Verify(canonical, batch.Signature) {
		return fmt.Errorf("invalid signature (algorithm: %s)", publicKey.Algorithm())
	}

	return nil
}

// EncodeAddNodePayload encodes an AddNodePayload to JSON
func EncodeAddNodePayload(payload *AddNodePayload) ([]byte, error) {
	return json.Marshal(payload)
}

// DecodeAddNodePayload decodes an AddNodePayload from JSON
func DecodeAddNodePayload(data []byte) (*AddNodePayload, error) {
	var payload AddNodePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

// EncodeRevokeNodePayload encodes a RevokeNodePayload to JSON
func EncodeRevokeNodePayload(payload *RevokeNodePayload) ([]byte, error) {
	return json.Marshal(payload)
}

// DecodeRevokeNodePayload decodes a RevokeNodePayload from JSON
func DecodeRevokeNodePayload(data []byte) (*RevokeNodePayload, error) {
	var payload RevokeNodePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

// EncodeNodePolicyPayload encodes a NodePolicyPayload to JSON
func EncodeNodePolicyPayload(payload *NodePolicyPayload) ([]byte, error) {
	return json.Marshal(payload)
}

// DecodeNodePolicyPayload decodes a NodePolicyPayload from JSON
func DecodeNodePolicyPayload(data []byte) (*NodePolicyPayload, error) {
	var payload NodePolicyPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

// EncodeGlobalPolicyPayload encodes a GlobalPolicyPayload to JSON
func EncodeGlobalPolicyPayload(payload *GlobalPolicyPayload) ([]byte, error) {
	return json.Marshal(payload)
}

// DecodeGlobalPolicyPayload decodes a GlobalPolicyPayload from JSON
func DecodeGlobalPolicyPayload(data []byte) (*GlobalPolicyPayload, error) {
	var payload GlobalPolicyPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

// EncodeSeedListPayload encodes a SeedListPayload to JSON
func EncodeSeedListPayload(payload *SeedListPayload) ([]byte, error) {
	return json.Marshal(payload)
}

// DecodeSeedListPayload decodes a SeedListPayload from JSON
func DecodeSeedListPayload(data []byte) (*SeedListPayload, error) {
	var payload SeedListPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

// EncodeAdminKeyRotationPayload encodes an AdminKeyRotationPayload to JSON
func EncodeAdminKeyRotationPayload(payload *AdminKeyRotationPayload) ([]byte, error) {
	return json.Marshal(payload)
}

// DecodeAdminKeyRotationPayload decodes an AdminKeyRotationPayload from JSON
func DecodeAdminKeyRotationPayload(data []byte) (*AdminKeyRotationPayload, error) {
	var payload AdminKeyRotationPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

// NewAddNodeUpdate creates a new AddNode update
func NewAddNodeUpdate(epoch uint64, notBefore, notAfter time.Time, payload *AddNodePayload) (*AdminUpdate, error) {
	payloadBytes, err := EncodeAddNodePayload(payload)
	if err != nil {
		return nil, err
	}

	return &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeAddNode,
		Epoch:     epoch,
		NotBefore: notBefore,
		NotAfter:  notAfter,
		Payload:   payloadBytes,
	}, nil
}

// NewRevokeNodeUpdate creates a new RevokeNode update
func NewRevokeNodeUpdate(epoch uint64, notBefore, notAfter time.Time, payload *RevokeNodePayload) (*AdminUpdate, error) {
	payloadBytes, err := EncodeRevokeNodePayload(payload)
	if err != nil {
		return nil, err
	}

	return &AdminUpdate{
		Proto:     ProtocolVersion,
		Type:      UpdateTypeRevokeNode,
		Epoch:     epoch,
		NotBefore: notBefore,
		NotAfter:  notAfter,
		Payload:   payloadBytes,
	}, nil
}
