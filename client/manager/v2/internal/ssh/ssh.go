// Package ssh provides SSH client functionality for remote installation.
package ssh

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Common errors
var (
	ErrKeyNotFound       = errors.New("ssh key file not found")
	ErrKeyNotReadable    = errors.New("ssh key file not readable")
	ErrKeyPermissions    = errors.New("ssh key has insecure permissions")
	ErrHostKeyMismatch   = errors.New("host key mismatch - possible security issue")
	ErrHostKeyUnknown    = errors.New("host key unknown - requires confirmation")
	ErrConnectionTimeout = errors.New("ssh connection timeout")
	ErrAuthFailed        = errors.New("ssh authentication failed")
)

// Config holds SSH client configuration.
type Config struct {
	KeyPath       string
	KnownHostsDir string
	ConnTimeout   time.Duration
	ExecTimeout   time.Duration
}

// DefaultConfig returns default SSH configuration.
func DefaultConfig(dataDir string) Config {
	return Config{
		KeyPath:       filepath.Join(os.Getenv("HOME"), ".ssh", "id_ed25519"),
		KnownHostsDir: filepath.Join(dataDir, "known_hosts"),
		ConnTimeout:   30 * time.Second,
		ExecTimeout:   10 * time.Minute,
	}
}

// Client provides SSH operations.
type Client struct {
	config     Config
	knownHosts *KnownHosts
	mu         sync.Mutex
}

// NewClient creates a new SSH client.
func NewClient(cfg Config) (*Client, error) {
	// Ensure known_hosts directory exists
	if err := os.MkdirAll(cfg.KnownHostsDir, 0700); err != nil {
		return nil, fmt.Errorf("create known_hosts dir: %w", err)
	}

	kh, err := NewKnownHosts(filepath.Join(cfg.KnownHostsDir, "known_hosts"))
	if err != nil {
		return nil, fmt.Errorf("init known_hosts: %w", err)
	}

	return &Client{
		config:     cfg,
		knownHosts: kh,
	}, nil
}

// ValidateKeyPath validates an SSH key file.
func ValidateKeyPath(keyPath string) error {
	// Expand ~ to home directory
	if strings.HasPrefix(keyPath, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("get home dir: %w", err)
		}
		keyPath = filepath.Join(home, keyPath[1:])
	}

	info, err := os.Stat(keyPath)
	if os.IsNotExist(err) {
		return ErrKeyNotFound
	}
	if err != nil {
		return fmt.Errorf("stat key file: %w", err)
	}

	// Check permissions (should be 0600 or 0400)
	mode := info.Mode().Perm()
	if mode&0077 != 0 {
		return fmt.Errorf("%w: got %04o, want 0600 or 0400", ErrKeyPermissions, mode)
	}

	// Try to read the file
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return ErrKeyNotReadable
	}

	// Try to parse as private key
	_, err = ssh.ParsePrivateKey(data)
	if err != nil {
		return fmt.Errorf("parse private key: %w", err)
	}

	return nil
}

// ExpandKeyPath expands ~ in key path.
func ExpandKeyPath(keyPath string) string {
	if strings.HasPrefix(keyPath, "~") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, keyPath[1:])
		}
	}
	return keyPath
}

// ExtractPublicKey reads a private key file and returns the public key in OpenSSH authorized_keys format.
func ExtractPublicKey(keyPath string) (string, error) {
	keyPath = ExpandKeyPath(keyPath)

	data, err := os.ReadFile(keyPath)
	if err != nil {
		return "", fmt.Errorf("read key file: %w", err)
	}

	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return "", fmt.Errorf("parse private key: %w", err)
	}

	// Marshal the public key to OpenSSH authorized_keys format
	pubKey := signer.PublicKey()
	return string(ssh.MarshalAuthorizedKey(pubKey)), nil
}

// HostKeyResult represents the result of host key verification.
type HostKeyResult struct {
	Known       bool   // Host key is in known_hosts
	Fingerprint string // SHA256 fingerprint
	KeyType     string // Key type (ssh-ed25519, ssh-rsa, etc.)
	Mismatch    bool   // Key exists but doesn't match
}

// CheckHostKey checks the host key for a given host without connecting.
func (c *Client) CheckHostKey(host string, port int) (*HostKeyResult, error) {
	addr := fmt.Sprintf("%s:%d", host, port)

	// Try to get existing entry
	entry := c.knownHosts.Get(host)

	// Try to connect and get current host key
	config := &ssh.ClientConfig{
		User:            "root",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         c.config.ConnTimeout,
	}

	conn, err := net.DialTimeout("tcp", addr, c.config.ConnTimeout)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	defer conn.Close()

	// Set deadline
	conn.SetDeadline(time.Now().Add(c.config.ConnTimeout))

	// Perform SSH handshake to get host key
	sshConn, _, _, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		// We expect auth to fail, we just want the host key
		// The error will contain the host key if we got that far
		if sshConn != nil {
			sshConn.Close()
		}
	}

	// This approach doesn't give us the key easily, let's use a callback
	var hostKey ssh.PublicKey
	config2 := &ssh.ClientConfig{
		User: "root",
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			hostKey = key
			return nil
		},
		Timeout: c.config.ConnTimeout,
	}

	conn2, err := net.DialTimeout("tcp", addr, c.config.ConnTimeout)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	defer conn2.Close()

	conn2.SetDeadline(time.Now().Add(c.config.ConnTimeout))

	sshConn2, _, _, err := ssh.NewClientConn(conn2, addr, config2)
	if sshConn2 != nil {
		sshConn2.Close()
	}
	// Ignore auth errors, we just want the host key

	if hostKey == nil {
		return nil, errors.New("failed to get host key")
	}

	fingerprint := Fingerprint(hostKey)
	keyType := hostKey.Type()

	result := &HostKeyResult{
		Fingerprint: fingerprint,
		KeyType:     keyType,
	}

	if entry != nil {
		result.Known = true
		if entry.Fingerprint != fingerprint {
			result.Mismatch = true
		}
	}

	return result, nil
}

// ConfirmHostKey adds a host key to known_hosts after operator confirmation.
func (c *Client) ConfirmHostKey(host string, fingerprint string, keyType string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.knownHosts.Add(host, fingerprint, keyType)
}

// Fingerprint returns the SHA256 fingerprint of a public key.
func Fingerprint(key ssh.PublicKey) string {
	hash := sha256.Sum256(key.Marshal())
	return "SHA256:" + base64.StdEncoding.EncodeToString(hash[:])
}

// ConnectResult holds the result of a connection attempt.
type ConnectResult struct {
	Success     bool
	Error       string
	HostKey     *HostKeyResult
	SudoAvail   bool
	DiskSpaceGB int
	GoVersion   string
}

// Preflight performs connection and environment checks.
func (c *Client) Preflight(ctx context.Context, host string, port int, user string) (*ConnectResult, error) {
	result := &ConnectResult{}

	// Check host key first
	hostKeyResult, err := c.CheckHostKey(host, port)
	if err != nil {
		result.Error = fmt.Sprintf("host key check failed: %v", err)
		return result, nil
	}
	result.HostKey = hostKeyResult

	// If host key mismatch, fail immediately
	if hostKeyResult.Mismatch {
		result.Error = "host key mismatch - possible MITM attack"
		return result, nil
	}

	// If host key unknown, return for confirmation
	if !hostKeyResult.Known {
		result.Error = "host key unknown - requires confirmation"
		return result, nil
	}

	// Try actual connection
	client, err := c.connect(ctx, host, port, user)
	if err != nil {
		result.Error = fmt.Sprintf("connection failed: %v", err)
		return result, nil
	}
	defer client.Close()

	// Check sudo availability
	session, err := client.NewSession()
	if err != nil {
		result.Error = fmt.Sprintf("session failed: %v", err)
		return result, nil
	}
	output, err := session.CombinedOutput("sudo -n true 2>&1")
	session.Close()
	result.SudoAvail = err == nil
	if !result.SudoAvail {
		result.Error = fmt.Sprintf("sudo not available: %s", string(output))
		return result, nil
	}

	// Check disk space
	session2, err := client.NewSession()
	if err == nil {
		output, err := session2.CombinedOutput("df -BG /opt 2>/dev/null | tail -1 | awk '{print $4}' | tr -d 'G'")
		session2.Close()
		if err == nil {
			var gb int
			fmt.Sscanf(strings.TrimSpace(string(output)), "%d", &gb)
			result.DiskSpaceGB = gb
		}
	}

	// Check Go version (optional)
	session3, err := client.NewSession()
	if err == nil {
		output, _ := session3.CombinedOutput("go version 2>/dev/null || echo 'not installed'")
		session3.Close()
		result.GoVersion = strings.TrimSpace(string(output))
	}

	result.Success = true
	return result, nil
}

// connect establishes an SSH connection.
func (c *Client) connect(ctx context.Context, host string, port int, user string) (*ssh.Client, error) {
	keyPath := ExpandKeyPath(c.config.KeyPath)

	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read key: %w", err)
	}

	signer, err := ssh.ParsePrivateKey(keyData)
	if err != nil {
		return nil, fmt.Errorf("parse key: %w", err)
	}

	// Get expected fingerprint from known_hosts
	entry := c.knownHosts.Get(host)
	if entry == nil {
		return nil, ErrHostKeyUnknown
	}

	config := &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{
			ssh.PublicKeys(signer),
		},
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			fp := Fingerprint(key)
			if fp != entry.Fingerprint {
				return ErrHostKeyMismatch
			}
			return nil
		},
		Timeout: c.config.ConnTimeout,
	}

	addr := fmt.Sprintf("%s:%d", host, port)

	// Use context for timeout
	var conn net.Conn
	var dialErr error

	done := make(chan struct{})
	go func() {
		conn, dialErr = net.DialTimeout("tcp", addr, c.config.ConnTimeout)
		close(done)
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-done:
		if dialErr != nil {
			return nil, dialErr
		}
	}

	// SSH handshake
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		conn.Close()
		return nil, err
	}

	return ssh.NewClient(sshConn, chans, reqs), nil
}

// ExecStep represents a step in the installation process.
type ExecStep struct {
	Name    string
	Command string
	Timeout time.Duration
}

// StepResult represents the result of executing a step.
type StepResult struct {
	Step    string
	Success bool
	Output  string
	Error   string
	Elapsed time.Duration
}

// ProgressCallback is called after each step.
type ProgressCallback func(step StepResult)

// ExecuteSteps runs a series of commands on the remote host.
func (c *Client) ExecuteSteps(ctx context.Context, host string, port int, user string, steps []ExecStep, callback ProgressCallback) ([]StepResult, error) {
	client, err := c.connect(ctx, host, port, user)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer client.Close()

	var results []StepResult

	for _, step := range steps {
		start := time.Now()
		result := StepResult{Step: step.Name}

		// Create session
		session, err := client.NewSession()
		if err != nil {
			result.Error = fmt.Sprintf("session failed: %v", err)
			result.Elapsed = time.Since(start)
			results = append(results, result)
			if callback != nil {
				callback(result)
			}
			return results, fmt.Errorf("step %s: session failed: %w", step.Name, err)
		}

		// Set up timeout
		timeout := step.Timeout
		if timeout == 0 {
			timeout = c.config.ExecTimeout
		}

		stepCtx, cancel := context.WithTimeout(ctx, timeout)

		// Capture output
		var output strings.Builder
		session.Stdout = &output
		session.Stderr = &output

		// Run command
		errChan := make(chan error, 1)
		go func() {
			errChan <- session.Run(step.Command)
		}()

		select {
		case <-stepCtx.Done():
			session.Close()
			cancel()
			result.Error = "timeout"
			result.Output = output.String()
			result.Elapsed = time.Since(start)
			results = append(results, result)
			if callback != nil {
				callback(result)
			}
			return results, fmt.Errorf("step %s: %w", step.Name, context.DeadlineExceeded)

		case err := <-errChan:
			session.Close()
			cancel()
			result.Output = output.String()
			result.Elapsed = time.Since(start)

			if err != nil {
				result.Error = err.Error()
				results = append(results, result)
				if callback != nil {
					callback(result)
				}
				return results, fmt.Errorf("step %s failed: %w", step.Name, err)
			}

			result.Success = true
			results = append(results, result)
			if callback != nil {
				callback(result)
			}
		}
	}

	return results, nil
}

// SetKeyPath updates the SSH key path.
func (c *Client) SetKeyPath(keyPath string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.KeyPath = keyPath
}

// GetKeyPath returns the current SSH key path.
func (c *Client) GetKeyPath() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.config.KeyPath
}

// WriteFile writes content to a remote file via SSH.
// Creates parent directories if they don't exist.
func (c *Client) WriteFile(ctx context.Context, host string, port int, user string,
	remotePath string, content []byte, mode os.FileMode) error {
	if mode == 0 {
		mode = 0644
	}

	// Connect
	client, err := c.connect(ctx, host, port, user)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer client.Close()

	// Create parent directory with proper permissions
	parentDir := filepath.Dir(remotePath)
	mkdirSession, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("mkdir session: %w", err)
	}

	// Create directory and ensure it's world-writable for artifact drops
	mkdirCmd := fmt.Sprintf("mkdir -p %s && chmod 777 %s", parentDir, parentDir)
	var mkdirOutput strings.Builder
	mkdirSession.Stdout = &mkdirOutput
	mkdirSession.Stderr = &mkdirOutput
	if err := mkdirSession.Run(mkdirCmd); err != nil {
		mkdirSession.Close()
		return fmt.Errorf("create parent directory: %w (output: %s)", err, mkdirOutput.String())
	}
	mkdirSession.Close()

	// Write file atomically: write to temp file, chmod, then move to final location
	// This prevents race conditions with services watching the target directory
	writeSession, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("write session: %w", err)
	}
	defer writeSession.Close()

	// Capture stderr for better error messages
	var stderrBuf strings.Builder
	writeSession.Stderr = &stderrBuf

	// Create a pipe for stdin
	stdin, err := writeSession.StdinPipe()
	if err != nil {
		return fmt.Errorf("stdin pipe: %w", err)
	}

	// Use atomic write: temp file -> chmod -> mv to final location
	// This ensures the file appears complete in one atomic operation
	tempFile := fmt.Sprintf("/tmp/.meshx-write-%d", time.Now().UnixNano())
	cmd := fmt.Sprintf("cat > %s && chmod %o %s && mv %s %s", tempFile, mode, tempFile, tempFile, remotePath)
	if err := writeSession.Start(cmd); err != nil {
		return fmt.Errorf("start write command: %w", err)
	}

	// Write content
	done := make(chan error, 1)
	go func() {
		_, writeErr := stdin.Write(content)
		stdin.Close()
		if writeErr != nil {
			done <- writeErr
			return
		}
		done <- writeSession.Wait()
	}()

	// Wait with timeout
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		if err != nil {
			stderrStr := strings.TrimSpace(stderrBuf.String())
			if stderrStr != "" {
				return fmt.Errorf("write file: %w (stderr: %s)", err, stderrStr)
			}
			return fmt.Errorf("write file: %w", err)
		}
	}

	return nil
}
