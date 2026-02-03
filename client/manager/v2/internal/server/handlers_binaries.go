// Package server provides binary artifact handlers for MESHX Manager.
// These handlers manage downloading and tracking of meshx-exit, meshx-relay binaries.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/web"
)

// BinaryManifest represents the manifest.json from S3.
type BinaryManifest struct {
	Version   string                    `json:"version"`
	Commit    string                    `json:"commit"`
	BuildTime string                    `json:"build_time"`
	Binaries  map[string]BinaryMetadata `json:"binaries"`
}

// BinaryMetadata contains metadata for a single binary.
type BinaryMetadata struct {
	Component string `json:"component"` // exit, relay, client
	OS        string `json:"os"`        // linux, darwin, windows
	Arch      string `json:"arch"`      // amd64, arm64
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
}

// BinaryInfo is the API response for binary information.
type BinaryInfo struct {
	Name      string `json:"name"`
	Component string `json:"component"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	URL       string `json:"url"`
	Available bool   `json:"available"` // true if downloaded locally
	LocalPath string `json:"local_path,omitempty"`
}

// BinaryStore manages binary artifacts.
type BinaryStore struct {
	mu           sync.RWMutex
	baseURL      string
	downloadDir  string
	cachedManifest *BinaryManifest
	cacheTime    time.Time
	cacheTTL     time.Duration
}

// NewBinaryStore creates a new BinaryStore.
func NewBinaryStore(baseURL, downloadDir string) *BinaryStore {
	return &BinaryStore{
		baseURL:     baseURL,
		downloadDir: downloadDir,
		cacheTTL:    5 * time.Minute,
	}
}

// DefaultBinaryBaseURL is the default S3 URL for binaries.
const DefaultBinaryBaseURL = "https://bhotnanemjajekruvgpl.supabase.co/storage/v1/object/public/MeshX/binaries"

// FetchManifest fetches the manifest from S3.
func (s *BinaryStore) FetchManifest(ctx context.Context, version string) (*BinaryManifest, error) {
	s.mu.RLock()
	if s.cachedManifest != nil && time.Since(s.cacheTime) < s.cacheTTL {
		manifest := s.cachedManifest
		s.mu.RUnlock()
		return manifest, nil
	}
	s.mu.RUnlock()

	url := fmt.Sprintf("%s/%s/manifest.json", s.baseURL, version)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch manifest: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("manifest not found (status %d)", resp.StatusCode)
	}

	var manifest BinaryManifest
	if err := json.NewDecoder(resp.Body).Decode(&manifest); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}

	s.mu.Lock()
	s.cachedManifest = &manifest
	s.cacheTime = time.Now()
	s.mu.Unlock()

	return &manifest, nil
}

// ListBinaries returns all available binaries with their download status.
func (s *BinaryStore) ListBinaries(ctx context.Context, version string) ([]BinaryInfo, error) {
	manifest, err := s.FetchManifest(ctx, version)
	if err != nil {
		return nil, err
	}

	var binaries []BinaryInfo
	for name, meta := range manifest.Binaries {
		info := BinaryInfo{
			Name:      name,
			Component: meta.Component,
			OS:        meta.OS,
			Arch:      meta.Arch,
			Size:      meta.Size,
			SHA256:    meta.SHA256,
			URL:       fmt.Sprintf("%s/%s/%s", s.baseURL, version, name),
		}

		// Check if downloaded locally
		localPath := filepath.Join(s.downloadDir, version, name)
		if _, err := os.Stat(localPath); err == nil {
			info.Available = true
			info.LocalPath = localPath
		}

		binaries = append(binaries, info)
	}

	return binaries, nil
}

// DownloadBinary downloads a binary from S3 and verifies its checksum.
func (s *BinaryStore) DownloadBinary(ctx context.Context, version, name string) (string, error) {
	manifest, err := s.FetchManifest(ctx, version)
	if err != nil {
		return "", fmt.Errorf("fetch manifest: %w", err)
	}

	meta, ok := manifest.Binaries[name]
	if !ok {
		return "", fmt.Errorf("binary %s not found in manifest", name)
	}

	// Create version directory
	versionDir := filepath.Join(s.downloadDir, version)
	if err := os.MkdirAll(versionDir, 0755); err != nil {
		return "", fmt.Errorf("create directory: %w", err)
	}

	localPath := filepath.Join(versionDir, name)

	// Check if already downloaded with correct checksum
	if existing, err := os.Open(localPath); err == nil {
		hash := sha256.New()
		io.Copy(hash, existing)
		existing.Close()
		if hex.EncodeToString(hash.Sum(nil)) == meta.SHA256 {
			return localPath, nil // Already downloaded and valid
		}
		os.Remove(localPath) // Invalid checksum, re-download
	}

	// Download
	url := fmt.Sprintf("%s/%s/%s", s.baseURL, version, name)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download binary: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed (status %d)", resp.StatusCode)
	}

	// Write to temp file with checksum verification
	tmpPath := localPath + ".tmp"
	tmpFile, err := os.Create(tmpPath)
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}

	hash := sha256.New()
	writer := io.MultiWriter(tmpFile, hash)

	_, err = io.Copy(writer, resp.Body)
	tmpFile.Close()

	if err != nil {
		os.Remove(tmpPath)
		return "", fmt.Errorf("write binary: %w", err)
	}

	// Verify checksum
	actualHash := hex.EncodeToString(hash.Sum(nil))
	if actualHash != meta.SHA256 {
		os.Remove(tmpPath)
		return "", fmt.Errorf("checksum mismatch: expected %s, got %s", meta.SHA256, actualHash)
	}

	// Make executable
	if err := os.Chmod(tmpPath, 0755); err != nil {
		os.Remove(tmpPath)
		return "", fmt.Errorf("chmod: %w", err)
	}

	// Rename to final path
	if err := os.Rename(tmpPath, localPath); err != nil {
		os.Remove(tmpPath)
		return "", fmt.Errorf("rename: %w", err)
	}

	return localPath, nil
}

// GetBinaryForNode returns the appropriate binary for a node's OS/arch.
func (s *BinaryStore) GetBinaryForNode(ctx context.Context, version, component, osName, arch string) (*BinaryInfo, error) {
	binaries, err := s.ListBinaries(ctx, version)
	if err != nil {
		return nil, err
	}

	targetName := fmt.Sprintf("meshx-%s-%s-%s", component, osName, arch)
	if osName == "windows" {
		targetName += ".exe"
	}

	for _, bin := range binaries {
		if bin.Name == targetName {
			return &bin, nil
		}
	}

	return nil, fmt.Errorf("binary not found: %s", targetName)
}

// ListVersions returns available binary versions from S3.
// It first tries to fetch versions.json, then falls back to checking known versions.
func (s *BinaryStore) ListVersions(ctx context.Context) ([]string, error) {
	client := &http.Client{Timeout: 10 * time.Second}

	// First, try to fetch versions.json from the bucket root
	versionsURL := fmt.Sprintf("%s/versions.json", s.baseURL)
	req, err := http.NewRequestWithContext(ctx, "GET", versionsURL, nil)
	if err == nil {
		resp, err := client.Do(req)
		if err == nil && resp.StatusCode == http.StatusOK {
			defer resp.Body.Close()
			var versionsData struct {
				Versions []string `json:"versions"`
			}
			if json.NewDecoder(resp.Body).Decode(&versionsData) == nil && len(versionsData.Versions) > 0 {
				sortVersions(versionsData.Versions)
				return versionsData.Versions, nil
			}
		}
		if resp != nil {
			resp.Body.Close()
		}
	}

	// Fallback: Check known version directories
	knownVersions := []string{"dev", "latest"}

	// Check a limited set of common semver versions
	for major := 0; major <= 2; major++ {
		for minor := 0; minor <= 20; minor++ {
			for patch := 0; patch <= 5; patch++ {
				knownVersions = append(knownVersions, fmt.Sprintf("v%d.%d.%d", major, minor, patch))
			}
		}
	}

	var validVersions []string

	// Use a semaphore to limit concurrent requests
	sem := make(chan struct{}, 10)
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, version := range knownVersions {
		wg.Add(1)
		go func(v string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			url := fmt.Sprintf("%s/%s/manifest.json", s.baseURL, v)
			req, err := http.NewRequestWithContext(ctx, "HEAD", url, nil)
			if err != nil {
				return
			}

			resp, err := client.Do(req)
			if err != nil {
				return
			}
			resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				mu.Lock()
				validVersions = append(validVersions, v)
				mu.Unlock()
			}
		}(version)
	}

	wg.Wait()

	// Sort: dev first, then latest, then semver in reverse order
	sortVersions(validVersions)

	return validVersions, nil
}

// sortVersions sorts versions with dev first, latest second, then semver descending.
func sortVersions(versions []string) {
	// Simple sort - put dev and latest first, then reverse sort others
	devIdx := -1
	latestIdx := -1
	var semvers []string

	for _, v := range versions {
		if v == "dev" {
			devIdx = 0
		} else if v == "latest" {
			latestIdx = 0
		} else {
			semvers = append(semvers, v)
		}
	}

	// Sort semvers in reverse (newest first)
	for i := 0; i < len(semvers)-1; i++ {
		for j := i + 1; j < len(semvers); j++ {
			if semvers[j] > semvers[i] {
				semvers[i], semvers[j] = semvers[j], semvers[i]
			}
		}
	}

	// Rebuild versions slice
	result := make([]string, 0, len(versions))
	if devIdx >= 0 {
		result = append(result, "dev")
	}
	if latestIdx >= 0 {
		result = append(result, "latest")
	}
	result = append(result, semvers...)

	copy(versions, result)
}

// handleAPIBinariesVersions returns the list of available binary versions.
// GET /api/binaries/versions
func (s *Server) handleAPIBinariesVersions(w http.ResponseWriter, r *http.Request) {
	if s.binaryStore == nil {
		apiError(w, http.StatusServiceUnavailable, "Binary store not configured")
		return
	}

	versions, err := s.binaryStore.ListVersions(r.Context())
	if err != nil {
		apiError(w, http.StatusBadGateway, "Failed to fetch versions: "+err.Error())
		return
	}

	// If no versions found, return defaults
	if len(versions) == 0 {
		versions = []string{"dev", "latest"}
	}

	apiSuccess(w, map[string][]string{
		"versions": versions,
	})
}

// handleAPIBinariesList returns the list of available binaries.
// GET /api/binaries?version=latest
func (s *Server) handleAPIBinariesList(w http.ResponseWriter, r *http.Request) {
	version := r.URL.Query().Get("version")
	if version == "" {
		version = "latest"
	}

	if s.binaryStore == nil {
		apiError(w, http.StatusServiceUnavailable, "Binary store not configured")
		return
	}

	binaries, err := s.binaryStore.ListBinaries(r.Context(), version)
	if err != nil {
		apiError(w, http.StatusBadGateway, "Failed to fetch binaries: "+err.Error())
		return
	}

	apiSuccess(w, map[string]interface{}{
		"version":  version,
		"binaries": binaries,
	})
}

// handleAPIBinariesManifest returns the manifest for a version.
// GET /api/binaries/manifest?version=latest
func (s *Server) handleAPIBinariesManifest(w http.ResponseWriter, r *http.Request) {
	version := r.URL.Query().Get("version")
	if version == "" {
		version = "latest"
	}

	if s.binaryStore == nil {
		apiError(w, http.StatusServiceUnavailable, "Binary store not configured")
		return
	}

	manifest, err := s.binaryStore.FetchManifest(r.Context(), version)
	if err != nil {
		apiError(w, http.StatusBadGateway, "Failed to fetch manifest: "+err.Error())
		return
	}

	apiSuccess(w, manifest)
}

// handleAPIBinariesDownload downloads a specific binary.
// POST /api/binaries/download
func (s *Server) handleAPIBinariesDownload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version string `json:"version"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.Version == "" {
		req.Version = "latest"
	}
	if req.Name == "" {
		apiError(w, http.StatusBadRequest, "Binary name is required")
		return
	}

	if s.binaryStore == nil {
		apiError(w, http.StatusServiceUnavailable, "Binary store not configured")
		return
	}

	localPath, err := s.binaryStore.DownloadBinary(r.Context(), req.Version, req.Name)
	if err != nil {
		apiError(w, http.StatusBadGateway, "Failed to download binary: "+err.Error())
		return
	}

	apiSuccess(w, map[string]string{
		"message":    "Binary downloaded successfully",
		"local_path": localPath,
	})
}

// handleAPIBinariesForNode returns the appropriate binary for a node.
// GET /api/binaries/for-node?component=exit&os=linux&arch=amd64&version=latest
func (s *Server) handleAPIBinariesForNode(w http.ResponseWriter, r *http.Request) {
	component := r.URL.Query().Get("component")
	osName := r.URL.Query().Get("os")
	arch := r.URL.Query().Get("arch")
	version := r.URL.Query().Get("version")

	if component == "" {
		apiError(w, http.StatusBadRequest, "component is required (exit, relay, client)")
		return
	}
	if osName == "" {
		osName = "linux"
	}
	if arch == "" {
		arch = "amd64"
	}
	if version == "" {
		version = "latest"
	}

	if s.binaryStore == nil {
		apiError(w, http.StatusServiceUnavailable, "Binary store not configured")
		return
	}

	info, err := s.binaryStore.GetBinaryForNode(r.Context(), version, component, osName, arch)
	if err != nil {
		apiError(w, http.StatusNotFound, err.Error())
		return
	}

	apiSuccess(w, info)
}

// handleAPIBinariesInstallScript generates an installation script for a node.
// GET /api/binaries/install-script?component=exit&version=latest
func (s *Server) handleAPIBinariesInstallScript(w http.ResponseWriter, r *http.Request) {
	component := r.URL.Query().Get("component")
	version := r.URL.Query().Get("version")

	if component == "" {
		apiError(w, http.StatusBadRequest, "component is required (exit, relay)")
		return
	}
	if version == "" {
		version = "latest"
	}

	if s.binaryStore == nil {
		apiError(w, http.StatusServiceUnavailable, "Binary store not configured")
		return
	}

	baseURL := s.binaryStore.baseURL

	script := fmt.Sprintf(`#!/bin/bash
# MESHX %s Node Installation Script
# Version: %s
# Generated: %s

set -e

COMPONENT="%s"
VERSION="%s"
BASE_URL="%s"
INSTALL_DIR="/usr/local/bin"
CONFIG_DIR="/etc/meshx"
DATA_DIR="/var/lib/meshx"

# Detect OS and architecture
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
case $ARCH in
    x86_64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *) echo "Unsupported architecture: $ARCH"; exit 1 ;;
esac

BINARY_NAME="meshx-${COMPONENT}-${OS}-${ARCH}"
BINARY_URL="${BASE_URL}/${VERSION}/${BINARY_NAME}"
MANIFEST_URL="${BASE_URL}/${VERSION}/manifest.json"

echo "Installing MESHX $COMPONENT ($VERSION) for $OS/$ARCH..."

# Download manifest and get checksum
echo "Fetching manifest..."
MANIFEST=$(curl -fsSL "$MANIFEST_URL")
EXPECTED_SHA256=$(echo "$MANIFEST" | grep -A5 "\"$BINARY_NAME\"" | grep sha256 | cut -d'"' -f4)

if [ -z "$EXPECTED_SHA256" ]; then
    echo "Error: Could not find checksum for $BINARY_NAME in manifest"
    exit 1
fi

# Create directories
sudo mkdir -p "$INSTALL_DIR" "$CONFIG_DIR" "$DATA_DIR"

# Download binary
echo "Downloading $BINARY_NAME..."
TMP_FILE=$(mktemp)
curl -fsSL "$BINARY_URL" -o "$TMP_FILE"

# Verify checksum
echo "Verifying checksum..."
ACTUAL_SHA256=$(sha256sum "$TMP_FILE" | cut -d' ' -f1)
if [ "$ACTUAL_SHA256" != "$EXPECTED_SHA256" ]; then
    echo "Error: Checksum mismatch!"
    echo "  Expected: $EXPECTED_SHA256"
    echo "  Actual:   $ACTUAL_SHA256"
    rm -f "$TMP_FILE"
    exit 1
fi

# Install
echo "Installing to $INSTALL_DIR/meshx-$COMPONENT..."
sudo mv "$TMP_FILE" "$INSTALL_DIR/meshx-$COMPONENT"
sudo chmod 755 "$INSTALL_DIR/meshx-$COMPONENT"

# Create systemd service
echo "Creating systemd service..."
sudo tee /etc/systemd/system/meshx-$COMPONENT.service > /dev/null << EOF
[Unit]
Description=MESHX ${COMPONENT^} Node
After=network.target

[Service]
Type=simple
ExecStart=$INSTALL_DIR/meshx-$COMPONENT --config $CONFIG_DIR/config.yaml
Restart=always
RestartSec=5
User=meshx
Group=meshx
WorkingDirectory=$DATA_DIR

[Install]
WantedBy=multi-user.target
EOF

# Create user if not exists
if ! id meshx >/dev/null 2>&1; then
    sudo useradd -r -s /bin/false -d "$DATA_DIR" meshx
fi
sudo chown -R meshx:meshx "$DATA_DIR"

echo ""
echo "Installation complete!"
echo ""
echo "Next steps:"
echo "  1. Copy your config.yaml to $CONFIG_DIR/config.yaml"
echo "  2. Enable and start the service:"
echo "     sudo systemctl enable meshx-$COMPONENT"
echo "     sudo systemctl start meshx-$COMPONENT"
echo ""
echo "Check status with: sudo systemctl status meshx-$COMPONENT"
`, strings.Title(component), version, time.Now().UTC().Format(time.RFC3339), component, version, baseURL)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"install-meshx-%s.sh\"", component))
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(script))
}

// handleBinariesPage renders the binaries download page.
func (s *Server) handleBinariesPage(w http.ResponseWriter, r *http.Request) {
	data := web.PageData{
		Title:    "Binary Artifacts",
		ActiveNav: "binaries",
	}

	if err := s.renderPageWithFlash(w, r, "binaries", data); err != nil {
		http.Error(w, "Failed to render page", http.StatusInternalServerError)
	}
}
