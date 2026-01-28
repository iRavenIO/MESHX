package admin

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"time"
)

// BackupConfig holds parameters for the dual-custody backup flow.
type BackupConfig struct {
	PrimaryPublicKeyHex string // Hex-encoded public key from the primary YubiKey (slot 9A).
	BackupSlot          PIVSlot // Slot on backup YubiKey to receive the key (must be 9A).
}

// BackupResult captures the outcome of a dual-custody backup operation.
type BackupResult struct {
	Success          bool
	BackupPubKeyHex  string           // Hex-encoded public key on backup YubiKey.
	MatchesPrimary   bool             // Whether backup public key matches primary.
	GeneratedAt      time.Time
	Error            string
	AuditTrail       []BackupEvent
}

// BackupEvent captures a single step in the backup process.
type BackupEvent struct {
	Step      string
	Timestamp time.Time
	Success   bool
	Detail    string
}

// BackupGenerator abstracts backup key provisioning for testability.
type BackupGenerator interface {
	// ProvisionBackup copies the signing key to the backup YubiKey.
	// In production, this requires the operator to hold both YubiKeys
	// and perform a PIV key transfer (touch on both).
	// Returns the backup YubiKey's public key for verification.
	ProvisionBackup(slot PIVSlot) (ed25519.PublicKey, error)
}

// InitDualCustodyBackup initiates the dual-custody backup flow.
//
// This is an optional but strongly recommended step after primary key generation.
// The backup YubiKey is the sole recovery path if the primary is lost.
//
// Rules:
//   - Primary key must already be generated (PublicKeyHex required).
//   - Backup slot must be 9A (same slot allocation as primary).
//   - Backup public key must match primary (deterministic from same seed).
//   - If match fails, the backup is rejected — operator must retry.
func InitDualCustodyBackup(cfg *BackupConfig, generator BackupGenerator) *BackupResult {
	result := &BackupResult{}

	// Step 1: Validate primary key exists.
	result.AuditTrail = append(result.AuditTrail, BackupEvent{
		Step: "PRIMARY_KEY_CHECK", Timestamp: time.Now(),
	})
	if cfg.PrimaryPublicKeyHex == "" {
		result.Error = "primary public key not provided — generate primary key first"
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}

	primaryPub, err := hex.DecodeString(cfg.PrimaryPublicKeyHex)
	if err != nil {
		result.Error = fmt.Sprintf("primary public key hex is invalid: %v", err)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	if len(primaryPub) != ed25519.PublicKeySize {
		result.Error = fmt.Sprintf("primary public key is %d bytes, expected %d", len(primaryPub), ed25519.PublicKeySize)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = "primary key validated"

	// Step 2: Validate backup slot.
	result.AuditTrail = append(result.AuditTrail, BackupEvent{
		Step: "BACKUP_SLOT_CHECK", Timestamp: time.Now(),
	})
	if cfg.BackupSlot != SlotSignature {
		result.Error = fmt.Sprintf("backup must use slot 9A (got %s)", cfg.BackupSlot)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = "backup slot 9A confirmed"

	// Step 3: Provision backup (requires operator with both YubiKeys).
	result.AuditTrail = append(result.AuditTrail, BackupEvent{
		Step: "BACKUP_PROVISION", Timestamp: time.Now(),
	})
	backupPub, err := generator.ProvisionBackup(cfg.BackupSlot)
	if err != nil {
		result.Error = fmt.Sprintf("backup provisioning failed: %v", err)
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = "backup key provisioned"

	// Step 4: Verify backup matches primary.
	result.AuditTrail = append(result.AuditTrail, BackupEvent{
		Step: "BACKUP_VERIFICATION", Timestamp: time.Now(),
	})
	result.BackupPubKeyHex = hex.EncodeToString(backupPub)
	result.MatchesPrimary = ed25519.PublicKey(primaryPub).Equal(backupPub)

	if !result.MatchesPrimary {
		result.Error = "backup public key does not match primary — backup rejected; operator must retry with correct YubiKey"
		result.AuditTrail[len(result.AuditTrail)-1].Detail = result.Error
		return result
	}
	result.AuditTrail[len(result.AuditTrail)-1].Success = true
	result.AuditTrail[len(result.AuditTrail)-1].Detail = "backup verified — matches primary"

	// Step 5: Success.
	result.Success = true
	result.GeneratedAt = time.Now()

	return result
}

// StubBackupGenerator is a test implementation.
type StubBackupGenerator struct {
	ReturnKey   ed25519.PublicKey // Key to return as the backup public key.
	ReturnError error             // If set, ProvisionBackup returns this error.
}

// ProvisionBackup implements BackupGenerator for testing.
func (g *StubBackupGenerator) ProvisionBackup(slot PIVSlot) (ed25519.PublicKey, error) {
	if g.ReturnError != nil {
		return nil, g.ReturnError
	}
	return g.ReturnKey, nil
}
