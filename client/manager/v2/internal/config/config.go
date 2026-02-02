// Package config provides configuration management for the MESHX Manager.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds the application configuration.
type Config struct {
	// BindAddr is the address to bind the HTTP server to.
	// Defaults to 127.0.0.1:9090 for security.
	BindAddr string

	// DataDir is the directory for storing data files.
	// Includes SQLite database, audit logs, and artifacts.
	DataDir string

	// Debug enables debug logging.
	Debug bool

	// DisableYubiKey disables YubiKey requirement for testing only.
	// WARNING: Only set this in development/testing environments!
	DisableYubiKey bool

	// BinaryBaseURL is the base URL for downloading MESHX binaries.
	// Defaults to Supabase S3 storage.
	BinaryBaseURL string
}

// Default returns a Config with default values.
func Default() Config {
	homeDir, _ := os.UserHomeDir()
	dataDir := filepath.Join(homeDir, ".meshx", "manager")

	return Config{
		BindAddr: "127.0.0.1:9090",
		DataDir:  dataDir,
		Debug:    false,
	}
}

// FromEnv loads configuration from environment variables.
// Environment variables take precedence over defaults.
func FromEnv() Config {
	cfg := Default()

	if addr := os.Getenv("MESHX_BIND_ADDR"); addr != "" {
		cfg.BindAddr = addr
	}

	if dataDir := os.Getenv("MESHX_DATA_DIR"); dataDir != "" {
		cfg.DataDir = dataDir
	}

	if debug := os.Getenv("MESHX_DEBUG"); debug != "" {
		cfg.Debug = debug == "1" || strings.ToLower(debug) == "true"
	}

	// WARNING: Only for development/testing!
	if disableYK := os.Getenv("MESHX_DISABLE_YUBIKEY"); disableYK != "" {
		cfg.DisableYubiKey = disableYK == "1" || strings.ToLower(disableYK) == "true"
	}

	if binaryURL := os.Getenv("MESHX_BINARY_BASE_URL"); binaryURL != "" {
		cfg.BinaryBaseURL = binaryURL
	}

	return cfg
}

// Validate checks the configuration for errors.
func (c *Config) Validate() error {
	// Validate bind address
	host, portStr, err := net.SplitHostPort(c.BindAddr)
	if err != nil {
		return fmt.Errorf("invalid bind address %q: %w", c.BindAddr, err)
	}

	// Enforce loopback-only for security
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return errors.New("bind address must be loopback (127.0.0.1, localhost, or ::1) for security")
	}

	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid port %q: must be 1-65535", portStr)
	}

	// Validate data directory
	if c.DataDir == "" {
		return errors.New("data directory cannot be empty")
	}

	return nil
}

// EnsureDataDir creates the data directory if it doesn't exist.
func (c *Config) EnsureDataDir() error {
	if err := os.MkdirAll(c.DataDir, 0700); err != nil {
		return fmt.Errorf("failed to create data directory: %w", err)
	}
	return nil
}

// DatabasePath returns the path to the SQLite database file.
func (c *Config) DatabasePath() string {
	return filepath.Join(c.DataDir, "meshx.db")
}

// AuditLogPath returns the path to the audit log file.
func (c *Config) AuditLogPath() string {
	return filepath.Join(c.DataDir, "audit.log")
}

// ArtifactsDir returns the path to the artifacts directory.
func (c *Config) ArtifactsDir() string {
	return filepath.Join(c.DataDir, "artifacts")
}
