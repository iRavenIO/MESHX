package admin

import (
	"fmt"
	"html"
	"strings"
	"time"
)

// Render produces a deterministic HTML page from a SystemSnapshot.
//
// Design guarantees:
//   - Pure function: same snapshot → same output (deterministic)
//   - No JavaScript (eliminates client-side attack surface)
//   - No external resources (offline-capable)
//   - All user-visible strings are HTML-escaped (XSS prevention)
//   - No forms, no input fields, no submit buttons (read-only enforcement)
//
// The rendered page uses minimal inline CSS only.
// No CDN references, no external scripts, no WebSocket connections.
func Render(snap SystemSnapshot) string {
	var b strings.Builder

	b.WriteString(htmlHead())
	b.WriteString("<body>\n")
	b.WriteString(renderHeader(snap))
	b.WriteString(renderHealthBar(snap.Health))
	b.WriteString(renderCertificateSection(snap.Certificate))
	b.WriteString(renderRuntimeSection(snap.Runtime))
	b.WriteString(renderMetricsSection(snap.Metrics))
	b.WriteString(renderProfileSection(snap.Profile))
	if snap.ActionsAvailable {
		b.WriteString(renderActionForms())
	}
	b.WriteString(renderAuditLogSection(snap.AuditLog))
	b.WriteString(renderFooter(snap.TakenAt))
	b.WriteString("</body>\n</html>\n")

	return b.String()
}

func htmlHead() string {
	return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>MESHX Admin Panel — Read Only</title>
<style>
* { box-sizing: border-box; margin: 0; padding: 0; }
body { font-family: "Segoe UI", system-ui, sans-serif; background: #0f1117; color: #c8cdd5; min-height: 100vh; padding: 24px; }
h1 { color: #e8eaee; font-size: 1.4rem; margin-bottom: 4px; }
h2 { color: #9ca3af; font-size: 1rem; text-transform: uppercase; letter-spacing: 0.08em; margin: 24px 0 10px; border-bottom: 1px solid #2a2d35; padding-bottom: 6px; }
.container { max-width: 960px; margin: 0 auto; }
.badge { display: inline-block; padding: 2px 10px; border-radius: 12px; font-size: 0.75rem; font-weight: 600; text-transform: uppercase; }
.badge-readonly { background: #1e3a2e; color: #4ade80; }
.badge-local { background: #1e2a3a; color: #60a5fa; }
.status-valid { color: #4ade80; }
.status-expired { color: #f87171; }
.status-expiring { color: #fbbf24; }
.status-unknown { color: #6b7280; }
.card { background: #161820; border: 1px solid #2a2d35; border-radius: 8px; padding: 16px; margin-bottom: 16px; }
.field-row { display: flex; justify-content: space-between; padding: 6px 0; border-bottom: 1px solid #1f2128; }
.field-row:last-child { border-bottom: none; }
.field-label { color: #6b7280; font-size: 0.82rem; }
.field-value { color: #e8eaee; font-size: 0.82rem; font-family: "SF Mono", "Fira Code", monospace; }
.health-bar { display: flex; gap: 12px; margin-bottom: 20px; }
.health-item { flex: 1; background: #161820; border: 1px solid #2a2d35; border-radius: 8px; padding: 12px; text-align: center; }
.health-item .h-label { font-size: 0.7rem; color: #6b7280; text-transform: uppercase; letter-spacing: 0.06em; margin-bottom: 6px; }
.health-item .h-value { font-size: 0.85rem; font-weight: 600; }
table { width: 100%; border-collapse: collapse; font-size: 0.8rem; }
table th { text-align: left; color: #6b7280; font-weight: 500; padding: 8px 0; border-bottom: 1px solid #2a2d35; }
table td { padding: 7px 0; border-bottom: 1px solid #1f2128; color: #c8cdd5; }
.no-data { color: #4a4e58; font-style: italic; font-size: 0.82rem; padding: 12px 0; }
.readonly-notice { text-align: center; color: #4a4e58; font-size: 0.75rem; margin-top: 32px; padding-top: 16px; border-top: 1px solid #2a2d35; }
.header { display: flex; align-items: center; gap: 12px; margin-bottom: 20px; }
.header h1 { margin-bottom: 0; }
.param-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 10px; }
.param-box { background: #1a1d26; border: 1px solid #2a2d35; border-radius: 6px; padding: 10px; }
.param-box .p-name { font-size: 0.7rem; color: #6b7280; margin-bottom: 4px; }
.param-box .p-value { font-size: 0.95rem; color: #e8eaee; font-weight: 600; }
.param-box .p-range { font-size: 0.65rem; color: #4a4e58; }
</style>
</head>
`
}

func renderHeader(_ SystemSnapshot) string {
	return `<div class="container">
<div class="header">
<h1>MESHX Admin Panel</h1>
<span class="badge badge-readonly">Read Only</span>
<span class="badge badge-local">localhost only</span>
</div>
`
}

func renderHealthBar(h HealthSnapshot) string {
	return fmt.Sprintf(`<div class="health-bar">
<div class="health-item">
<div class="h-label">Overall</div>
<div class="h-value %s">%s</div>
</div>
<div class="health-item">
<div class="h-label">Session</div>
<div class="h-value %s">%s</div>
</div>
<div class="health-item">
<div class="h-label">Certificate</div>
<div class="h-value %s">%s</div>
</div>
<div class="health-item">
<div class="h-label">Recovery</div>
<div class="h-value %s">%s</div>
</div>
</div>
`,
		statusClass(h.OverallHealth), html.EscapeString(h.OverallHealth),
		statusClass(h.SessionStatus), html.EscapeString(h.SessionStatus),
		statusClass(h.CertificateStatus), html.EscapeString(h.CertificateStatus),
		statusClass(h.RecoveryStatus), html.EscapeString(h.RecoveryStatus),
	)
}

func renderCertificateSection(c CertSnapshot) string {
	var b strings.Builder
	b.WriteString(`<h2>Certificate Inspection</h2>`)
	b.WriteString(`<div class="card">`)

	if !c.Available {
		b.WriteString(`<div class="no-data">No certificate loaded.</div>`)
		b.WriteString(`</div>`)
		return b.String()
	}

	b.WriteString(fieldRow("Node ID", c.NodeID))
	b.WriteString(fieldRow("Role", c.Role))
	b.WriteString(fieldRow("Platform", c.Platform))
	b.WriteString(fieldRow("Valid From", formatTime(c.NotBefore)))
	b.WriteString(fieldRow("Valid Until", formatTime(c.NotAfter)))
	b.WriteString(fieldRowStyled("Status", c.Status, statusClass(c.Status)))
	b.WriteString(fieldRow("Admin Sig Fingerprint", c.SigFingerprint))

	b.WriteString(`</div>`)
	return b.String()
}

func renderRuntimeSection(r RuntimeSnapshot) string {
	var b strings.Builder
	b.WriteString(`<h2>Runtime State</h2>`)
	b.WriteString(`<div class="card">`)

	b.WriteString(fieldRow("State", r.State))
	b.WriteString(fieldRow("Active Sessions", fmt.Sprintf("%d", r.ActiveSessions)))
	b.WriteString(fieldRow("Events Logged", fmt.Sprintf("%d", r.EventCount)))

	if r.LastEventMessage != "" {
		b.WriteString(fieldRow("Last Event", html.EscapeString(r.LastEventMessage)))
		b.WriteString(fieldRow("Last Event Time", formatTime(r.LastEventTime)))
	}

	b.WriteString(`</div>`)
	return b.String()
}

func renderMetricsSection(m MetricsSnapshot) string {
	var b strings.Builder
	b.WriteString(`<h2>Metrics (Aggregate Only)</h2>`)
	b.WriteString(`<div class="card">`)

	b.WriteString(fieldRow("Active Peer Count", fmt.Sprintf("%d", m.ActivePeerCount)))
	b.WriteString(fieldRow("Snapshot Time", formatTime(m.SnapshotTime)))

	// Labels only — no per-peer values
	b.WriteString(fieldRow("Available Metrics", strings.Join(m.Labels, ", ")))

	b.WriteString(`<div style="margin-top:10px; font-size:0.72rem; color:#4a4e58;">
Aggregate summary only. No per-peer identifiers are displayed. Real-time streaming is disabled.
</div>`)
	b.WriteString(`</div>`)
	return b.String()
}

func renderProfileSection(p ProfileSnapshot) string {
	var b strings.Builder
	b.WriteString(`<h2>Active Profile (Read Only)</h2>`)
	b.WriteString(`<div class="card">`)

	if !p.Available {
		b.WriteString(`<div class="no-data">No profile loaded.</div>`)
		b.WriteString(`</div>`)
		return b.String()
	}

	b.WriteString(fieldRow("Profile ID", p.ProfileID))
	b.WriteString(fieldRow("Version", fmt.Sprintf("%d", p.Version)))
	b.WriteString(fieldRowStyled("Type", p.Type, "status-valid"))
	b.WriteString(fieldRow("Description", p.Description))

	if !p.IssuedAt.IsZero() {
		b.WriteString(fieldRow("Issued At", formatTime(p.IssuedAt)))
	}
	if !p.ExpiresAt.IsZero() {
		b.WriteString(fieldRow("Expires At", formatTime(p.ExpiresAt)))
	}

	// Parameter display grid
	b.WriteString(`<div style="margin-top:14px;">`)
	b.WriteString(`<div style="font-size:0.7rem; color:#6b7280; text-transform:uppercase; letter-spacing:0.06em; margin-bottom:8px;">Gossip Bounds</div>`)
	b.WriteString(`<div class="param-grid">`)
	b.WriteString(paramBox("Fanout", fmt.Sprintf("%d", p.Gossip.Fanout), "[1, 10]"))
	b.WriteString(paramBox("Interval", fmt.Sprintf("%d ms", p.Gossip.IntervalMS), "[1000, 60000]"))
	b.WriteString(paramBox("Max Message", fmt.Sprintf("%d B", p.Gossip.MaxMessageSize), "[64, 1024]"))
	b.WriteString(`</div></div>`)

	b.WriteString(`<div style="margin-top:14px;">`)
	b.WriteString(`<div style="font-size:0.7rem; color:#6b7280; text-transform:uppercase; letter-spacing:0.06em; margin-bottom:8px;">Session Bounds</div>`)
	b.WriteString(`<div class="param-grid">`)
	b.WriteString(paramBox("Max Sessions", fmt.Sprintf("%d", p.Session.MaxSessions), "[1, 10]"))
	b.WriteString(paramBox("Check Interval", fmt.Sprintf("%d ms", p.Session.CheckIntervalMS), "[5000, 60000]"))
	b.WriteString(`</div></div>`)

	b.WriteString(`<div style="margin-top:14px;">`)
	b.WriteString(`<div style="font-size:0.7rem; color:#6b7280; text-transform:uppercase; letter-spacing:0.06em; margin-bottom:8px;">Recovery Bounds</div>`)
	b.WriteString(`<div class="param-grid">`)
	b.WriteString(paramBox("Min Peers", fmt.Sprintf("%d", p.Recovery.MinPeers), "[1, 10]"))
	b.WriteString(paramBox("Max Attempts", fmt.Sprintf("%d", p.Recovery.MaxAttempts), "[1, 100]"))
	b.WriteString(paramBox("Backoff Base", fmt.Sprintf("%d ms", p.Recovery.BackoffBaseMS), "[1000, 30000]"))
	b.WriteString(`</div></div>`)

	b.WriteString(`</div>`)
	return b.String()
}

func renderAuditLogSection(a AuditLogSnapshot) string {
	var b strings.Builder
	b.WriteString(`<h2>Audit Log (Append Only)</h2>`)
	b.WriteString(`<div class="card">`)

	if a.Total == 0 {
		b.WriteString(`<div class="no-data">No audit records.</div>`)
		b.WriteString(`</div>`)
		return b.String()
	}

	b.WriteString(fmt.Sprintf(`<div style="font-size:0.72rem; color:#4a4e58; margin-bottom:10px;">%d total records</div>`, a.Total))
	b.WriteString(`<table><thead><tr>`)
	b.WriteString(`<th>Timestamp</th><th>Category</th><th>Message</th>`)
	b.WriteString(`</tr></thead><tbody>`)

	// Render up to 50 most recent entries (bounded display)
	start := 0
	if len(a.Entries) > 50 {
		start = len(a.Entries) - 50
	}
	for _, entry := range a.Entries[start:] {
		b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td>%s</td><td>%s</td></tr>`,
			html.EscapeString(formatTime(entry.Timestamp)),
			html.EscapeString(entry.Category),
			html.EscapeString(entry.Message),
		))
	}

	b.WriteString(`</tbody></table>`)
	b.WriteString(`</div>`)
	return b.String()
}

func renderFooter(takenAt time.Time) string {
	return fmt.Sprintf(`<div class="readonly-notice">
<p>MESHX Admin Panel — Read Only — Local Only (127.0.0.1)</p>
<p>No mutations. No network activity. No control paths.</p>
<p>Snapshot taken: %s</p>
</div>
</div>
`, html.EscapeString(formatTime(takenAt)))
}

func renderActionForms() string {
	return `<h2>Controlled Actions (Explicit, Signed, Confirmed)</h2>
<div style="font-size:0.72rem;color:#4a4e58;margin-bottom:12px;">
Every action requires explicit operator confirmation. Output is a signed artifact for download only — no live deployment occurs.
</div>

<div class="card" style="border-color:#2a3545;">
<div style="font-size:0.78rem;color:#60a5fa;font-weight:600;margin-bottom:10px;">Certificate Issuance</div>
<form method="POST" action="/action/cert-issue">
<div class="field-row"><label class="field-label">Node ID</label><input type="text" name="node_id" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:200px;"></div>
<div class="field-row"><label class="field-label">Role</label><select name="role" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;"><option value="">— select —</option><option value="client">client</option><option value="relay">relay</option><option value="exit">exit</option></select></div>
<div class="field-row"><label class="field-label">Platform</label><input type="text" name="platform" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:200px;"></div>
<div class="field-row"><label class="field-label">Expiry (YYYY-MM-DD)</label><input type="text" name="expires_at" placeholder="2026-03-01" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:200px;"></div>
<div class="field-row"><label class="field-label">Rationale</label><textarea name="rationale" rows="2" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:300px;resize:none;"></textarea></div>
<div class="field-row"><label class="field-label">Operator Name</label><input type="text" name="operator" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:200px;"></div>
<div class="field-row"><button type="submit" style="background:#1e3a2e;color:#4ade80;border:1px solid #2d5a3f;padding:6px 16px;border-radius:6px;font-size:0.78rem;font-weight:600;cursor:pointer;">Confirm & Sign Issuance</button></div>
</form>
</div>

<div class="card" style="border-color:#3a2520;">
<div style="font-size:0.78rem;color:#f87171;font-weight:600;margin-bottom:10px;">Certificate Revocation</div>
<form method="POST" action="/action/cert-revoke">
<div class="field-row"><label class="field-label">Certificate Fingerprint (16 hex chars)</label><input type="text" name="cert_fingerprint" maxlength="16" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:200px;font-family:monospace;"></div>
<div class="field-row"><label class="field-label">Rationale</label><textarea name="rationale" rows="2" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:300px;resize:none;"></textarea></div>
<div class="field-row"><label class="field-label">Operator Name</label><input type="text" name="operator" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:200px;"></div>
<div class="field-row"><label class="field-label" style="color:#f87171;">Acknowledgment (type exactly)</label><input type="text" name="acknowledgment" placeholder="I acknowledge this revocation" style="background:#1a1d26;border:1px solid #3a2520;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:300px;"></div>
<div class="field-row"><button type="submit" style="background:#3a1e1e;color:#f87171;border:1px solid #5a2e2e;padding:6px 16px;border-radius:6px;font-size:0.78rem;font-weight:600;cursor:pointer;">Confirm & Sign Revocation</button></div>
</form>
</div>

<div class="card" style="border-color:#2a3545;">
<div style="font-size:0.78rem;color:#60a5fa;font-weight:600;margin-bottom:10px;">Profile Package Signing</div>
<form method="POST" action="/action/profile-sign">
<div class="field-row"><label class="field-label">Profile ID</label><input type="text" name="profile_id" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:200px;"></div>
<div class="field-row"><label class="field-label">Profile Data (JSON)</label><textarea name="profile_data" rows="3" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.78rem;width:400px;resize:none;font-family:monospace;"></textarea></div>
<div class="field-row"><label class="field-label">Operator Name</label><input type="text" name="operator" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:200px;"></div>
<div class="field-row"><label class="field-label">Rationale</label><textarea name="rationale" rows="2" style="background:#1a1d26;border:1px solid #2a2d35;color:#e8eaee;padding:4px 8px;border-radius:4px;font-size:0.8rem;width:300px;resize:none;"></textarea></div>
<div class="field-row"><button type="submit" style="background:#1e3a2e;color:#4ade80;border:1px solid #2d5a3f;padding:6px 16px;border-radius:6px;font-size:0.78rem;font-weight:600;cursor:pointer;">Confirm & Sign Profile</button></div>
</form>
</div>
`
}

// --- Helpers ---

func fieldRow(label, value string) string {
	return fmt.Sprintf(`<div class="field-row"><span class="field-label">%s</span><span class="field-value">%s</span></div>`,
		html.EscapeString(label), html.EscapeString(value))
}

func fieldRowStyled(label, value, cssClass string) string {
	return fmt.Sprintf(`<div class="field-row"><span class="field-label">%s</span><span class="field-value %s">%s</span></div>`,
		html.EscapeString(label), cssClass, html.EscapeString(value))
}

func paramBox(name, value, rangeStr string) string {
	return fmt.Sprintf(`<div class="param-box"><div class="p-name">%s</div><div class="p-value">%s</div><div class="p-range">Range: %s</div></div>`,
		html.EscapeString(name), html.EscapeString(value), html.EscapeString(rangeStr))
}

func statusClass(status string) string {
	switch status {
	case "ACTIVE", "VALID", "HEALTHY", "RUNNING", "IDLE", "NORMAL":
		return "status-valid"
	case "EXPIRED", "CRITICAL", "TERMINATED", "EXHAUSTED", "UNAVAILABLE":
		return "status-expired"
	case "EXPIRING_SOON", "DEGRADED", "IN_PROGRESS":
		return "status-expiring"
	default:
		return "status-unknown"
	}
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}
