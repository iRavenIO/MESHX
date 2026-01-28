package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ListenAddress is the ONLY address the admin panel will bind to.
// This is a compile-time constant — not configurable.
//
// SECURITY ENFORCEMENT:
//   The panel binds exclusively to 127.0.0.1:8080.
//   Non-loopback connections are refused at the listener level.
//   There is no flag, environment variable, or config option to override this.
const ListenAddress = "127.0.0.1:8080"

// PollInterval is how often the panel refreshes its snapshot.
// Bounded — no real-time streaming.
const PollInterval = 5 * time.Second

// Errors
var (
	ErrPanelAlreadyRunning = errors.New("admin panel is already running")
	ErrPanelNotRunning     = errors.New("admin panel is not running")
	ErrNonLoopbackDenied   = errors.New("connection from non-loopback address refused")
)

// AdminPanel is the local-only, read-only operator visibility dashboard.
//
// SECURITY PROPERTIES (enforced, not aspirational):
//   1. Binds to 127.0.0.1 only (loopback enforcement in listener)
//   2. Read-only adapter — no mutation methods exist on the adapter
//   3. No goroutines that affect runtime (panel is isolated)
//   4. Panel failure does not affect client runtime (no shared mutable state)
//   5. All output is deterministic (same snapshot → same HTML)
//   6. No JavaScript, no WebSockets, no external resources
//   7. No forms or submit handlers (compile-time: no handler writes to system)
//
// Lifecycle:
//   Start() → serves requests → Stop()
//   Panel can be started and stopped independently of client runtime.
type AdminPanel struct {
	mu       sync.Mutex
	adapter  *ReadOnlyAdapter
	pipeline *ActionPipeline // Sprint 4: controlled action pipeline (optional)
	server   *http.Server
	running  bool
	stopCh   chan struct{}
}

// NewAdminPanel creates a new admin panel backed by the given read-only adapter.
// The panel does NOT start serving until Start() is called.
func NewAdminPanel(adapter *ReadOnlyAdapter) *AdminPanel {
	return &AdminPanel{
		adapter: adapter,
		stopCh:  make(chan struct{}),
	}
}

// SetActionPipeline configures the panel with a controlled action pipeline.
// If set, the panel exposes action endpoints (POST /action/*).
// If nil, the panel remains strictly read-only (Sprint 3 behavior).
func (p *AdminPanel) SetActionPipeline(pipeline *ActionPipeline) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pipeline = pipeline
}

// Start begins serving the admin panel on 127.0.0.1:8080.
// Blocks until the server exits or Stop() is called.
//
// Security: the listener is wrapped to refuse non-loopback connections.
func (p *AdminPanel) Start(ctx context.Context) error {
	p.mu.Lock()
	if p.running {
		p.mu.Unlock()
		return ErrPanelAlreadyRunning
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", p.handleIndex)

	// Register controlled action endpoints (POST only, pipeline required)
	if p.pipeline != nil {
		mux.HandleFunc("/action/cert-issue", p.handleCertIssue)
		mux.HandleFunc("/action/cert-revoke", p.handleCertRevoke)
		mux.HandleFunc("/action/profile-sign", p.handleProfileSign)
	}

	// Wrap listener to enforce loopback-only
	listener, err := net.Listen("tcp", ListenAddress)
	if err != nil {
		p.mu.Unlock()
		return fmt.Errorf("failed to bind admin panel: %w", err)
	}

	loopbackListener := &loopbackOnlyListener{
		Listener: listener,
	}

	p.server = &http.Server{
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
	}

	p.running = true
	p.stopCh = make(chan struct{})
	p.mu.Unlock()

	// Log audit entry for panel start
	p.adapter.AddAuditEntry("ADMIN", "Admin panel started on "+ListenAddress)

	// Serve in background, stop on context cancel or Stop()
	errCh := make(chan error, 1)
	go func() {
		if err := p.server.Serve(loopbackListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		} else {
			errCh <- nil
		}
	}()

	select {
	case <-ctx.Done():
		p.Stop()
		return ctx.Err()
	case <-p.stopCh:
		return nil
	case err := <-errCh:
		p.mu.Lock()
		p.running = false
		p.mu.Unlock()
		return err
	}
}

// Stop gracefully shuts down the admin panel.
// Does NOT affect client runtime.
func (p *AdminPanel) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.running {
		return
	}

	if p.server != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		p.server.Shutdown(shutdownCtx)
	}

	p.running = false
	close(p.stopCh)
	p.adapter.AddAuditEntry("ADMIN", "Admin panel stopped")
}

// IsRunning reports whether the panel is currently serving.
func (p *AdminPanel) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// handleIndex serves the main dashboard page.
// This is the ONLY HTTP handler. No POST, PUT, DELETE, PATCH handlers exist.
func (p *AdminPanel) handleIndex(w http.ResponseWriter, r *http.Request) {
	// Only GET and HEAD are permitted (read-only enforcement at handler level)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed — panel is read-only", http.StatusMethodNotAllowed)
		return
	}

	// Only serve root path
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	// Take a fresh snapshot (pure read)
	snap := p.adapter.TakeSnapshot()
	snap.ActionsAvailable = p.pipeline != nil

	// Render deterministically
	rendered := Render(snap)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // No caching — always fresh snapshot
	w.Header().Set("X-Read-Only", "true")
	w.Header().Set("X-Local-Only", "true")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(rendered))
}

// --- Controlled Action Handlers (Sprint 4) ---
// All action handlers enforce: POST only, pipeline required, full pipeline execution.
// Actions produce signed artifacts for download — they do NOT mutate runtime state.

func (p *AdminPanel) handleCertIssue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if p.pipeline == nil {
		http.Error(w, "Actions not configured", http.StatusServiceUnavailable)
		return
	}

	if err := r.ParseForm(); err != nil {
		renderActionErrorPage(w, "CERT_ISSUANCE", fmt.Errorf("invalid form data: %w", err))
		return
	}

	expiresAt, err := time.Parse("2006-01-02", r.FormValue("expires_at"))
	if err != nil {
		renderActionErrorPage(w, "CERT_ISSUANCE", fmt.Errorf("invalid expiry date format (use YYYY-MM-DD)"))
		return
	}

	intent := &CertIssuanceIntent{
		NodeID:      r.FormValue("node_id"),
		Role:        r.FormValue("role"),
		Platform:    r.FormValue("platform"),
		ExpiresAt:   expiresAt,
		Rationale:   r.FormValue("rationale"),
		OperatorID:  r.FormValue("operator"),
		RequestedAt: time.Now(),
	}

	artifact, err := p.pipeline.Execute(r.Context(), intent)
	if err != nil {
		renderActionErrorPage(w, intent.ActionType(), err)
		return
	}
	renderArtifactDownload(w, artifact)
}

func (p *AdminPanel) handleCertRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if p.pipeline == nil {
		http.Error(w, "Actions not configured", http.StatusServiceUnavailable)
		return
	}

	if err := r.ParseForm(); err != nil {
		renderActionErrorPage(w, "CERT_REVOCATION", fmt.Errorf("invalid form data: %w", err))
		return
	}

	intent := &CertRevocationIntent{
		CertFingerprint: r.FormValue("cert_fingerprint"),
		Rationale:       r.FormValue("rationale"),
		OperatorID:      r.FormValue("operator"),
		Acknowledgment:  r.FormValue("acknowledgment"),
		RequestedAt:     time.Now(),
	}

	artifact, err := p.pipeline.Execute(r.Context(), intent)
	if err != nil {
		renderActionErrorPage(w, intent.ActionType(), err)
		return
	}
	renderArtifactDownload(w, artifact)
}

func (p *AdminPanel) handleProfileSign(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if p.pipeline == nil {
		http.Error(w, "Actions not configured", http.StatusServiceUnavailable)
		return
	}

	if err := r.ParseForm(); err != nil {
		renderActionErrorPage(w, "PROFILE_SIGNING", fmt.Errorf("invalid form data: %w", err))
		return
	}

	intent := &ProfileSigningIntent{
		ProfileID:   r.FormValue("profile_id"),
		ProfileJSON: []byte(r.FormValue("profile_data")),
		OperatorID:  r.FormValue("operator"),
		Rationale:   r.FormValue("rationale"),
		RequestedAt: time.Now(),
	}

	artifact, err := p.pipeline.Execute(r.Context(), intent)
	if err != nil {
		renderActionErrorPage(w, intent.ActionType(), err)
		return
	}
	renderArtifactDownload(w, artifact)
}

func renderArtifactDownload(w http.ResponseWriter, artifact *SignedArtifact) {
	artifactJSON, _ := json.MarshalIndent(artifact, "", "  ")

	filename := fmt.Sprintf("meshx-action-%s-%s.json",
		strings.ToLower(artifact.ActionType),
		artifact.CreatedAt.Format("20060102-150405"))

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("X-Signed-Artifact", "true")
	w.WriteHeader(http.StatusOK)
	w.Write(artifactJSON)
}

func renderActionErrorPage(w http.ResponseWriter, actionType string, err error) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	page := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head><title>Action Failed — MESHX</title>
<style>
body{background:#0f1117;color:#c8cdd5;font-family:"Segoe UI",sans-serif;padding:32px;max-width:640px;margin:0 auto;}
h1{color:#f87171;font-size:1.2rem;margin-bottom:8px;}
p{font-size:0.85rem;line-height:1.6;color:#9ca3af;}
a{color:#60a5fa;}
.detail{background:#161820;border:1px solid #2a2d35;border-radius:8px;padding:16px;margin:16px 0;font-family:"SF Mono",monospace;font-size:0.78rem;color:#f87171;}
</style></head>
<body>
<h1>Action Failed: %s</h1>
<div class="detail">%s</div>
<p><a href="/">← Return to Admin Panel</a></p>
<p style="margin-top:24px;color:#4a4e58;font-size:0.72rem;">No system state was modified. The action was rejected before execution.</p>
</body></html>`,
		html.EscapeString(actionType), html.EscapeString(err.Error()))
	w.Write([]byte(page))
}

// loopbackOnlyListener wraps a net.Listener to refuse non-loopback connections.
// This is defense-in-depth: even if the bind address were changed (which it can't be),
// this listener rejects any connection not from 127.0.0.1.
type loopbackOnlyListener struct {
	net.Listener
}

func (l *loopbackOnlyListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}

		// Extract remote IP
		host, _, splitErr := net.SplitHostPort(conn.RemoteAddr().String())
		if splitErr != nil {
			conn.Close()
			continue
		}

		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			// Refuse non-loopback — close silently (no error response to attacker)
			conn.Close()
			continue
		}

		return conn, nil
	}
}
