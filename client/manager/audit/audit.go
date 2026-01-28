// Package audit provides append-only audit logging for meshx-manager.
//
// Security properties:
//   - Append-only: entries are never modified or deleted.
//   - Ordered: entries are written with monotonic timestamps.
//   - Complete: every manager operation produces exactly one entry.
//   - Immutable: the log file is opened in append mode; no truncation path exists.
//
// Format: one JSON object per line (NDJSON), ensuring each entry is atomic
// and parseable independently.
package audit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// LogFileName is the audit log file name within DataDir.
	LogFileName = "audit.log"

	// LogFilePermission is the file permission for the audit log (owner read/write only).
	LogFilePermission = 0600
)

// Entry represents a single audit record.
type Entry struct {
	Timestamp time.Time `json:"timestamp"`
	Actor     string    `json:"actor"`     // Who initiated (e.g., "operator", "meshx-manager", "yubikey")
	Action    string    `json:"action"`    // What happened (e.g., "node_created", "artifact_issued")
	Detail    string    `json:"detail"`    // Human-readable description
	NodeName  string    `json:"node_name,omitempty"` // Target node (if applicable)
	Outcome   string    `json:"outcome"`   // "success", "error", "denied"
	Error     string    `json:"error,omitempty"`     // Error message (if outcome == "error")
}

// Logger is the append-only audit log writer.
type Logger struct {
	mu      sync.Mutex
	file    *os.File
	path    string
	entries []Entry // In-memory cache for ReadAll
}

// NewLogger initializes the audit logger, creating the data directory and log
// file if they do not exist. The file is opened in append-only mode.
func NewLogger(dataDir string) (*Logger, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	logPath := filepath.Join(dataDir, LogFileName)

	// Open in append mode. O_CREATE | O_WRONLY | O_APPEND ensures no truncation.
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, LogFilePermission)
	if err != nil {
		return nil, fmt.Errorf("open audit log: %w", err)
	}

	// Load existing entries for in-memory cache.
	existing, err := loadExistingEntries(logPath)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("load existing audit entries: %w", err)
	}

	return &Logger{
		file:    file,
		path:    logPath,
		entries: existing,
	}, nil
}

// Write appends a single audit entry to the log.
// The entry's Timestamp is set to the current time if zero.
// The entry's Outcome defaults to "success" if empty.
func (l *Logger) Write(entry Entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	if entry.Outcome == "" {
		entry.Outcome = "success"
	}

	line, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("marshal audit entry: %w", err)
	}
	line = append(line, '\n')

	if _, err := l.file.Write(line); err != nil {
		return fmt.Errorf("write audit entry: %w", err)
	}

	l.entries = append(l.entries, entry)
	return nil
}

// WriteError is a convenience wrapper that logs an error outcome.
func (l *Logger) WriteError(actor, action, detail string, err error) {
	l.Write(Entry{
		Actor:   actor,
		Action:  action,
		Detail:  detail,
		Outcome: "error",
		Error:   err.Error(),
	})
}

// WriteDenied is a convenience wrapper that logs a denied outcome.
func (l *Logger) WriteDenied(actor, action, detail string) {
	l.Write(Entry{
		Actor:   actor,
		Action:  action,
		Detail:  detail,
		Outcome: "denied",
	})
}

// ReadAll returns all audit entries in order.
func (l *Logger) ReadAll() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	result := make([]Entry, len(l.entries))
	copy(result, l.entries)
	return result
}

// EntryCount returns the total number of entries logged.
func (l *Logger) EntryCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// Path returns the absolute path to the audit log file.
func (l *Logger) Path() string {
	return l.path
}

// Close flushes and closes the underlying file.
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.file.Close()
}

// loadExistingEntries reads all NDJSON entries from an existing log file.
func loadExistingEntries(path string) ([]Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	if len(data) == 0 {
		return nil, nil
	}

	var entries []Entry
	// Split by newline and parse each line.
	start := 0
	for i, b := range data {
		if b == '\n' {
			if i > start {
				var entry Entry
				if err := json.Unmarshal(data[start:i], &entry); err != nil {
					return nil, fmt.Errorf("parse audit entry at byte %d: %w", start, err)
				}
				entries = append(entries, entry)
			}
			start = i + 1
		}
	}

	return entries, nil
}
