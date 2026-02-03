package controlplane

import (
	"crypto/ed25519"
	"errors"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
)

var (
	ErrInvalidProtocolVersion = errors.New("invalid protocol version")
	ErrInvalidEpoch           = errors.New("invalid epoch")
	ErrInvalidTimeRange       = errors.New("invalid time range")
	ErrEmptyPayload           = errors.New("empty payload")
)

// Validator validates admin updates
type Validator struct {
	adminKeySet     *AdminKeySet
	maxEpochSeen    uint64
	allowFutureTime time.Duration // How far in the future we allow NotBefore
}

// NewValidator creates a new update validator.
// Accepts algorithm-aware AdminPublicKey supporting Ed25519 or ECDSA-P256.
func NewValidator(adminPubKey *adminkey.AdminPublicKey, allowFutureTime time.Duration) *Validator {
	return &Validator{
		adminKeySet: &AdminKeySet{
			CurrentKey:     adminPubKey,
			FutureKeys:     []AdminKeyRotationPayload{},
			HistoricalKeys: []*adminkey.AdminPublicKey{},
		},
		maxEpochSeen:    0,
		allowFutureTime: allowFutureTime,
	}
}

// ValidateUpdate validates an admin update
func (v *Validator) ValidateUpdate(update *AdminUpdate, now time.Time) error {
	// Validate protocol version
	if update.Proto != ProtocolVersion {
		return ErrInvalidProtocolVersion
	}

	// Validate epoch
	if update.Epoch == 0 {
		return ErrInvalidEpoch
	}

	// Validate time range
	if update.NotAfter.Before(update.NotBefore) {
		return ErrInvalidTimeRange
	}

	// Check if update is too far in the future
	if update.NotBefore.After(now.Add(v.allowFutureTime)) {
		return ErrUpdateNotYetValid
	}

	// Check if update is expired
	if update.NotAfter.Before(now) {
		return ErrUpdateExpired
	}

	// Validate payload is not empty
	if len(update.Payload) == 0 {
		return ErrEmptyPayload
	}

	// Verify signature
	activeKey := v.adminKeySet.GetActiveKey(update.NotBefore)
	if err := VerifyUpdate(update, activeKey); err != nil {
		return err
	}

	// Type-specific validation
	if err := v.validatePayload(update); err != nil {
		return err
	}

	return nil
}

// validatePayload performs type-specific payload validation
func (v *Validator) validatePayload(update *AdminUpdate) error {
	switch update.Type {
	case UpdateTypeAddNode:
		return v.validateAddNodePayload(update)
	case UpdateTypeRevokeNode:
		return v.validateRevokeNodePayload(update)
	case UpdateTypeNodePolicy:
		return v.validateNodePolicyPayload(update)
	case UpdateTypeGlobalPolicy:
		return v.validateGlobalPolicyPayload(update)
	case UpdateTypeSeedList:
		return v.validateSeedListPayload(update)
	case UpdateTypeAdminKeyRotation:
		return v.validateAdminKeyRotationPayload(update)
	default:
		return errors.New("unknown update type")
	}
}

// validateAddNodePayload validates an AddNode payload
func (v *Validator) validateAddNodePayload(update *AdminUpdate) error {
	payload, err := DecodeAddNodePayload(update.Payload)
	if err != nil {
		return err
	}

	// Validate role
	validRoles := map[string]bool{
		"client": true,
		"relay":  true,
		"exit":   true,
	}
	if !validRoles[payload.Role] {
		return errors.New("invalid node role")
	}

	// Validate identity public key
	if len(payload.IdentityPub) != ed25519.PublicKeySize {
		return errors.New("invalid identity public key size")
	}

	return nil
}

// validateRevokeNodePayload validates a RevokeNode payload
func (v *Validator) validateRevokeNodePayload(update *AdminUpdate) error {
	_, err := DecodeRevokeNodePayload(update.Payload)
	return err
}

// validateNodePolicyPayload validates a NodePolicy payload
func (v *Validator) validateNodePolicyPayload(update *AdminUpdate) error {
	payload, err := DecodeNodePolicyPayload(update.Payload)
	if err != nil {
		return err
	}

	// Validate constraints
	if payload.MaxFlows != nil && *payload.MaxFlows < 0 {
		return errors.New("max_flows cannot be negative")
	}
	if payload.RateLimit != nil && *payload.RateLimit < 0 {
		return errors.New("rate_limit cannot be negative")
	}

	return nil
}

// validateGlobalPolicyPayload validates a GlobalPolicy payload
func (v *Validator) validateGlobalPolicyPayload(update *AdminUpdate) error {
	payload, err := DecodeGlobalPolicyPayload(update.Payload)
	if err != nil {
		return err
	}

	// Validate parameters
	if payload.MinProtocolVersion != nil && *payload.MinProtocolVersion == 0 {
		return errors.New("min_protocol_version cannot be zero")
	}
	if payload.MaxPathLength != nil && *payload.MaxPathLength <= 0 {
		return errors.New("max_path_length must be positive")
	}
	if payload.DefaultTTL != nil && *payload.DefaultTTL == 0 {
		return errors.New("default_ttl cannot be zero")
	}

	return nil
}

// validateSeedListPayload validates a SeedList payload
func (v *Validator) validateSeedListPayload(update *AdminUpdate) error {
	payload, err := DecodeSeedListPayload(update.Payload)
	if err != nil {
		return err
	}

	if len(payload.Seeds) == 0 {
		return errors.New("seed list cannot be empty")
	}

	// Validate each seed
	for _, seed := range payload.Seeds {
		if seed.Address == "" {
			return errors.New("seed address cannot be empty")
		}
	}

	return nil
}

// validateAdminKeyRotationPayload validates an AdminKeyRotation payload
func (v *Validator) validateAdminKeyRotationPayload(update *AdminUpdate) error {
	payload, err := DecodeAdminKeyRotationPayload(update.Payload)
	if err != nil {
		return err
	}

	// Validate new public key exists (algorithm-aware, supports Ed25519 and ECDSA-P256)
	if payload.NewPublicKey == nil {
		return errors.New("new public key is required")
	}

	// Effective time should be in the future
	if payload.EffectiveAt.Before(update.NotBefore) {
		return errors.New("effective_at must be after update NotBefore")
	}

	return nil
}

// ValidateBatch validates an admin batch (SUH)
func (v *Validator) ValidateBatch(batch *AdminBatch, now time.Time) error {
	// Validate epoch range
	if batch.EpochMax < batch.EpochMin {
		return errors.New("invalid epoch range")
	}

	// Validate merkle root
	if len(batch.MerkleRoot) == 0 {
		return errors.New("merkle root cannot be empty")
	}

	// Check if batch is too far in the future
	if batch.Timestamp.After(now.Add(v.allowFutureTime)) {
		return errors.New("batch timestamp too far in the future")
	}

	// Verify signature
	activeKey := v.adminKeySet.GetActiveKey(batch.Timestamp)
	if err := VerifyBatch(batch, activeKey); err != nil {
		return err
	}

	return nil
}

// UpdateMaxEpoch updates the maximum epoch seen
func (v *Validator) UpdateMaxEpoch(epoch uint64) {
	if epoch > v.maxEpochSeen {
		v.maxEpochSeen = epoch
	}
}

// GetMaxEpoch returns the maximum epoch seen
func (v *Validator) GetMaxEpoch() uint64 {
	return v.maxEpochSeen
}

// AddFutureKey adds a scheduled admin key rotation
func (v *Validator) AddFutureKey(rotation AdminKeyRotationPayload) {
	v.adminKeySet.AddFutureKey(rotation)
}

// PromoteFutureKeys promotes any future keys that are now active
func (v *Validator) PromoteFutureKeys(now time.Time) bool {
	return v.adminKeySet.PromoteFutureKey(now)
}
