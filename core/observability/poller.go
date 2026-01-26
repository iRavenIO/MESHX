package observability

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

// ExitEndpoint represents an Exit node's observability endpoint
type ExitEndpoint struct {
	ExitID    [32]byte          // Exit's NodeID
	URL       string            // https://exit.meshx.network:9443
	PublicKey ed25519.PublicKey // Exit's public key for signature verification
}

// PollerConfig configures the admin poller
type PollerConfig struct {
	PollInterval  time.Duration // Default 60s
	RequestTimeout time.Duration // Default 3s
	TLSCertPath   string        // Admin's client cert for mTLS
	TLSKeyPath    string        // Admin's client key for mTLS
	BearerToken   string        // Optional bearer token
}

// DefaultPollerConfig returns default configuration
func DefaultPollerConfig() PollerConfig {
	return PollerConfig{
		PollInterval:   60 * time.Second,
		RequestTimeout: 3 * time.Second,
	}
}

// PollResult contains the result of polling a single Exit
type PollResult struct {
	ExitID    [32]byte
	Report    *proto.PresenceReport
	Error     error
	Timestamp time.Time
	Success   bool
}

// Poller polls multiple Exits for presence reports
type Poller struct {
	cfg       PollerConfig
	exits     []ExitEndpoint
	httpClient *http.Client

	// Latest poll results (in-memory only, no disk storage)
	latestResults map[[32]byte]*PollResult
	resultsMu     sync.RWMutex

	// Control
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewPoller creates a new admin poller
func NewPoller(cfg PollerConfig, exits []ExitEndpoint) (*Poller, error) {
	// Create HTTP client with TLS config
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS13,
	}

	// Load client cert if mTLS
	if cfg.TLSCertPath != "" && cfg.TLSKeyPath != "" {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCertPath, cfg.TLSKeyPath)
		if err != nil {
			return nil, fmt.Errorf("failed to load client cert: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}

	// Create HTTP client
	httpClient := &http.Client{
		Timeout: cfg.RequestTimeout,
		Transport: &http.Transport{
			TLSClientConfig:     tlsConfig,
			MaxIdleConns:        10,
			MaxIdleConnsPerHost: 2,
			IdleConnTimeout:     30 * time.Second,
		},
	}

	ctx, cancel := context.WithCancel(context.Background())

	return &Poller{
		cfg:           cfg,
		exits:         exits,
		httpClient:    httpClient,
		latestResults: make(map[[32]byte]*PollResult),
		ctx:           ctx,
		cancel:        cancel,
	}, nil
}

// Start begins polling Exits at the configured interval
func (p *Poller) Start() {
	p.wg.Add(1)
	go p.pollLoop()
}

// Stop stops the poller
func (p *Poller) Stop() {
	p.cancel()
	p.wg.Wait()
}

// pollLoop runs periodic polling
func (p *Poller) pollLoop() {
	defer p.wg.Done()

	// Poll immediately on start
	p.pollAllExits()

	ticker := time.NewTicker(p.cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			p.pollAllExits()
		case <-p.ctx.Done():
			return
		}
	}
}

// pollAllExits polls all configured Exits concurrently
func (p *Poller) pollAllExits() {
	var wg sync.WaitGroup

	for _, exit := range p.exits {
		wg.Add(1)
		go func(e ExitEndpoint) {
			defer wg.Done()
			p.pollExit(e)
		}(exit)
	}

	wg.Wait()
}

// pollExit polls a single Exit
func (p *Poller) pollExit(exit ExitEndpoint) {
	result := &PollResult{
		ExitID:    exit.ExitID,
		Timestamp: time.Now(),
		Success:   false,
	}

	// Fetch report
	report, err := p.fetchReport(exit)
	if err != nil {
		result.Error = err
		p.storeResult(result)
		return
	}

	// Verify signature
	if err := VerifyReport(report, exit.PublicKey); err != nil {
		result.Error = fmt.Errorf("signature verification failed: %w", err)
		p.storeResult(result)
		return
	}

	// Verify Exit ID matches
	if len(report.ExitId) != 32 {
		result.Error = fmt.Errorf("invalid exit_id length: %d", len(report.ExitId))
		p.storeResult(result)
		return
	}

	var reportExitID [32]byte
	copy(reportExitID[:], report.ExitId)
	if reportExitID != exit.ExitID {
		result.Error = fmt.Errorf("exit_id mismatch: expected %x, got %x", exit.ExitID, reportExitID)
		p.storeResult(result)
		return
	}

	// Success
	result.Report = report
	result.Success = true
	p.storeResult(result)
}

// fetchReport fetches a report from an Exit endpoint
func (p *Poller) fetchReport(exit ExitEndpoint) (*proto.PresenceReport, error) {
	// Create request
	url := exit.URL + "/api/v1/observability/presence"
	req, err := http.NewRequestWithContext(p.ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Add bearer token if configured
	if p.cfg.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+p.cfg.BearerToken)
	}

	// Send request
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	// Check status code
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}

	// Read response body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	// Parse response
	var response proto.PresenceReportResponse
	if err := protojson.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}

	// Check for error response
	if errResp := response.GetError(); errResp != nil {
		return nil, fmt.Errorf("exit error: %s - %s", errResp.ErrorCode, errResp.Message)
	}

	// Extract report
	report := response.GetReport()
	if report == nil {
		return nil, fmt.Errorf("no report in response")
	}

	return report, nil
}

// storeResult stores a poll result (in-memory only)
func (p *Poller) storeResult(result *PollResult) {
	p.resultsMu.Lock()
	defer p.resultsMu.Unlock()

	p.latestResults[result.ExitID] = result
}

// GetResults returns the latest poll results for all Exits
func (p *Poller) GetResults() map[[32]byte]*PollResult {
	p.resultsMu.RLock()
	defer p.resultsMu.RUnlock()

	// Create a copy to avoid external modification
	results := make(map[[32]byte]*PollResult, len(p.latestResults))
	for exitID, result := range p.latestResults {
		resultCopy := *result
		results[exitID] = &resultCopy
	}

	return results
}

// GetSuccessfulReports returns only successful reports
func (p *Poller) GetSuccessfulReports() []*proto.PresenceReport {
	p.resultsMu.RLock()
	defer p.resultsMu.RUnlock()

	reports := make([]*proto.PresenceReport, 0, len(p.latestResults))
	for _, result := range p.latestResults {
		if result.Success && result.Report != nil {
			reports = append(reports, result.Report)
		}
	}

	return reports
}

// GetExitHealth returns health status for all polled Exits
func (p *Poller) GetExitHealth() map[[32]byte]ExitHealthStatus {
	p.resultsMu.RLock()
	defer p.resultsMu.RUnlock()

	health := make(map[[32]byte]ExitHealthStatus, len(p.latestResults))
	for exitID, result := range p.latestResults {
		status := ExitHealthStatus{
			ExitID:       exitID,
			LastPollTime: result.Timestamp,
			Success:      result.Success,
			Error:        "",
		}

		if result.Error != nil {
			status.Error = result.Error.Error()
		}

		if result.Success && result.Report != nil {
			status.NodesSeen = len(result.Report.Nodes)
		}

		health[exitID] = status
	}

	return health
}

// ExitHealthStatus represents the health of a single Exit
type ExitHealthStatus struct {
	ExitID       [32]byte
	LastPollTime time.Time
	Success      bool
	Error        string
	NodesSeen    int
}

// GetReachableExitCount returns the count of reachable Exits
func (p *Poller) GetReachableExitCount() (reachable, total int) {
	p.resultsMu.RLock()
	defer p.resultsMu.RUnlock()

	total = len(p.exits)
	for _, result := range p.latestResults {
		if result.Success {
			reachable++
		}
	}

	return reachable, total
}

// IsPartialVisibility returns true if some Exits are unreachable
func (p *Poller) IsPartialVisibility() bool {
	reachable, total := p.GetReachableExitCount()
	return reachable > 0 && reachable < total
}

// LoadExitPublicKeys loads Exit public keys from a certificate file
// This is a helper function for production use
func LoadExitPublicKeys(certPath string) (ed25519.PublicKey, error) {
	certPEM, err := tls.LoadX509KeyPair(certPath, certPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load certificate: %w", err)
	}

	cert, err := x509.ParseCertificate(certPEM.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("failed to parse certificate: %w", err)
	}

	// Extract Ed25519 public key from cert
	pubKey, ok := cert.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("certificate does not contain Ed25519 public key")
	}

	return pubKey, nil
}
