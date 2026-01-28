package installer

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// InstallConfig holds all parameters needed to drive an installation.
type InstallConfig struct {
	Role     ClientRole
	BaseDir  string
	DryRun   bool // If true, validate and plan but do not modify filesystem.
}

// InstallResult captures the outcome of an installation attempt.
type InstallResult struct {
	Success    bool
	Record     *InstallerRecord
	Errors     []string
	CreatedDirs []string
}

// Install runs the full installation pipeline for the given configuration.
//
// Pipeline stages (all mandatory, fail-fast):
//
//	PREFLIGHT → LAYOUT → STORE_INIT → COMPLETE
//
// Security invariant: this function NEVER generates authority artifacts
// and NEVER activates anything. It only prepares the filesystem.
func Install(cfg *InstallConfig) *InstallResult {
	platform := DetectPlatform()
	record := NewInstallerRecord(cfg.Role, platform, cfg.BaseDir)

	result := &InstallResult{Record: record}

	// --- Stage: PREFLIGHT ---
	stageStart := time.Now()
	if err := record.TransitionTo(StatePreflight); err != nil {
		result.Errors = append(result.Errors, err.Error())
		record.MarkFailed(err.Error())
		return result
	}

	envResult := ValidateEnvironment(cfg.Role)
	if !envResult.IsValid {
		errMsg := fmt.Sprintf("preflight failed: %v", envResult.Errors)
		record.RecordStage(StatePreflight, stageStart, time.Now(), false, errMsg)
		record.MarkFailed(errMsg)
		result.Errors = append(result.Errors, envResult.Errors...)
		return result
	}
	record.RecordStage(StatePreflight, stageStart, time.Now(), true, "")

	// --- Stage: LAYOUT ---
	stageStart = time.Now()
	if err := record.TransitionTo(StateLayout); err != nil {
		result.Errors = append(result.Errors, err.Error())
		record.MarkFailed(err.Error())
		return result
	}

	layout := LayoutForRole(cfg.BaseDir, cfg.Role)

	if cfg.DryRun {
		// Dry run: report what would be created without doing it.
		for _, dir := range layout.Dirs {
			result.CreatedDirs = append(result.CreatedDirs, filepath.Join(layout.Base, dir.Path))
		}
		record.RecordStage(StateLayout, stageStart, time.Now(), true, "dry-run")
	} else {
		if err := CreateLayout(layout); err != nil {
			errMsg := fmt.Sprintf("layout creation failed: %v", err)
			record.RecordStage(StateLayout, stageStart, time.Now(), false, errMsg)
			record.MarkFailed(errMsg)
			result.Errors = append(result.Errors, errMsg)
			return result
		}
		for _, dir := range layout.Dirs {
			result.CreatedDirs = append(result.CreatedDirs, filepath.Join(layout.Base, dir.Path))
		}
		record.RecordStage(StateLayout, stageStart, time.Now(), true, "")
	}

	// --- Stage: STORE_INIT ---
	stageStart = time.Now()
	if err := record.TransitionTo(StateStoreInit); err != nil {
		result.Errors = append(result.Errors, err.Error())
		record.MarkFailed(err.Error())
		return result
	}

	if !cfg.DryRun {
		if err := initActivationStore(layout); err != nil {
			errMsg := fmt.Sprintf("store initialization failed: %v", err)
			record.RecordStage(StateStoreInit, stageStart, time.Now(), false, errMsg)
			record.MarkFailed(errMsg)
			result.Errors = append(result.Errors, errMsg)
			return result
		}
	}
	record.RecordStage(StateStoreInit, stageStart, time.Now(), true, "")

	// --- Complete ---
	record.MarkComplete()
	result.Success = true

	// --- Save record (after marking complete so persisted state is COMPLETE) ---
	if !cfg.DryRun {
		if err := record.Save(layout.MetaDir); err != nil {
			errMsg := fmt.Sprintf("cannot persist installer record: %v", err)
			result.Errors = append(result.Errors, errMsg)
			result.Success = false
			return result
		}
	}

	return result
}

// initActivationStore creates the sentinel file that marks an empty,
// properly initialized activation store. This file is checked by the
// Phase 10 IngestionPipeline to confirm the store was prepared by
// the installer (not manually created).
func initActivationStore(layout *DirectoryLayout) error {
	sentinel := filepath.Join(layout.StoreDir, ".initialized")

	// If sentinel already exists, this is a re-run or resume — skip.
	if _, err := os.Stat(sentinel); err == nil {
		return nil
	}

	// Write sentinel with minimal metadata.
	content := fmt.Sprintf(`{"initialized_at":"%s","version":1,"role":"%s","installer":"meshx-installer"}`,
		time.Now().UTC().Format(time.RFC3339), layout.Dirs[0].Description)

	if err := os.WriteFile(sentinel, []byte(content), 0600); err != nil {
		return fmt.Errorf("cannot write store sentinel: %w", err)
	}

	return nil
}

// VerifyInstallation checks that a previous installation is intact.
// Returns nil if everything is correct, or an error describing the first violation.
func VerifyInstallation(baseDir string, role ClientRole) error {
	layout := LayoutForRole(baseDir, role)
	return VerifyLayout(layout)
}
