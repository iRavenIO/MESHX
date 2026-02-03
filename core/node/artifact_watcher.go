// Package node provides the artifact watcher for processing admin-signed artifacts.
package node

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/iRavenIO/MESHX/admin/core"
	"go.uber.org/zap"
)

const (
	// DefaultArtifactDir is the base directory for artifacts on nodes.
	DefaultArtifactDir = "/var/lib/meshx/artifacts"
	// PendingSubdir is where Manager drops new artifacts.
	PendingSubdir = "pending"
	// ProcessedSubdir is where successfully applied artifacts are moved.
	ProcessedSubdir = "processed"
	// FailedSubdir is where failed artifacts are moved with error details.
	FailedSubdir = "failed"
	// ArtifactExtension is the file extension for artifact files.
	ArtifactExtension = ".artifact"
	// FileSettleDelay is the time to wait after last write before processing.
	FileSettleDelay = 100 * time.Millisecond
)

// ArtifactWatcherConfig configures the artifact watcher.
type ArtifactWatcherConfig struct {
	BaseDir string      // Base directory (default: /var/lib/meshx/artifacts)
	Logger  *zap.Logger // Logger instance
}

// DefaultArtifactWatcherConfig returns default configuration.
func DefaultArtifactWatcherConfig() ArtifactWatcherConfig {
	return ArtifactWatcherConfig{
		BaseDir: DefaultArtifactDir,
	}
}

// ArtifactWatcher watches for incoming admin artifacts and processes them.
type ArtifactWatcher struct {
	node         *Node
	baseDir      string
	pendingDir   string
	processedDir string
	failedDir    string
	logger       *zap.Logger

	watcher *fsnotify.Watcher

	// Track files being written (debounce)
	pendingFiles map[string]time.Time
	pendingMu    sync.Mutex

	// Metrics
	artifactsProcessed uint64
	artifactsFailed    uint64
	mu                 sync.RWMutex
}

// NewArtifactWatcher creates a new artifact watcher.
func NewArtifactWatcher(node *Node, config ArtifactWatcherConfig) (*ArtifactWatcher, error) {
	if node == nil {
		return nil, fmt.Errorf("node cannot be nil")
	}

	if config.BaseDir == "" {
		config.BaseDir = DefaultArtifactDir
	}

	logger := config.Logger
	if logger == nil {
		logger = zap.NewNop()
	}

	w := &ArtifactWatcher{
		node:         node,
		baseDir:      config.BaseDir,
		pendingDir:   filepath.Join(config.BaseDir, PendingSubdir),
		processedDir: filepath.Join(config.BaseDir, ProcessedSubdir),
		failedDir:    filepath.Join(config.BaseDir, FailedSubdir),
		logger:       logger.With(zap.String("component", "artifact_watcher")),
		pendingFiles: make(map[string]time.Time),
	}

	return w, nil
}

// Start begins watching for artifacts. Blocks until context is cancelled.
func (w *ArtifactWatcher) Start(ctx context.Context) error {
	// Create directories
	if err := w.ensureDirectories(); err != nil {
		return fmt.Errorf("failed to create artifact directories: %w", err)
	}

	// Process any pending artifacts from previous run
	if err := w.ProcessPending(); err != nil {
		w.logger.Warn("Error processing pending artifacts on startup", zap.Error(err))
	}

	// Create fsnotify watcher
	var err error
	w.watcher, err = fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("failed to create fsnotify watcher: %w", err)
	}
	defer w.watcher.Close()

	// Watch pending directory
	if err := w.watcher.Add(w.pendingDir); err != nil {
		return fmt.Errorf("failed to watch pending directory: %w", err)
	}

	w.logger.Info("Artifact watcher started",
		zap.String("pending_dir", w.pendingDir))

	// Start debounce processor
	go w.debounceProcessor(ctx)

	// Watch loop
	for {
		select {
		case <-ctx.Done():
			w.logger.Info("Artifact watcher stopped")
			return ctx.Err()

		case event, ok := <-w.watcher.Events:
			if !ok {
				return fmt.Errorf("watcher events channel closed")
			}
			w.handleFsEvent(event)

		case err, ok := <-w.watcher.Errors:
			if !ok {
				return fmt.Errorf("watcher errors channel closed")
			}
			w.logger.Error("Watcher error", zap.Error(err))
		}
	}
}

// handleFsEvent handles filesystem events.
func (w *ArtifactWatcher) handleFsEvent(event fsnotify.Event) {
	// Only care about Create and Write events
	if event.Op&(fsnotify.Create|fsnotify.Write) == 0 {
		return
	}

	// Only process .artifact files
	if !strings.HasSuffix(event.Name, ArtifactExtension) {
		return
	}

	// Debounce: record file and wait for it to settle
	w.pendingMu.Lock()
	w.pendingFiles[event.Name] = time.Now()
	w.pendingMu.Unlock()

	w.logger.Debug("Artifact file detected", zap.String("path", event.Name))
}

// debounceProcessor processes files after they've settled.
func (w *ArtifactWatcher) debounceProcessor(ctx context.Context) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.processSettledFiles()
		}
	}
}

// processSettledFiles processes files that have settled (no writes for FileSettleDelay).
func (w *ArtifactWatcher) processSettledFiles() {
	w.pendingMu.Lock()
	defer w.pendingMu.Unlock()

	now := time.Now()
	for path, lastWrite := range w.pendingFiles {
		if now.Sub(lastWrite) >= FileSettleDelay {
			// File has settled, process it
			delete(w.pendingFiles, path)

			go func(p string) {
				if err := w.ProcessArtifact(p); err != nil {
					w.logger.Error("Failed to process artifact",
						zap.String("path", p),
						zap.Error(err))
				}
			}(path)
		}
	}
}

// ProcessArtifact processes a single artifact file.
func (w *ArtifactWatcher) ProcessArtifact(path string) error {
	w.logger.Info("Processing artifact", zap.String("path", path))

	// Read file
	data, err := os.ReadFile(path)
	if err != nil {
		w.moveToFailed(path, fmt.Errorf("failed to read file: %w", err))
		return err
	}

	// Deserialize artifact to log info
	artifact, err := core.DeserializeArtifact(data)
	if err != nil {
		w.moveToFailed(path, fmt.Errorf("failed to deserialize: %w", err))
		w.incrementFailed()
		return err
	}

	w.logger.Info("Artifact deserialized",
		zap.Uint64("epoch", artifact.Epoch),
		zap.String("type", artifact.Type.String()))

	// Apply artifact to node (validates signature and epoch internally)
	if err := w.node.ApplyAdminArtifact(data); err != nil {
		w.moveToFailed(path, fmt.Errorf("failed to apply: %w", err))
		w.incrementFailed()
		return err
	}

	// Gossip artifact to neighbors (P0 priority)
	if err := w.node.SendAdminArtifact(data); err != nil {
		// Log but don't fail - artifact was applied locally
		w.logger.Warn("Failed to gossip artifact", zap.Error(err))
	}

	// Move to processed
	w.moveToProcessed(path, artifact)
	w.incrementProcessed()

	w.logger.Info("Artifact processed successfully",
		zap.Uint64("epoch", artifact.Epoch),
		zap.String("type", artifact.Type.String()),
		zap.Uint64("total_processed", w.GetProcessedCount()))

	return nil
}

// ProcessPending processes all artifacts in the pending directory.
func (w *ArtifactWatcher) ProcessPending() error {
	entries, err := os.ReadDir(w.pendingDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // No pending directory yet
		}
		return err
	}

	var lastErr error
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ArtifactExtension) {
			continue
		}

		path := filepath.Join(w.pendingDir, entry.Name())
		if err := w.ProcessArtifact(path); err != nil {
			lastErr = err
			w.logger.Error("Failed to process pending artifact",
				zap.String("path", path),
				zap.Error(err))
		}
	}

	return lastErr
}

// ensureDirectories creates required directories.
func (w *ArtifactWatcher) ensureDirectories() error {
	dirs := []string{w.pendingDir, w.processedDir, w.failedDir}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("failed to create %s: %w", dir, err)
		}
	}
	return nil
}

// moveToProcessed moves a successfully processed artifact.
func (w *ArtifactWatcher) moveToProcessed(path string, artifact *core.Artifact) {
	timestamp := time.Now().UTC().Format(time.RFC3339)
	filename := fmt.Sprintf("%s_%d_%s%s",
		timestamp,
		artifact.Epoch,
		artifact.Type.String(),
		ArtifactExtension)
	destPath := filepath.Join(w.processedDir, filename)

	if err := os.Rename(path, destPath); err != nil {
		w.logger.Error("Failed to move artifact to processed",
			zap.String("src", path),
			zap.String("dest", destPath),
			zap.Error(err))
	}
}

// moveToFailed moves a failed artifact and writes error details.
func (w *ArtifactWatcher) moveToFailed(path string, processErr error) {
	timestamp := time.Now().UTC().Format(time.RFC3339)
	basename := filepath.Base(path)
	destPath := filepath.Join(w.failedDir, fmt.Sprintf("%s_%s", timestamp, basename))

	if err := os.Rename(path, destPath); err != nil {
		w.logger.Error("Failed to move artifact to failed",
			zap.String("src", path),
			zap.String("dest", destPath),
			zap.Error(err))
		return
	}

	// Write error file
	errorPath := destPath + ".error"
	errorContent := fmt.Sprintf("Time: %s\nError: %v\n", timestamp, processErr)
	if err := os.WriteFile(errorPath, []byte(errorContent), 0644); err != nil {
		w.logger.Error("Failed to write error file", zap.Error(err))
	}
}

// incrementProcessed increments the processed counter.
func (w *ArtifactWatcher) incrementProcessed() {
	w.mu.Lock()
	w.artifactsProcessed++
	w.mu.Unlock()
}

// incrementFailed increments the failed counter.
func (w *ArtifactWatcher) incrementFailed() {
	w.mu.Lock()
	w.artifactsFailed++
	w.mu.Unlock()
}

// GetProcessedCount returns the number of processed artifacts.
func (w *ArtifactWatcher) GetProcessedCount() uint64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.artifactsProcessed
}

// GetFailedCount returns the number of failed artifacts.
func (w *ArtifactWatcher) GetFailedCount() uint64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.artifactsFailed
}

// GetStats returns watcher statistics.
func (w *ArtifactWatcher) GetStats() (processed, failed uint64) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.artifactsProcessed, w.artifactsFailed
}
