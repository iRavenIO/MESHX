package ssh

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// KnownHostEntry represents a known host entry.
type KnownHostEntry struct {
	Host        string
	KeyType     string
	Fingerprint string
	AddedAt     time.Time
	AddedBy     string
}

// KnownHosts manages known SSH host keys.
type KnownHosts struct {
	path    string
	entries map[string]*KnownHostEntry
	mu      sync.RWMutex
}

// NewKnownHosts creates a new KnownHosts manager.
func NewKnownHosts(path string) (*KnownHosts, error) {
	kh := &KnownHosts{
		path:    path,
		entries: make(map[string]*KnownHostEntry),
	}

	// Load existing entries
	if err := kh.load(); err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	return kh, nil
}

// load reads known_hosts from disk.
func (kh *KnownHosts) load() error {
	file, err := os.Open(kh.path)
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Format: host keytype fingerprint added_at added_by
		parts := strings.Fields(line)
		if len(parts) < 3 {
			continue
		}

		entry := &KnownHostEntry{
			Host:        parts[0],
			KeyType:     parts[1],
			Fingerprint: parts[2],
		}

		if len(parts) >= 4 {
			t, err := time.Parse(time.RFC3339, parts[3])
			if err == nil {
				entry.AddedAt = t
			}
		}

		if len(parts) >= 5 {
			entry.AddedBy = parts[4]
		}

		kh.entries[entry.Host] = entry
	}

	return scanner.Err()
}

// save writes known_hosts to disk.
func (kh *KnownHosts) save() error {
	file, err := os.OpenFile(kh.path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer file.Close()

	fmt.Fprintln(file, "# MESHX Manager Known Hosts")
	fmt.Fprintln(file, "# Format: host keytype fingerprint added_at added_by")
	fmt.Fprintln(file)

	for _, entry := range kh.entries {
		addedAt := entry.AddedAt.Format(time.RFC3339)
		addedBy := entry.AddedBy
		if addedBy == "" {
			addedBy = "unknown"
		}
		fmt.Fprintf(file, "%s %s %s %s %s\n",
			entry.Host, entry.KeyType, entry.Fingerprint, addedAt, addedBy)
	}

	return nil
}

// Get returns the entry for a host, or nil if not found.
func (kh *KnownHosts) Get(host string) *KnownHostEntry {
	kh.mu.RLock()
	defer kh.mu.RUnlock()
	return kh.entries[host]
}

// Add adds a new known host entry.
func (kh *KnownHosts) Add(host, fingerprint, keyType string) error {
	kh.mu.Lock()
	defer kh.mu.Unlock()

	kh.entries[host] = &KnownHostEntry{
		Host:        host,
		KeyType:     keyType,
		Fingerprint: fingerprint,
		AddedAt:     time.Now(),
	}

	return kh.save()
}

// AddWithOperator adds a new known host entry with operator name.
func (kh *KnownHosts) AddWithOperator(host, fingerprint, keyType, operator string) error {
	kh.mu.Lock()
	defer kh.mu.Unlock()

	kh.entries[host] = &KnownHostEntry{
		Host:        host,
		KeyType:     keyType,
		Fingerprint: fingerprint,
		AddedAt:     time.Now(),
		AddedBy:     operator,
	}

	return kh.save()
}

// Remove removes a known host entry.
func (kh *KnownHosts) Remove(host string) error {
	kh.mu.Lock()
	defer kh.mu.Unlock()

	delete(kh.entries, host)
	return kh.save()
}

// List returns all known host entries.
func (kh *KnownHosts) List() []*KnownHostEntry {
	kh.mu.RLock()
	defer kh.mu.RUnlock()

	entries := make([]*KnownHostEntry, 0, len(kh.entries))
	for _, e := range kh.entries {
		entries = append(entries, e)
	}
	return entries
}

// Exists checks if a host is in known_hosts.
func (kh *KnownHosts) Exists(host string) bool {
	kh.mu.RLock()
	defer kh.mu.RUnlock()
	_, ok := kh.entries[host]
	return ok
}

// Verify checks if a host's fingerprint matches.
func (kh *KnownHosts) Verify(host, fingerprint string) (bool, error) {
	kh.mu.RLock()
	defer kh.mu.RUnlock()

	entry, ok := kh.entries[host]
	if !ok {
		return false, ErrHostKeyUnknown
	}

	if entry.Fingerprint != fingerprint {
		return false, ErrHostKeyMismatch
	}

	return true, nil
}
