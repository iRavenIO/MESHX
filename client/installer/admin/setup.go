package admin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/iRavenIO/MESHX/client/installer"
)

// AdminSetupConfig holds all parameters for an admin operator installation.
type AdminSetupConfig struct {
	BaseDir       string // Installation base directory.
	Detector      YubiKeyDetector // YubiKey detection implementation.
	KeyGen        KeyGenerator    // Key generation implementation.
	BackupGen     BackupGenerator // Backup provisioning implementation (optional — nil skips backup).
}

// AdminSetupResult captures the complete outcome of an admin installation.
type AdminSetupResult struct {
	Success        bool
	InstallerResult *installer.InstallResult // Base installer outcome.
	YubiKeyState   *YubiKeyState            // Detected YubiKey state.
	KeyGenResult   *KeyGenResult            // Key generation outcome.
	BackupResult   *BackupResult            // Backup outcome (nil if skipped).
	MetadataPath   string                   // Path to persisted admin metadata.
	Error          string                   // Non-empty on failure.
}

// AdminMetadata is persisted after successful admin setup.
// It records what was done — not what the keys are (keys stay on YubiKey).
type AdminMetadata struct {
	Version          int       `json:"version"`
	SetupAt          time.Time `json:"setup_at"`
	SigningKeyPubHex string    `json:"signing_key_pub_hex"`
	YubiKeySerial    string    `json:"yubikey_serial"`
	BackupAvailable  bool      `json:"backup_available"`
	Role             string    `json:"role"`
}

const adminMetadataVersion = 1
const adminMetadataFilename = "admin_metadata.json"

// SetupAdminOperator runs the complete admin operator installation pipeline.
//
// Pipeline:
//
//	BASE_INSTALL → YUBIKEY_DETECT → SLOT_VALIDATE → KEY_GENERATE → [BACKUP] → METADATA
//
// Security invariants:
//   - Base install creates layout (no authority).
//   - YubiKey must be present — NO-GO otherwise.
//   - Key generated on hardware only.
//   - Backup is optional but strongly recommended.
//   - All outcomes persisted to metadata file.
func SetupAdminOperator(cfg *AdminSetupConfig) *AdminSetupResult {
	result := &AdminSetupResult{}

	// --- Stage 1: Base installer ---
	result.InstallerResult = installer.Install(&installer.InstallConfig{
		Role:    installer.RoleAdmin,
		BaseDir: cfg.BaseDir,
	})
	if !result.InstallerResult.Success {
		result.Error = fmt.Sprintf("base install failed: %v", result.InstallerResult.Errors)
		return result
	}

	// --- Stage 2: YubiKey detection ---
	result.YubiKeyState = DetectYubiKey(cfg.Detector)
	if !result.YubiKeyState.IsValid {
		result.Error = fmt.Sprintf("YubiKey detection failed: %v", result.YubiKeyState.Errors)
		return result
	}

	// --- Stage 3: Slot validation ---
	if err := ValidateSlotAllocation(result.YubiKeyState); err != nil {
		result.Error = fmt.Sprintf("slot allocation invalid: %v", err)
		return result
	}

	// --- Stage 4: Key generation ---
	result.KeyGenResult = GenerateAdminSigningKey(result.YubiKeyState, cfg.KeyGen)
	if !result.KeyGenResult.Success {
		result.Error = fmt.Sprintf("key generation failed: %s", result.KeyGenResult.Error)
		return result
	}

	// --- Stage 5: Backup (optional) ---
	if cfg.BackupGen != nil {
		result.BackupResult = InitDualCustodyBackup(&BackupConfig{
			PrimaryPublicKeyHex: result.KeyGenResult.PublicKeyHex,
			BackupSlot:          SlotSignature,
		}, cfg.BackupGen)
		if !result.BackupResult.Success {
			result.Error = fmt.Sprintf("backup failed: %s", result.BackupResult.Error)
			return result
		}
	}

	// --- Stage 6: Persist metadata ---
	metaDir := filepath.Join(cfg.BaseDir, "meta")
	meta := &AdminMetadata{
		Version:          adminMetadataVersion,
		SetupAt:          time.Now(),
		SigningKeyPubHex: result.KeyGenResult.PublicKeyHex,
		YubiKeySerial:    result.YubiKeyState.SerialNumber,
		BackupAvailable:  result.BackupResult != nil && result.BackupResult.Success,
		Role:             "admin",
	}

	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		result.Error = fmt.Sprintf("cannot marshal admin metadata: %v", err)
		return result
	}

	metaPath := filepath.Join(metaDir, adminMetadataFilename)
	if err := os.WriteFile(metaPath, data, 0600); err != nil {
		result.Error = fmt.Sprintf("cannot write admin metadata: %v", err)
		return result
	}
	result.MetadataPath = metaPath

	// --- Success ---
	result.Success = true
	return result
}
