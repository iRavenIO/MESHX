// Package ui provides deterministic HTML rendering for the meshx-manager panel.
//
// All pages are rendered server-side with no JavaScript.
// Templates are defined in Go code (not external files) to ensure
// the binary is fully self-contained and deterministic.
//
// Design: plain HTML with inline CSS. No external resources.
// Accessibility: semantic HTML, clear headings, status indicators via text.
package ui

import (
	"fmt"
	"html"
	"io"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/store"
)

// IndexPage holds data for the dashboard landing page.
type IndexPage struct {
	Title              string
	NodeCount          int
	AuditEntryCount    int
	LastAuditTime      string // RFC3339, empty if no entries
	ProviderConfigured bool
	UptimeStr          string // e.g. "2h 15m"
}

// HealthPage holds structured health data for the health check page.
type HealthPage struct {
	Title           string
	UptimeStr       string
	StartedAt       string // RFC3339
	RegistryOK      bool
	NodeCount       int
	AuditOK         bool
	AuditEntryCount int
	AuditPath       string
	ProviderTokenOK bool
	ProviderHint    string
}

// NodesPage holds data for the node registry page.
type NodesPage struct {
	Title string
	Nodes []store.Node
}

// AuditPage holds data for the audit log page.
type AuditPage struct {
	Title   string
	Entries []audit.Entry
}

// ProviderPage holds data for the cloud provider configuration page.
type ProviderPage struct {
	Title           string
	TokenConfigured bool
	TokenHint       string // e.g. "****ab12"
}

// LoginPage holds data for the locked/login screen.
type LoginPage struct {
	Title     string
	Locked    bool   // true = show locked state
	ErrorMsg  string // display error (category only, no secrets)
	RateLimit bool   // true = rate-limited, show cooldown message
}

// --- Common shell ---

func writePageStart(w io.Writer, title string) {
	escaped := html.EscapeString(title)
	fmt.Fprintf(w, "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<title>%s</title>\n", escaped)
	io.WriteString(w, pageCSS)
	fmt.Fprintf(w, "</head>\n<body>\n<div class=\"shell\">\n<nav>\n  <a href=\"/\">Dashboard</a>\n  <a href=\"/nodes\">Nodes</a>\n  <a href=\"/audit\">Audit Log</a>\n  <a href=\"/provider\">Provider</a>\n  <a href=\"/health\">Health</a>\n</nav>\n<h1>%s</h1>\n", escaped)
}

const pageCSS = `<style>
body { font-family: "Segoe UI", system-ui, sans-serif; margin: 0; padding: 0; background: #0f1117; color: #e2e8f0; }
.shell { max-width: 1100px; margin: 0 auto; padding: 24px 16px; }
nav { display: flex; gap: 16px; margin-bottom: 32px; border-bottom: 1px solid #2d3a4a; padding-bottom: 12px; }
nav a { color: #7dd3fc; text-decoration: none; font-size: 14px; }
nav a:hover { color: #e2e8f0; }
h1 { font-size: 22px; color: #f1f5f9; margin: 0 0 24px; }
h2 { font-size: 16px; color: #94a3b8; margin: 0 0 12px; font-weight: 500; }
table { width: 100%; border-collapse: collapse; font-size: 13px; }
th { text-align: left; padding: 8px 12px; border-bottom: 1px solid #2d3a4a; color: #64748b; font-weight: 500; }
td { padding: 8px 12px; border-bottom: 1px solid #1e293b; }
.status-not_enrolled { color: #94a3b8; }
.status-artifact_created { color: #7dd3fc; }
.status-ingested { color: #a78bfa; }
.status-activated { color: #4ade80; }
.status-revoked { color: #f87171; }
.badge { display: inline-block; padding: 2px 8px; border-radius: 4px; font-size: 11px; background: #1e293b; }
.card { background: #1e293b; border-radius: 8px; padding: 20px; margin-bottom: 16px; }
.entry-row { display: flex; gap: 12px; padding: 6px 0; border-bottom: 1px solid #1e293b; font-size: 12px; }
.entry-time { color: #64748b; min-width: 200px; }
.entry-action { color: #7dd3fc; min-width: 140px; font-weight: 500; }
.entry-actor { color: #a78bfa; min-width: 100px; }
.entry-detail { color: #cbd5e1; flex: 1; }
.outcome-success { color: #4ade80; }
.outcome-error { color: #f87171; }
.outcome-denied { color: #fb923c; }
.empty-state { color: #64748b; font-style: italic; padding: 24px 0; }
</style>
`

func writePageEnd(w io.Writer) {
	fmt.Fprintf(w, `</div>
</body>
</html>
`)
}

// --- Index (Dashboard) ---

// RenderIndex writes the dashboard HTML.
func RenderIndex(w io.Writer, page IndexPage) {
	writePageStart(w, page.Title)

	// Summary status bar.
	providerBadge := `<span style="color:#f87171;">not configured</span>`
	if page.ProviderConfigured {
		providerBadge = `<span style="color:#4ade80;">configured</span>`
	}
	lastAuditDisplay := "—"
	if page.LastAuditTime != "" {
		lastAuditDisplay = html.EscapeString(page.LastAuditTime)
	}
	fmt.Fprintf(w, `<div class="card" style="display:grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap:16px;">
<div>
  <div style="color:#64748b; font-size:11px; text-transform:uppercase; letter-spacing:1px; margin-bottom:4px;">Nodes</div>
  <div style="font-size:28px; font-weight:600; color:#e2e8f0;">%d</div>
</div>
<div>
  <div style="color:#64748b; font-size:11px; text-transform:uppercase; letter-spacing:1px; margin-bottom:4px;">Audit Entries</div>
  <div style="font-size:28px; font-weight:600; color:#e2e8f0;">%d</div>
</div>
<div>
  <div style="color:#64748b; font-size:11px; text-transform:uppercase; letter-spacing:1px; margin-bottom:4px;">Provider</div>
  <div style="font-size:18px; font-weight:500;">%s</div>
</div>
<div>
  <div style="color:#64748b; font-size:11px; text-transform:uppercase; letter-spacing:1px; margin-bottom:4px;">Last Audit</div>
  <div style="font-size:12px; color:#94a3b8; padding-top:6px;">%s</div>
</div>
</div>
`,
		page.NodeCount,
		page.AuditEntryCount,
		providerBadge,
		lastAuditDisplay,
	)

	fmt.Fprintf(w, `<div class="card">
<h2>About</h2>
<p style="color:#cbd5e1; font-size:13px; line-height:1.6;">
  MESHX Manager is a local-only operator panel. It orchestrates key setup, node enrollment, artifact issuance, and activation workflows.
</p>
<p style="color:#64748b; font-size:12px; margin-top:12px;">
  Bound to 127.0.0.1 only &middot; No network exposure &middot; No autonomous actions &middot;
  All operations are audited and produce explicit artifacts or errors.
  &middot; Uptime: %s
</p>
</div>

<div class="card">
<h2>Quick Links</h2>
<ul style="margin:0; padding-left:20px; line-height:2; font-size:13px;">
  <li><a href="/nodes" style="color:#7dd3fc;">Node Registry</a> — Define and track nodes</li>
  <li><a href="/provider" style="color:#7dd3fc;">Cloud Provider</a> — DigitalOcean infrastructure</li>
  <li><a href="/audit" style="color:#7dd3fc;">Audit Log</a> — Operation history</li>
  <li><a href="/health" style="color:#7dd3fc;">Health Check</a> — Server status</li>
</ul>
</div>
`, html.EscapeString(page.UptimeStr))

	writePageEnd(w)
}

// --- Nodes ---

// RenderNodes writes the node registry HTML.
func RenderNodes(w io.Writer, page NodesPage) {
	writePageStart(w, page.Title)

	if len(page.Nodes) == 0 {
		fmt.Fprintf(w, `<div class="card">
<p class="empty-state">No nodes registered yet.</p>
</div>
`)
		writePageEnd(w)
		return
	}

	fmt.Fprintf(w, `<div class="card">
<table>
<thead>
<tr>
  <th>Name</th>
  <th>Role</th>
  <th>Platform</th>
  <th>Region</th>
  <th>Status</th>
  <th>Created</th>
</tr>
</thead>
<tbody>
`)

	for _, n := range page.Nodes {
		statusClass := "status-" + string(n.EnrollmentStatus)
		fmt.Fprintf(w, `<tr>
  <td>%s</td>
  <td><span class="badge">%s</span></td>
  <td>%s</td>
  <td>%s</td>
  <td><span class="%s">%s</span></td>
  <td style="color:#64748b;">%s</td>
</tr>
`,
			html.EscapeString(n.Name),
			html.EscapeString(string(n.Role)),
			html.EscapeString(n.Platform),
			html.EscapeString(n.Region),
			statusClass,
			html.EscapeString(string(n.EnrollmentStatus)),
			n.CreatedAt.UTC().Format("2006-01-02 15:04"),
		)
	}

	fmt.Fprintf(w, `</tbody>
</table>
</div>
`)
	writePageEnd(w)
}

// --- Audit Log ---

// RenderAudit writes the audit log HTML.
func RenderAudit(w io.Writer, page AuditPage) {
	writePageStart(w, page.Title)

	if len(page.Entries) == 0 {
		fmt.Fprintf(w, `<div class="card">
<p class="empty-state">No audit entries yet.</p>
</div>
`)
		writePageEnd(w)
		return
	}

	fmt.Fprintf(w, `<div class="card">
`)
	// Show in reverse chronological order (most recent first).
	for i := len(page.Entries) - 1; i >= 0; i-- {
		e := page.Entries[i]
		outcomeClass := "outcome-" + e.Outcome
		ts := e.Timestamp.UTC().Format(time.RFC3339)
		detail := html.EscapeString(e.Detail)
		if e.Error != "" {
			detail += " <span style=\"color:#f87171;\">(" + html.EscapeString(e.Error) + ")</span>"
		}
		fmt.Fprintf(w, `<div class="entry-row">
  <span class="entry-time">%s</span>
  <span class="entry-action">%s</span>
  <span class="entry-actor">%s</span>
  <span class="entry-detail">%s</span>
  <span class="%s">%s</span>
</div>
`,
			html.EscapeString(ts),
			html.EscapeString(e.Action),
			html.EscapeString(e.Actor),
			detail,
			outcomeClass,
			html.EscapeString(e.Outcome),
		)
	}

	fmt.Fprintf(w, `</div>
`)
	writePageEnd(w)
}

// --- Health ---

// RenderHealth writes the structured health check HTML.
func RenderHealth(w io.Writer, page HealthPage) {
	writePageStart(w, page.Title)

	checkRow := func(label string, ok bool, detail string) {
		icon := `<span style="color:#4ade80;">✓</span>`
		if !ok {
			icon = `<span style="color:#f87171;">✗</span>`
		}
		fmt.Fprintf(w, `<tr>
  <td style="width:24px;">%s</td>
  <td>%s</td>
  <td style="color:#94a3b8;">%s</td>
</tr>
`, icon, html.EscapeString(label), html.EscapeString(detail))
	}

	fmt.Fprintf(w, `<div class="card">
<h2>Manager Process</h2>
<table>
`)
	checkRow("Process", true, "running")
	checkRow("Uptime", true, page.UptimeStr)
	checkRow("Started", true, page.StartedAt)
	fmt.Fprintf(w, `</table>
</div>

<div class="card">
<h2>Activation Store</h2>
<table>
`)
	checkRow("Node Registry", page.RegistryOK, fmt.Sprintf("%d nodes", page.NodeCount))
	checkRow("Audit Log", page.AuditOK, fmt.Sprintf("%d entries — %s", page.AuditEntryCount, page.AuditPath))
	fmt.Fprintf(w, `</table>
</div>

<div class="card">
<h2>Provider Adapter</h2>
<table>
`)
	providerDetail := "no token configured"
	if page.ProviderTokenOK {
		providerDetail = "token present (" + html.EscapeString(page.ProviderHint) + ")"
	}
	checkRow("Token", page.ProviderTokenOK, providerDetail)
	fmt.Fprintf(w, `</table>
<p style="color:#64748b; font-size:11px; margin-top:12px;">
  Health checks are local-only. No network probes to external nodes.
</p>
</div>
`)

	writePageEnd(w)
}

// --- Provider ---

// RenderProvider writes the cloud provider configuration HTML.
func RenderProvider(w io.Writer, page ProviderPage) {
	writePageStart(w, page.Title)

	statusText := "Not configured"
	statusColor := "#f87171"
	if page.TokenConfigured {
		statusText = "Configured"
		statusColor = "#4ade80"
		if page.TokenHint != "" {
			statusText += " (" + html.EscapeString(page.TokenHint) + ")"
		}
	}

	fmt.Fprintf(w, `<div class="card">
<h2>Token Status</h2>
<p style="color:%s; font-weight:600;">%s</p>
<p style="color:#64748b; font-size:12px;">
  Token is stored in the OS-native credential store (macOS Keychain / Linux Secret Service).<br>
  Never persisted to disk in plaintext. Redacted from all error messages.
</p>
</div>

<div class="card">
<h2>Configuration</h2>
<p style="color:#94a3b8; font-size:13px;">
  Use the API endpoints below to manage the provider token:<br>
  <code style="color:#7dd3fc;">POST /api/provider/token/set</code> — set token<br>
  <code style="color:#7dd3fc;">POST /api/provider/token/clear</code> — clear token<br>
  <code style="color:#7dd3fc;">GET  /api/provider/status</code> — check status + reachability<br>
  <code style="color:#7dd3fc;">GET  /api/provider/regions</code> — list regions<br>
  <code style="color:#7dd3fc;">GET  /api/provider/sizes</code> — list VM sizes<br>
  <code style="color:#7dd3fc;">GET  /api/provider/images</code> — list OS images
</p>
</div>
`,
		statusColor,
		html.EscapeString(statusText),
	)

	writePageEnd(w)
}

// --- Login (Locked Screen) ---

// RenderLogin writes the locked/login screen HTML.
// The form POSTs to /login with no body — the server generates the
// challenge server-side. No content from behind the gate is shown.
func RenderLogin(w io.Writer, page LoginPage) {
	escaped := html.EscapeString(page.Title)
	fmt.Fprintf(w, "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<title>%s</title>\n", escaped)
	io.WriteString(w, pageCSS)
	fmt.Fprintf(w, "</head>\n<body>\n<div class=\"shell\">\n")

	fmt.Fprintf(w, `<div style="max-width:480px; margin:80px auto 0; text-align:center;">
<div class="card" style="padding:40px 32px;">
<div style="font-size:48px; margin-bottom:16px;">&#x1F512;</div>
<h1 style="font-size:20px; color:#f1f5f9; margin:0 0 8px;">%s</h1>
<p style="color:#64748b; font-size:13px; margin:0 0 24px;">
  Local operator panel &middot; YubiKey authentication required
</p>
`, escaped)

	if page.RateLimit {
		fmt.Fprintf(w, `<p style="color:#fb923c; font-size:13px; font-weight:500; margin-bottom:16px;">
  Too many attempts — please wait before trying again.
</p>
`)
	} else if page.ErrorMsg != "" {
		fmt.Fprintf(w, `<p style="color:#f87171; font-size:13px; font-weight:500; margin-bottom:16px;">
  %s
</p>
`, html.EscapeString(page.ErrorMsg))
	} else {
		fmt.Fprintf(w, `<p style="color:#7dd3fc; font-size:13px; margin-bottom:16px;">
  Insert your YubiKey and press the button below.
</p>
`)
	}

	if !page.RateLimit {
		fmt.Fprintf(w, `<form method="POST" action="/login">
  <button type="submit" style="background:#7dd3fc; color:#0f1117; border:none; border-radius:6px; padding:10px 32px; font-size:14px; font-weight:600; cursor:pointer; width:100%%;">
    Unlock Panel
  </button>
</form>
`)
	}

	fmt.Fprintf(w, `</div>
<p style="color:#475569; font-size:11px; margin-top:24px;">
  Session expires after 15 minutes of inactivity.<br>
  Bound to 127.0.0.1 &middot; No network exposure.
</p>
</div>
</div>
</body>
</html>
`)
}

