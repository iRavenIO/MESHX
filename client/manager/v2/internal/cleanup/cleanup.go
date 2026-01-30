// Package cleanup provides detection and management of legacy v1 data.
package cleanup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ItemType represents the type of legacy item.
type ItemType string

const (
	ItemTypeDirectory   ItemType = "directory"
	ItemTypeBinary      ItemType = "binary"
	ItemTypeKeychain    ItemType = "keychain"
	ItemTypeTempFile    ItemType = "temp_file"
	ItemTypeTempDir     ItemType = "temp_dir"
	ItemTypeDatabase    ItemType = "database"
)

// RiskLevel indicates the risk level of deleting an item.
type RiskLevel string

const (
	RiskLow      RiskLevel = "low"      // Safe to delete, no data loss
	RiskMedium   RiskLevel = "medium"   // May lose configuration, can be regenerated
	RiskHigh     RiskLevel = "high"     // Contains data that cannot be regenerated
	RiskCritical RiskLevel = "critical" // Contains secrets or requires sudo
)

// Item represents a detected legacy item.
type Item struct {
	ID          string    `json:"id"`
	Type        ItemType  `json:"type"`
	Path        string    `json:"path"`
	Description string    `json:"description"`
	Owner       string    `json:"owner"`
	Size        int64     `json:"size"`
	ModTime     time.Time `json:"mod_time"`
	Risk        RiskLevel `json:"risk"`
	Action      string    `json:"action"`       // Recommended action
	RequiresSudo bool     `json:"requires_sudo"`
	Contents    []string  `json:"contents,omitempty"` // Files inside directories
}

// ScanResult contains the results of a legacy scan.
type ScanResult struct {
	ScannedAt   time.Time `json:"scanned_at"`
	TotalItems  int       `json:"total_items"`
	TotalSize   int64     `json:"total_size"`
	Items       []Item    `json:"items"`
	V1DataDir   *Item     `json:"v1_data_dir,omitempty"`
	V1Binary    *Item     `json:"v1_binary,omitempty"`
	TempFiles   []Item    `json:"temp_files"`
	TempDirs    []Item    `json:"temp_dirs"`
	Keychains   []Item    `json:"keychain_entries"`
	RootOwned   []Item    `json:"root_owned"`
}

// Scanner detects legacy v1 data and artifacts.
type Scanner struct {
	homeDir    string
	projectDir string
}

// NewScanner creates a new legacy scanner.
func NewScanner(projectDir string) *Scanner {
	homeDir, _ := os.UserHomeDir()
	return &Scanner{
		homeDir:    homeDir,
		projectDir: projectDir,
	}
}

// Scan performs a full scan for legacy items.
func (s *Scanner) Scan() (*ScanResult, error) {
	result := &ScanResult{
		ScannedAt: time.Now(),
		Items:     []Item{},
		TempFiles: []Item{},
		TempDirs:  []Item{},
		Keychains: []Item{},
		RootOwned: []Item{},
	}

	// Check v1 Application Support directory
	v1AppSupport := filepath.Join(s.homeDir, "Library", "Application Support", "meshx-manager")
	if item := s.checkDirectory(v1AppSupport, "Legacy v1 data directory", "Contains v1 database, audit log, and admin pubkey. v2 does NOT use this directory."); item != nil {
		item.Risk = RiskMedium
		item.Action = "Archive then delete (admin_pubkey.hex can be regenerated from YubiKey)"
		result.V1DataDir = item
		result.Items = append(result.Items, *item)
	}

	// Check v1 binary
	v1Binary := filepath.Join(s.projectDir, "bin", "meshx-manager")
	if item := s.checkBinary(v1Binary, "Legacy v1 manager binary"); item != nil {
		item.Risk = RiskLow
		item.Action = "Delete (v2 binary is in manager/v2/bin/)"
		result.V1Binary = item
		result.Items = append(result.Items, *item)
	}

	// Check old v2 dev data
	oldV2Data := filepath.Join(s.projectDir, "manager", "v2", ".data")
	if item := s.checkDirectory(oldV2Data, "Old v2 development data", "Superceded by data/ directory"); item != nil {
		item.Risk = RiskLow
		item.Action = "Delete (development artifact)"
		result.Items = append(result.Items, *item)
		result.TempDirs = append(result.TempDirs, *item)
	}

	// Check temp files
	tempPatterns := []struct {
		pattern string
		desc    string
	}{
		{"/tmp/meshx-desktop", "Temp desktop binary"},
		{"/tmp/meshx-test-build", "Temp test build"},
		{"/tmp/meshx-manager.log", "Temp manager log"},
		{"/tmp/meshx-piv-debug.log", "Temp PIV debug log"},
		{"/tmp/MESHX.app", "Temp app bundle"},
	}

	for _, tp := range tempPatterns {
		if item := s.checkPath(tp.pattern, tp.desc); item != nil {
			item.Risk = RiskLow
			item.Action = "Delete (temporary file)"
			result.Items = append(result.Items, *item)
			result.TempFiles = append(result.TempFiles, *item)
		}
	}

	// Check temp directories
	tmpDirs := []struct {
		path string
		desc string
	}{
		{"/tmp/meshx-manager", "Temp manager directory"},
		{"/tmp/meshx-test-empty", "Empty test directory"},
	}

	for _, td := range tmpDirs {
		if item := s.checkDirectory(td.path, td.desc, "Temp directory from testing"); item != nil {
			item.Risk = RiskLow
			item.Action = "Delete (temporary directory)"
			if item.RequiresSudo {
				result.RootOwned = append(result.RootOwned, *item)
				item.Risk = RiskMedium
			}
			result.Items = append(result.Items, *item)
			result.TempDirs = append(result.TempDirs, *item)
		}
	}

	// Check root-owned directories
	rootDirs := []struct {
		path string
		desc string
	}{
		{filepath.Join(s.homeDir, ".meshx"), "Hidden meshx directory (root-owned)"},
		{filepath.Join(s.homeDir, "Library", "Application Support", "MESHX"), "Desktop app directory (root-owned)"},
	}

	for _, rd := range rootDirs {
		if item := s.checkDirectory(rd.path, rd.desc, ""); item != nil {
			if item.RequiresSudo {
				item.Risk = RiskCritical
				item.Action = "Requires sudo to delete - verify not in use"
				result.RootOwned = append(result.RootOwned, *item)
				result.Items = append(result.Items, *item)
			}
		}
	}

	// Check keychain entries
	keychainEntries := []struct {
		service string
		account string
		desc    string
	}{
		{"meshx-manager", "meshx:provider:do:token", "v1 DigitalOcean API token"},
		{"meshx-manager", "meshx:manager:secure-db-key", "v1 secure database key"},
	}

	for _, ke := range keychainEntries {
		if item := s.checkKeychainEntry(ke.service, ke.account, ke.desc); item != nil {
			item.Risk = RiskMedium
			item.Action = "Export value first, then delete (v2 uses file-based credential storage)"
			result.Items = append(result.Items, *item)
			result.Keychains = append(result.Keychains, *item)
		}
	}

	// Calculate totals
	result.TotalItems = len(result.Items)
	for _, item := range result.Items {
		result.TotalSize += item.Size
	}

	return result, nil
}

// checkDirectory checks if a directory exists and gathers info.
func (s *Scanner) checkDirectory(path, description, details string) *Item {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}

	if !info.IsDir() {
		return nil
	}

	item := &Item{
		ID:          generateID(path),
		Type:        ItemTypeDirectory,
		Path:        path,
		Description: description,
		ModTime:     info.ModTime(),
		Owner:       getOwner(path),
	}

	// Calculate size and get contents
	var contents []string
	var totalSize int64
	filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if p != path {
			rel, _ := filepath.Rel(path, p)
			if info.IsDir() {
				contents = append(contents, rel+"/")
			} else {
				contents = append(contents, fmt.Sprintf("%s (%s)", rel, formatSize(info.Size())))
				totalSize += info.Size()
			}
		}
		return nil
	})

	item.Size = totalSize
	item.Contents = contents
	item.RequiresSudo = item.Owner == "root" || !isWritable(path)

	if details != "" {
		item.Description = description + " - " + details
	}

	return item
}

// checkBinary checks if a binary file exists.
func (s *Scanner) checkBinary(path, description string) *Item {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}

	if info.IsDir() {
		return nil
	}

	return &Item{
		ID:          generateID(path),
		Type:        ItemTypeBinary,
		Path:        path,
		Description: description,
		Size:        info.Size(),
		ModTime:     info.ModTime(),
		Owner:       getOwner(path),
		RequiresSudo: !isWritable(path),
	}
}

// checkPath checks if a path (file or directory) exists.
func (s *Scanner) checkPath(path, description string) *Item {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}

	itemType := ItemTypeTempFile
	if info.IsDir() {
		itemType = ItemTypeTempDir
	}

	return &Item{
		ID:          generateID(path),
		Type:        itemType,
		Path:        path,
		Description: description,
		Size:        info.Size(),
		ModTime:     info.ModTime(),
		Owner:       getOwner(path),
		RequiresSudo: !isWritable(path),
	}
}

// checkKeychainEntry checks if a keychain entry exists.
func (s *Scanner) checkKeychainEntry(service, account, description string) *Item {
	// Use security command to check if entry exists
	cmd := exec.Command("security", "find-generic-password", "-s", service, "-a", account)
	err := cmd.Run()
	if err != nil {
		return nil
	}

	return &Item{
		ID:          generateID(service + ":" + account),
		Type:        ItemTypeKeychain,
		Path:        fmt.Sprintf("keychain://%s/%s", service, account),
		Description: description,
		Owner:       "keychain",
		Risk:        RiskMedium,
		Action:      "Delete from keychain",
	}
}

// Delete removes an item (file, directory, or keychain entry).
func Delete(item *Item) error {
	switch item.Type {
	case ItemTypeKeychain:
		// Parse service and account from path
		parts := strings.Split(strings.TrimPrefix(item.Path, "keychain://"), "/")
		if len(parts) != 2 {
			return fmt.Errorf("invalid keychain path: %s", item.Path)
		}
		cmd := exec.Command("security", "delete-generic-password", "-s", parts[0], "-a", parts[1])
		return cmd.Run()

	case ItemTypeDirectory, ItemTypeTempDir:
		return os.RemoveAll(item.Path)

	case ItemTypeBinary, ItemTypeTempFile:
		return os.Remove(item.Path)

	default:
		return fmt.Errorf("unknown item type: %s", item.Type)
	}
}

// Archive creates a backup of an item before deletion.
func Archive(item *Item, backupDir string) (string, error) {
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}

	timestamp := time.Now().Format("20060102-150405")
	baseName := filepath.Base(item.Path)
	archivePath := filepath.Join(backupDir, fmt.Sprintf("%s-%s.tar.gz", baseName, timestamp))

	// Use tar to create archive
	cmd := exec.Command("tar", "-czf", archivePath, "-C", filepath.Dir(item.Path), baseName)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("create archive: %w", err)
	}

	return archivePath, nil
}

// ExportKeychainValue exports the value of a keychain entry.
func ExportKeychainValue(service, account string) (string, error) {
	cmd := exec.Command("security", "find-generic-password", "-s", service, "-a", account, "-w")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("export keychain value: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Helper functions

func generateID(path string) string {
	// Create a simple hash-like ID
	h := 0
	for _, c := range path {
		h = h*31 + int(c)
	}
	return fmt.Sprintf("item-%08x", uint32(h))
}

func getOwner(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "unknown"
	}

	// On macOS/Linux, try to get owner from stat
	cmd := exec.Command("stat", "-f", "%Su", path)
	out, err := cmd.Output()
	if err != nil {
		// Fallback: check if we can write
		if isWritable(path) {
			return os.Getenv("USER")
		}
		return "unknown"
	}

	_ = info // Silence unused warning
	return strings.TrimSpace(string(out))
}

func isWritable(path string) bool {
	// Try to open file for writing to check permission
	info, err := os.Stat(path)
	if err != nil {
		return false
	}

	if info.IsDir() {
		// For directories, try to create a temp file
		testPath := filepath.Join(path, ".meshx-write-test")
		f, err := os.Create(testPath)
		if err != nil {
			return false
		}
		f.Close()
		os.Remove(testPath)
		return true
	}

	// For files, check if we can open for writing
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

func formatSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	if size < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
	if size < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
	}
	return fmt.Sprintf("%.1f GB", float64(size)/(1024*1024*1024))
}
