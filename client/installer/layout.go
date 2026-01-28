package installer

import (
	"fmt"
	"os"
	"path/filepath"
)

// DirectoryLayout defines the required directory structure for a MESHX installation.
// All paths are relative to the base install directory.
type DirectoryLayout struct {
	Base       string   // Root installation directory
	Dirs       []DirSpec // Directories to create
	BinDir     string   // Where binaries are placed
	StoreDir   string   // Activation store root
	KeystoreDir string  // Identity keystore root
	AuditDir   string   // Audit log directory (exit nodes)
	MetaDir    string   // Installer metadata
}

// DirSpec describes a single directory with its required permissions.
type DirSpec struct {
	Path        string      // Relative to Base
	Permissions os.FileMode // Unix permissions (octal)
	Description string      // Human-readable purpose
}

// LayoutForRole returns the directory layout appropriate for the given role.
// Layout is deterministic — same role always produces same structure.
func LayoutForRole(base string, role ClientRole) *DirectoryLayout {
	layout := &DirectoryLayout{
		Base:   base,
		BinDir: filepath.Join(base, "bin"),
		MetaDir: filepath.Join(base, "meta"),
	}

	// Common directories for all roles.
	common := []DirSpec{
		{Path: "bin", Permissions: 0755, Description: "Binaries directory"},
		{Path: "meta", Permissions: 0700, Description: "Installer metadata (owner-only)"},
		{Path: "store", Permissions: 0700, Description: "Activation store root (owner-only)"},
		{Path: "store/staged", Permissions: 0700, Description: "Staged artifacts (verified, not activated)"},
		{Path: "store/activated", Permissions: 0700, Description: "Activated artifacts (applied)"},
		{Path: "store/audit", Permissions: 0700, Description: "Ingestion audit log"},
	}
	layout.Dirs = append(layout.Dirs, common...)
	layout.StoreDir = filepath.Join(base, "store")

	switch role {
	case RoleClient, RoleObserver:
		// Minimal layout — client and observer need keystore but no audit.
		layout.Dirs = append(layout.Dirs, DirSpec{
			Path: "keystore", Permissions: 0700, Description: "Identity keystore (owner-only)",
		})
		layout.KeystoreDir = filepath.Join(base, "keystore")

	case RoleRelay:
		// Relay adds keystore + medium audit.
		layout.Dirs = append(layout.Dirs,
			DirSpec{Path: "keystore", Permissions: 0700, Description: "Identity keystore (owner-only)"},
			DirSpec{Path: "audit", Permissions: 0700, Description: "Hop-level audit log (owner-only)"},
		)
		layout.KeystoreDir = filepath.Join(base, "keystore")
		layout.AuditDir = filepath.Join(base, "audit")

	case RoleExit:
		// Exit adds keystore + full tamper-evident audit (mandatory).
		layout.Dirs = append(layout.Dirs,
			DirSpec{Path: "keystore", Permissions: 0700, Description: "Identity keystore (owner-only)"},
			DirSpec{Path: "audit", Permissions: 0700, Description: "Full egress audit log (MANDATORY — owner-only)"},
			DirSpec{Path: "audit/integrity", Permissions: 0700, Description: "Audit integrity checksums"},
		)
		layout.KeystoreDir = filepath.Join(base, "keystore")
		layout.AuditDir = filepath.Join(base, "audit")

	case RoleAdmin:
		// Admin has no keystore (keys live on YubiKey) but needs artifact output.
		layout.Dirs = append(layout.Dirs, DirSpec{
			Path: "artifacts", Permissions: 0700, Description: "Produced artifacts (owner-only)",
		})
	}

	return layout
}

// CreateLayout creates all directories specified in the layout.
// If a directory already exists with correct permissions, it is skipped.
// If permissions differ, an error is returned — no silent correction.
func CreateLayout(layout *DirectoryLayout) error {
	for _, dir := range layout.Dirs {
		fullPath := filepath.Join(layout.Base, dir.Path)

		info, err := os.Stat(fullPath)
		if err == nil {
			// Directory exists — verify permissions.
			if !info.IsDir() {
				return fmt.Errorf("layout conflict: %s exists but is not a directory", fullPath)
			}
			existing := info.Mode().Perm()
			if existing != dir.Permissions {
				return fmt.Errorf("layout conflict: %s has permissions %o, expected %o", fullPath, existing, dir.Permissions)
			}
			continue // Already correct.
		}

		if !os.IsNotExist(err) {
			return fmt.Errorf("cannot stat %s: %w", fullPath, err)
		}

		// Create directory with specified permissions.
		if err := os.MkdirAll(fullPath, dir.Permissions); err != nil {
			return fmt.Errorf("cannot create %s: %w", fullPath, err)
		}

		// Explicitly chmod to ensure MkdirAll umask doesn't soften permissions.
		if err := os.Chmod(fullPath, dir.Permissions); err != nil {
			return fmt.Errorf("cannot set permissions on %s: %w", fullPath, err)
		}
	}
	return nil
}

// VerifyLayout checks that all directories exist with correct permissions.
// Returns nil if layout is correct, or an error describing the first violation.
func VerifyLayout(layout *DirectoryLayout) error {
	for _, dir := range layout.Dirs {
		fullPath := filepath.Join(layout.Base, dir.Path)

		info, err := os.Stat(fullPath)
		if err != nil {
			return fmt.Errorf("missing directory: %s (%s)", fullPath, dir.Description)
		}

		if !info.IsDir() {
			return fmt.Errorf("not a directory: %s", fullPath)
		}

		existing := info.Mode().Perm()
		if existing != dir.Permissions {
			return fmt.Errorf("permission mismatch: %s has %o, expected %o", fullPath, existing, dir.Permissions)
		}
	}
	return nil
}
