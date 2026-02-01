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
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/provider"
	"github.com/iRavenIO/MESHX/client/manager/store"
)

// --- Page Data Types ---

// IndexPage holds data for the dashboard landing page.
type IndexPage struct {
	Title              string
	NodeCount          int
	NodesByRole        map[string]int
	NodesByStatus      map[string]int
	AuditEntryCount    int
	LastAuditTime      string
	LastAuditEntries   []audit.Entry
	ProviderConfigured bool
	ProviderCount      int
	ArtifactCount      int
	UptimeStr          string
	SessionTimeLeft    string
	YubiKeyStatus      string // "detected", "not_detected", "touch_required"
	SetupComplete      bool
}

// HealthPage holds structured health data for the health check page.
type HealthPage struct {
	Title           string
	UptimeStr       string
	StartedAt       string
	RegistryOK      bool
	NodeCount       int
	AuditOK         bool
	AuditEntryCount int
	AuditPath       string
	ProviderTokenOK bool
	ProviderHint    string
	YubiKeyOK       bool
	YubiKeyHint     string
	SecureStoreOK   bool
	Subsystems      []SubsystemHealth
}

// SubsystemHealth represents a single subsystem status.
type SubsystemHealth struct {
	Name   string
	OK     bool
	Detail string
}

// NodesPage holds data for the node registry page.
type NodesPage struct {
	Title string
	Nodes []store.LegacyNode
}

// NodeDetailPage holds data for a single node detail view.
type NodeDetailPage struct {
	Title          string
	Node           store.LegacyNode
	Artifacts      []ArtifactSummary
	StatusHistory  []StatusEvent
	CanIssue       bool
	CanRevoke      bool
	ActionGateHTML string
}

// ArtifactSummary represents an artifact for display.
type ArtifactSummary struct {
	ID        string
	Type      string
	Status    string
	CreatedAt string
	Operator  string
}

// StatusEvent represents a node status change.
type StatusEvent struct {
	Status    string
	Timestamp string
	Actor     string
}

// AuditPage holds data for the audit log page.
type AuditPage struct {
	Title      string
	Entries    []audit.Entry
	Filter     string
	TotalCount int
}

// ProviderPage holds data for the cloud provider configuration page.
type ProviderPage struct {
	Title           string
	TokenConfigured bool
	TokenHint       string
	Providers       []ProviderAccount
}

// ProviderAccount represents a configured provider account.
type ProviderAccount struct {
	ID           string
	Name         string
	Type         string
	Status       string
	TokenHint    string
	LastVerified string
}

// LoginPage holds data for the locked/login screen.
type LoginPage struct {
	Title         string
	Locked        bool
	ErrorMsg      string
	RateLimit     bool
	SetupRequired bool
	DeviceHint    string
	YubiKeyInfo   *YubiKeyDisplayInfo
}

// YubiKeyDisplayInfo holds YubiKey state for UI display.
type YubiKeyDisplayInfo struct {
	Present      bool
	SerialNumber string
	FirmwareVer  string
	SlotName     string
	KeyAlgo      string
}

// SetupPage holds data for the setup wizard screens.
type SetupPage struct {
	Title       string
	Step        int
	TotalSteps  int
	StepTitle   string
	StepDesc    string
	ErrorMsg    string
	Completed   bool
	PubKeyHint  string
	StoreStatus string
	YubiKeyInfo *YubiKeyDisplayInfo
}

// MapPage holds data for the world map node visualization.
type MapPage struct {
	Title    string
	Nodes    []MapNode
	Summary  MapSummary
	MapSVG   string
	HasNodes bool
}

// MapNode represents a node positioned on the map.
type MapNode struct {
	Name      string
	Role      string
	Status    string
	Region    string
	X         float64
	Y         float64
	Color     string
	RingStyle string
}

// MapSummary holds node counts by role for the map legend.
type MapSummary struct {
	Clients   int
	Relays    int
	Exits     int
	Observers int
	Total     int
}

// ProvisionPage holds data for the provisioning workflow.
type ProvisionPage struct {
	Title     string
	Templates []ProvisionTemplate
	Regions   []string
	Sizes     []string
	Images    []string
}

// ProvisionTemplate represents a saved provision template.
type ProvisionTemplate struct {
	ID       string
	Name     string
	Region   string
	Size     string
	Image    string
	Firewall string
}

// ActionGatePage holds data for the action confirmation modal.
type ActionGatePage struct {
	Title       string
	ActionType  string
	Description string
	NodeName    string
	RequiresPIN bool
	ErrorMsg    string
}

// MessagePage holds data for success/error message pages.
type MessagePage struct {
	Title    string
	Message  string
	IsError  bool
	BackLink string
}

// YubiKeyTestPage holds data for the YubiKey test page.
type YubiKeyTestPage struct {
	Title        string
	Detected     bool
	SerialNumber string
	FirmwareVer  string
	SlotName     string
	KeyAlgo      string
	TestResult   string // "pending", "success", "failed"
	ErrorMsg     string
	TouchTested  bool
}

// NavState holds the current navigation state for rendering.
type NavState struct {
	CurrentPage     string
	SessionActive   bool
	SessionTimeLeft string
	YubiKeyStatus   string
	SetupComplete   bool
	ProviderCount   int
}

// AddNodeWizardPage holds data for the multi-step Add Node wizard.
type AddNodeWizardPage struct {
	Title             string
	Step              int // 0=intent, 1=provider, 2=configure, 3=preview, 4=apply
	ErrorMsg          string
	Accounts          []ProviderAccount
	SelectedAccountID string
	Capabilities      *Capabilities
	Intent            string // "provision" or "manual"
	NodeName          string
	NodeRole          string
	Platform          string
	SelectedRegion    string
	SelectedSize      string
	SelectedImage     string
	Tags              string
	Operator          string
	ShowYubiKeyPrompt bool
}

// Capabilities holds cached provider capabilities for the wizard.
type Capabilities struct {
	Regions   []Region
	Sizes     []Size
	Images    []Image
	FetchedAt string
	Error     string
}

// Region represents a cloud region for the wizard.
type Region struct {
	Slug      string
	Name      string
	Available bool
}

// Size represents a VM size for the wizard.
type Size struct {
	Slug        string
	Name        string
	VCPUs       int
	MemoryGB    float64
	DiskGB      int
	CostMonthly float64
	Available   bool
}

// Image represents an OS image for the wizard.
type Image struct {
	ID           int
	Name         string
	Distribution string
}

// ProvisionSuccessPage holds data for the provisioning success page.
type ProvisionSuccessPage struct {
	Title     string
	NodeName  string
	Role      string
	Region    string
	DropletID int
	IPAddress string
	NextSteps []string
}

// DropletsPage holds data for the droplets management page.
type DropletsPage struct {
	Title     string
	AccountID string
	Droplets  []provider.Droplet
	ErrorMsg  string
}

// --- CSS ---

const pageCSS = `<style>
:root {
  --bg-primary: #0f1117;
  --bg-secondary: #1e293b;
  --bg-tertiary: #2d3a4a;
  --text-primary: #f1f5f9;
  --text-secondary: #e2e8f0;
  --text-muted: #94a3b8;
  --text-dim: #64748b;
  --accent-blue: #7dd3fc;
  --accent-purple: #a78bfa;
  --accent-green: #4ade80;
  --accent-red: #f87171;
  --accent-orange: #fb923c;
  --border-color: #2d3a4a;
}
* { box-sizing: border-box; }
body { font-family: "Segoe UI", system-ui, -apple-system, sans-serif; margin: 0; padding: 0; background: var(--bg-primary); color: var(--text-secondary); line-height: 1.5; }
.shell { max-width: 1200px; margin: 0 auto; padding: 0 16px 24px; }

/* Header/Nav */
.header { display: flex; align-items: center; justify-content: space-between; padding: 16px 0; border-bottom: 1px solid var(--border-color); margin-bottom: 24px; }
.brand { display: flex; align-items: center; gap: 12px; text-decoration: none; }
.brand svg { width: 36px; height: 36px; }
.brand-text { font-size: 18px; font-weight: 600; color: var(--text-primary); }
nav { display: flex; gap: 8px; flex-wrap: wrap; }
nav a { color: var(--accent-blue); text-decoration: none; font-size: 13px; padding: 6px 12px; border-radius: 6px; transition: background 0.2s; }
nav a:hover { background: var(--bg-secondary); color: var(--text-primary); }
nav a.active { background: var(--bg-secondary); color: var(--text-primary); }
.status-pills { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.pill { display: inline-flex; align-items: center; gap: 4px; padding: 4px 10px; border-radius: 12px; font-size: 11px; font-weight: 500; background: var(--bg-secondary); }
.pill.ok { color: var(--accent-green); }
.pill.warn { color: var(--accent-orange); }
.pill.error { color: var(--accent-red); }
.pill.info { color: var(--accent-blue); }
.pill-dot { width: 6px; height: 6px; border-radius: 50%; }
.pill-dot.ok { background: var(--accent-green); }
.pill-dot.warn { background: var(--accent-orange); }
.pill-dot.error { background: var(--accent-red); }
.pill-dot.info { background: var(--accent-blue); }

/* Typography */
h1 { font-size: 24px; color: var(--text-primary); margin: 0 0 24px; font-weight: 600; }
h2 { font-size: 16px; color: var(--text-muted); margin: 0 0 16px; font-weight: 500; }
h3 { font-size: 14px; color: var(--text-muted); margin: 0 0 12px; font-weight: 500; }
p { margin: 0 0 16px; }
a { color: var(--accent-blue); text-decoration: none; }
a:hover { text-decoration: underline; }
code { font-family: "SF Mono", "Fira Code", monospace; font-size: 12px; background: var(--bg-tertiary); padding: 2px 6px; border-radius: 4px; }

/* Cards */
.card { background: var(--bg-secondary); border-radius: 12px; padding: 20px; margin-bottom: 16px; }
.card-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; }
.card-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 16px; }
.stat-card { text-align: center; padding: 24px 16px; }
.stat-value { font-size: 36px; font-weight: 700; color: var(--text-primary); margin-bottom: 4px; }
.stat-label { font-size: 12px; color: var(--text-dim); text-transform: uppercase; letter-spacing: 1px; }
.stat-sub { font-size: 11px; color: var(--text-muted); margin-top: 8px; }

/* Tables */
table { width: 100%; border-collapse: collapse; font-size: 13px; }
th { text-align: left; padding: 12px; border-bottom: 2px solid var(--border-color); color: var(--text-dim); font-weight: 500; font-size: 11px; text-transform: uppercase; letter-spacing: 0.5px; }
td { padding: 12px; border-bottom: 1px solid var(--bg-tertiary); }
tr:hover { background: rgba(125, 211, 252, 0.05); }
.table-actions { display: flex; gap: 8px; }
.table-link { color: var(--accent-blue); cursor: pointer; }
.table-link:hover { text-decoration: underline; }

/* Status badges */
.badge { display: inline-block; padding: 3px 10px; border-radius: 12px; font-size: 11px; font-weight: 500; background: var(--bg-tertiary); }
.badge-client { color: var(--accent-blue); background: rgba(125, 211, 252, 0.15); }
.badge-relay { color: var(--accent-purple); background: rgba(167, 139, 250, 0.15); }
.badge-exit { color: var(--accent-green); background: rgba(74, 222, 128, 0.15); }
.badge-observer { color: var(--text-muted); background: var(--bg-tertiary); }
.status-not_enrolled, .status-NOT_ENROLLED { color: var(--text-muted); }
.status-artifact_created, .status-ARTIFACT_CREATED { color: var(--accent-blue); }
.status-distributed, .status-DISTRIBUTED { color: var(--accent-purple); }
.status-ingested, .status-INGESTED { color: var(--accent-purple); }
.status-staged, .status-STAGED { color: var(--accent-orange); }
.status-activated, .status-ACTIVATED { color: var(--accent-green); }
.status-revoked, .status-REVOKED { color: var(--accent-red); }

/* Forms */
.form-group { margin-bottom: 16px; }
.form-label { display: block; font-size: 12px; color: var(--text-muted); margin-bottom: 6px; }
.form-input { width: 100%; padding: 10px 12px; background: var(--bg-primary); border: 1px solid var(--border-color); border-radius: 8px; color: var(--text-secondary); font-size: 14px; }
.form-input:focus { outline: none; border-color: var(--accent-blue); }
.form-select { width: 100%; padding: 10px 12px; background: var(--bg-primary); border: 1px solid var(--border-color); border-radius: 8px; color: var(--text-secondary); font-size: 14px; }
.form-textarea { width: 100%; padding: 10px 12px; background: var(--bg-primary); border: 1px solid var(--border-color); border-radius: 8px; color: var(--text-secondary); font-size: 14px; min-height: 80px; resize: vertical; }
.btn { display: inline-block; padding: 10px 24px; border: none; border-radius: 8px; font-size: 14px; font-weight: 600; cursor: pointer; text-decoration: none; transition: opacity 0.2s; }
.btn:hover { opacity: 0.9; }
.btn-primary { background: var(--accent-blue); color: var(--bg-primary); }
.btn-danger { background: var(--accent-red); color: white; }
.btn-secondary { background: var(--bg-tertiary); color: var(--text-secondary); }
.btn-sm { padding: 6px 12px; font-size: 12px; }
.btn-block { width: 100%; }

/* Alerts/Messages */
.alert { padding: 12px 16px; border-radius: 8px; font-size: 13px; margin-bottom: 16px; }
.alert-error { background: rgba(248, 113, 113, 0.15); color: var(--accent-red); border: 1px solid rgba(248, 113, 113, 0.3); }
.alert-success { background: rgba(74, 222, 128, 0.15); color: var(--accent-green); border: 1px solid rgba(74, 222, 128, 0.3); }
.alert-warning { background: rgba(251, 146, 60, 0.15); color: var(--accent-orange); border: 1px solid rgba(251, 146, 60, 0.3); }
.alert-info { background: rgba(125, 211, 252, 0.15); color: var(--accent-blue); border: 1px solid rgba(125, 211, 252, 0.3); }

/* Audit entries */
.entry-row { display: flex; gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--bg-tertiary); font-size: 12px; align-items: flex-start; }
.entry-time { color: var(--text-dim); min-width: 160px; font-family: monospace; }
.entry-action { color: var(--accent-blue); min-width: 140px; font-weight: 500; }
.entry-actor { color: var(--accent-purple); min-width: 100px; }
.entry-detail { color: var(--text-muted); flex: 1; }
.outcome-success { color: var(--accent-green); min-width: 60px; text-align: right; }
.outcome-error { color: var(--accent-red); min-width: 60px; text-align: right; }
.outcome-denied { color: var(--accent-orange); min-width: 60px; text-align: right; }
.outcome-pending { color: var(--text-dim); min-width: 60px; text-align: right; }

/* Empty state */
.empty-state { text-align: center; padding: 48px 24px; color: var(--text-dim); }
.empty-state-icon { font-size: 48px; margin-bottom: 16px; opacity: 0.5; }
.empty-state-text { font-size: 14px; }

/* Map */
.map-container { position: relative; background: var(--bg-primary); border-radius: 12px; overflow: hidden; }
.map-svg { width: 100%; height: auto; display: block; }
.map-node { position: absolute; transform: translate(-50%, -50%); cursor: pointer; }
.map-node-dot { width: 12px; height: 12px; border-radius: 50%; border: 2px solid; }
.map-node-label { position: absolute; top: 16px; left: 50%; transform: translateX(-50%); white-space: nowrap; font-size: 10px; background: var(--bg-secondary); padding: 2px 6px; border-radius: 4px; opacity: 0; transition: opacity 0.2s; }
.map-node:hover .map-node-label { opacity: 1; }
.map-legend { display: flex; gap: 16px; padding: 16px; background: var(--bg-secondary); border-radius: 8px; margin-top: 16px; flex-wrap: wrap; }
.legend-item { display: flex; align-items: center; gap: 6px; font-size: 12px; }
.legend-dot { width: 10px; height: 10px; border-radius: 50%; }

/* Action gate */
.action-gate { background: var(--bg-tertiary); border-radius: 8px; padding: 20px; margin-top: 16px; border: 1px solid var(--border-color); }
.action-gate-title { font-size: 14px; font-weight: 600; color: var(--accent-orange); margin-bottom: 12px; }
.action-gate-desc { font-size: 13px; color: var(--text-muted); margin-bottom: 16px; }

/* Utilities */
.text-muted { color: var(--text-muted); }
.text-dim { color: var(--text-dim); }
.text-success { color: var(--accent-green); }
.text-error { color: var(--accent-red); }
.text-warning { color: var(--accent-orange); }
.text-info { color: var(--accent-blue); }
.text-sm { font-size: 12px; }
.text-xs { font-size: 11px; }
.mt-0 { margin-top: 0; }
.mb-0 { margin-bottom: 0; }
.mb-8 { margin-bottom: 8px; }
.mb-16 { margin-bottom: 16px; }
.mb-24 { margin-bottom: 24px; }
.flex { display: flex; }
.flex-between { justify-content: space-between; }
.flex-center { align-items: center; }
.gap-8 { gap: 8px; }
.gap-16 { gap: 16px; }
</style>
`

// --- Common Shell ---

func writeHeader(w io.Writer, title string, nav NavState) {
	escaped := html.EscapeString(title)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<link rel="icon" href="%s">
%s
</head>
<body>
<div class="shell">
`, escaped, LogoSVGDataURL(), pageCSS)

	// Header with branding
	fmt.Fprintf(w, `<header class="header">
<a href="/" class="brand">
%s
<span class="brand-text">MESHX Manager</span>
</a>
<div class="status-pills">
`, LogoSVG)

	// YubiKey status pill - clickable to test YubiKey
	ykClass := "error"
	ykText := "YubiKey: Not detected"
	switch nav.YubiKeyStatus {
	case "detected":
		ykClass = "ok"
		ykText = "YubiKey: Ready"
	case "touch_required":
		ykClass = "warn"
		ykText = "YubiKey: Touch required"
	}
	fmt.Fprintf(w, `<a href="/yubikey/test" class="pill %s" style="text-decoration:none; cursor:pointer;" title="Click to test YubiKey"><span class="pill-dot %s"></span>%s</a>
`, ykClass, ykClass, ykText)

	// Session status pill
	if nav.SessionActive {
		fmt.Fprintf(w, `<span class="pill ok"><span class="pill-dot ok"></span>Session: %s</span>
`, html.EscapeString(nav.SessionTimeLeft))
	} else {
		fmt.Fprintf(w, `<span class="pill error"><span class="pill-dot error"></span>Locked</span>
`)
	}

	// Setup status
	if !nav.SetupComplete {
		fmt.Fprintf(w, `<span class="pill warn"><span class="pill-dot warn"></span>Setup required</span>
`)
	}

	// Provider count
	if nav.ProviderCount > 0 {
		fmt.Fprintf(w, `<span class="pill info"><span class="pill-dot info"></span>Providers: %d</span>
`, nav.ProviderCount)
	}

	fmt.Fprintf(w, `</div>
</header>
`)

	// Navigation
	currentPage := nav.CurrentPage
	navLink := func(href, label, page string) string {
		class := ""
		if currentPage == page {
			class = ` class="active"`
		}
		return fmt.Sprintf(`<a href="%s"%s>%s</a>`, href, class, label)
	}

	fmt.Fprintf(w, `<nav>
%s
%s
%s
%s
%s
%s
%s
%s
%s
</nav>
`,
		navLink("/", "Dashboard", "dashboard"),
		navLink("/nodes", "Nodes", "nodes"),
		navLink("/droplets", "Servers", "droplets"),
		navLink("/map", "Map", "map"),
		navLink("/providers", "Providers", "providers"),
		navLink("/provision", "Provision", "provision"),
		navLink("/audit", "Audit", "audit"),
		navLink("/health", "Health", "health"),
		`<a href="/logout" style="margin-left:auto;">Logout</a>`,
	)

	fmt.Fprintf(w, `<h1>%s</h1>
`, escaped)
}

func writePageEnd(w io.Writer) {
	fmt.Fprintf(w, `</div>
</body>
</html>
`)
}

// Legacy function for backwards compatibility
func writePageStart(w io.Writer, title string) {
	writeHeader(w, title, NavState{CurrentPage: "", SessionActive: true, SetupComplete: true})
}

// --- Dashboard ---

// RenderIndex writes the dashboard HTML.
func RenderIndex(w io.Writer, page IndexPage) {
	nav := NavState{
		CurrentPage:     "dashboard",
		SessionActive:   page.SessionTimeLeft != "",
		SessionTimeLeft: page.SessionTimeLeft,
		YubiKeyStatus:   page.YubiKeyStatus,
		SetupComplete:   page.SetupComplete,
		ProviderCount:   page.ProviderCount,
	}
	writeHeader(w, page.Title, nav)

	// Stats cards
	fmt.Fprintf(w, `<div class="card-grid mb-24">
<div class="card stat-card">
  <div class="stat-value">%d</div>
  <div class="stat-label">Nodes</div>
  <div class="stat-sub">`, page.NodeCount)

	if len(page.NodesByRole) > 0 {
		parts := []string{}
		for role, count := range page.NodesByRole {
			parts = append(parts, fmt.Sprintf("%d %s", count, role))
		}
		fmt.Fprintf(w, "%s", html.EscapeString(strings.Join(parts, " · ")))
	}
	fmt.Fprintf(w, `</div>
</div>

<div class="card stat-card">
  <div class="stat-value">%d</div>
  <div class="stat-label">Providers</div>
  <div class="stat-sub">%s</div>
</div>

<div class="card stat-card">
  <div class="stat-value">%d</div>
  <div class="stat-label">Artifacts</div>
  <div class="stat-sub">Enrollment & revocation</div>
</div>

<div class="card stat-card">
  <div class="stat-value">%d</div>
  <div class="stat-label">Audit Entries</div>
  <div class="stat-sub">%s</div>
</div>
</div>
`,
		page.ProviderCount,
		func() string {
			if page.ProviderConfigured {
				return "Connected"
			}
			return "Not configured"
		}(),
		page.ArtifactCount,
		page.AuditEntryCount,
		func() string {
			if page.LastAuditTime != "" {
				return "Last: " + html.EscapeString(page.LastAuditTime)
			}
			return "No activity"
		}(),
	)

	// Quick actions
	fmt.Fprintf(w, `<div class="card">
<h2>Quick Actions</h2>
<div class="flex gap-16" style="flex-wrap:wrap;">
  <a href="/nodes" class="btn btn-primary">Manage Nodes</a>
  <a href="/providers" class="btn btn-secondary">Configure Providers</a>
  <a href="/map" class="btn btn-secondary">View Map</a>
  <a href="/audit" class="btn btn-secondary">Audit Log</a>
</div>
</div>
`)

	// Recent audit entries
	if len(page.LastAuditEntries) > 0 {
		fmt.Fprintf(w, `<div class="card">
<div class="card-header">
  <h2 class="mb-0">Recent Activity</h2>
  <a href="/audit" class="text-sm">View all</a>
</div>
`)
		for i := len(page.LastAuditEntries) - 1; i >= 0 && i >= len(page.LastAuditEntries)-5; i-- {
			e := page.LastAuditEntries[i]
			outcomeClass := "outcome-" + e.Outcome
			ts := e.Timestamp.UTC().Format("Jan 02 15:04")
			fmt.Fprintf(w, `<div class="entry-row">
  <span class="entry-time">%s</span>
  <span class="entry-action">%s</span>
  <span class="entry-actor">%s</span>
  <span class="entry-detail">%s</span>
  <span class="%s">%s</span>
</div>
`, html.EscapeString(ts), html.EscapeString(e.Action), html.EscapeString(e.Actor),
				html.EscapeString(truncate(e.Detail, 60)), outcomeClass, html.EscapeString(e.Outcome))
		}
		fmt.Fprintf(w, `</div>
`)
	}

	// System info
	fmt.Fprintf(w, `<div class="card">
<h2>System Info</h2>
<p class="text-muted text-sm mb-0">
  Uptime: %s · Bound to 127.0.0.1:9090 · Local-only · All operations audited
</p>
</div>
`, html.EscapeString(page.UptimeStr))

	writePageEnd(w)
}

// --- Nodes ---

// RenderNodes writes the node registry HTML.
func RenderNodes(w io.Writer, page NodesPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "nodes", SessionActive: true, SetupComplete: true})

	// Add node button - links to wizard
	fmt.Fprintf(w, `<div class="card">
<div class="card-header">
  <h2 class="mb-0">Node Registry</h2>
  <a href="/nodes/add" class="btn btn-primary btn-sm">Add Node</a>
</div>
`)

	if len(page.Nodes) == 0 {
		fmt.Fprintf(w, `<div class="empty-state">
  <div class="empty-state-icon">📦</div>
  <p class="empty-state-text">No nodes registered yet. <a href="/nodes/add">Add your first node</a>.</p>
</div>
`)
	} else {
		fmt.Fprintf(w, `<table>
<thead>
<tr>
  <th>Name</th>
  <th>Role</th>
  <th>Platform</th>
  <th>Region</th>
  <th>Status</th>
  <th>Created</th>
  <th>Actions</th>
</tr>
</thead>
<tbody>
`)
		for _, n := range page.Nodes {
			// Fix for %!s(MISSING) bug - properly escape all values including statusClass
			statusClass := html.EscapeString("status-" + string(n.EnrollmentStatus))
			roleClass := "badge-" + string(n.Role)
			fmt.Fprintf(w, `<tr>
  <td><a href="/nodes/%s" class="table-link">%s</a></td>
  <td><span class="badge %s">%s</span></td>
  <td>%s</td>
  <td>%s</td>
  <td><span class="%s">%s</span></td>
  <td class="text-dim">%s</td>
  <td class="table-actions">
    <a href="/nodes/%s" class="btn btn-secondary btn-sm">View</a>
    <form method="POST" action="/api/nodes/remove" style="display:inline;" onsubmit="return confirm('Remove %s from registry?');">
      <input type="hidden" name="name" value="%s">
      <button type="submit" class="btn btn-danger btn-sm">Remove</button>
    </form>
  </td>
</tr>
`,
				html.EscapeString(n.Name),
				html.EscapeString(n.Name),
				html.EscapeString(roleClass),
				html.EscapeString(string(n.Role)),
				html.EscapeString(n.Platform),
				html.EscapeString(n.Region),
				statusClass,
				html.EscapeString(string(n.EnrollmentStatus)),
				n.CreatedAt.UTC().Format("2006-01-02"),
				html.EscapeString(n.Name),
				html.EscapeString(n.Name),
				html.EscapeString(n.Name),
			)
		}
		fmt.Fprintf(w, `</tbody>
</table>
`)
	}
	fmt.Fprintf(w, `</div>
`)

	writePageEnd(w)
}

// RenderNodeDetail writes a single node detail page.
func RenderNodeDetail(w io.Writer, page NodeDetailPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "nodes", SessionActive: true, SetupComplete: true})

	n := page.Node
	statusClass := html.EscapeString("status-" + string(n.EnrollmentStatus))
	roleClass := "badge-" + string(n.Role)

	fmt.Fprintf(w, `<div class="card">
<div class="card-header">
  <div>
    <h2 class="mb-0">%s</h2>
    <p class="text-muted text-sm mt-0">Node Details</p>
  </div>
  <span class="badge %s">%s</span>
</div>

<div style="display:grid; grid-template-columns:repeat(auto-fit, minmax(200px, 1fr)); gap:16px;">
  <div>
    <div class="text-dim text-xs">ROLE</div>
    <div><span class="badge %s">%s</span></div>
  </div>
  <div>
    <div class="text-dim text-xs">PLATFORM</div>
    <div>%s</div>
  </div>
  <div>
    <div class="text-dim text-xs">REGION</div>
    <div>%s</div>
  </div>
  <div>
    <div class="text-dim text-xs">STATUS</div>
    <div class="%s">%s</div>
  </div>
  <div>
    <div class="text-dim text-xs">CREATED</div>
    <div>%s</div>
  </div>
  <div>
    <div class="text-dim text-xs">UPDATED</div>
    <div>%s</div>
  </div>
</div>
`,
		html.EscapeString(n.Name),
		html.EscapeString(roleClass),
		html.EscapeString(string(n.Role)),
		html.EscapeString(roleClass),
		html.EscapeString(string(n.Role)),
		html.EscapeString(n.Platform),
		html.EscapeString(n.Region),
		statusClass,
		html.EscapeString(string(n.EnrollmentStatus)),
		n.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		n.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
	)

	if n.Notes != "" {
		fmt.Fprintf(w, `<div style="margin-top:16px;">
  <div class="text-dim text-xs">NOTES</div>
  <div class="text-muted">%s</div>
</div>
`, html.EscapeString(n.Notes))
	}

	fmt.Fprintf(w, `</div>
`)

	// Actions card
	fmt.Fprintf(w, `<div class="card">
<h2>Actions</h2>
<div class="alert alert-warning text-sm">
  Actions require: Operator name + Rationale
</div>
`)

	if page.CanIssue {
		fmt.Fprintf(w, `<div class="action-gate">
<div class="action-gate-title">Issue Enrollment Artifact</div>
<div class="action-gate-desc">Creates an enrollment artifact for this node.</div>
<form method="POST" action="/api/workflow/apply">
  <input type="hidden" name="artifact_type" value="enrollment">
  <input type="hidden" name="node_name" value="%s">
  <div class="form-group">
    <label class="form-label">Operator Name</label>
    <input type="text" name="operator" class="form-input" required placeholder="Your name">
  </div>
  <div class="form-group">
    <label class="form-label">Rationale</label>
    <input type="text" name="payload" class="form-input" required placeholder="Reason for enrollment">
  </div>
  <button type="submit" class="btn btn-primary">Issue Enrollment</button>
</form>
</div>
`, html.EscapeString(n.Name))
	}

	if page.CanRevoke {
		fmt.Fprintf(w, `<div class="action-gate" style="margin-top:16px;">
<div class="action-gate-title" style="color:var(--accent-red);">Revoke Node</div>
<div class="action-gate-desc">Creates a revocation artifact for this node. This action cannot be undone.</div>
<form method="POST" action="/api/workflow/apply">
  <input type="hidden" name="artifact_type" value="revoke">
  <input type="hidden" name="node_name" value="%s">
  <div class="form-group">
    <label class="form-label">Operator Name</label>
    <input type="text" name="operator" class="form-input" required placeholder="Your name">
  </div>
  <div class="form-group">
    <label class="form-label">Reason for Revocation</label>
    <input type="text" name="payload" class="form-input" required placeholder="Reason">
  </div>
  <button type="submit" class="btn btn-danger">Revoke Node</button>
</form>
</div>
`, html.EscapeString(n.Name))
	}

	// Always show delete option to remove from registry
	fmt.Fprintf(w, `<div class="action-gate" style="margin-top:16px;">
<div class="action-gate-title" style="color:var(--accent-orange);">Remove from Registry</div>
<div class="action-gate-desc">Removes this node from the local registry. Does not delete cloud resources.</div>
<form method="POST" action="/api/nodes/remove" onsubmit="return confirm('Are you sure you want to remove this node from the registry?');">
  <input type="hidden" name="name" value="%s">
  <button type="submit" class="btn btn-warning">Remove Node</button>
</form>
</div>
`, html.EscapeString(n.Name))

	fmt.Fprintf(w, `</div>
`)

	// Artifacts for this node
	if len(page.Artifacts) > 0 {
		fmt.Fprintf(w, `<div class="card">
<h2>Artifacts</h2>
<table>
<thead>
<tr>
  <th>Type</th>
  <th>Status</th>
  <th>Created</th>
  <th>Operator</th>
</tr>
</thead>
<tbody>
`)
		for _, a := range page.Artifacts {
			fmt.Fprintf(w, `<tr>
  <td>%s</td>
  <td>%s</td>
  <td>%s</td>
  <td>%s</td>
</tr>
`, html.EscapeString(a.Type), html.EscapeString(a.Status), html.EscapeString(a.CreatedAt), html.EscapeString(a.Operator))
		}
		fmt.Fprintf(w, `</tbody>
</table>
</div>
`)
	}

	writePageEnd(w)
}

// --- Map ---

// RenderMap writes the world map view with nodes.
func RenderMap(w io.Writer, page MapPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "map", SessionActive: true, SetupComplete: true})

	fmt.Fprintf(w, `<div class="card">
<div class="card-header">
  <h2 class="mb-0">Network Map</h2>
  <span class="text-muted text-sm">%d nodes across %d regions</span>
</div>

<div class="map-container" style="position:relative; min-height:400px;">
<div style="width:100%%; height:400px;">
%s
</div>
`, page.Summary.Total, countUniqueRegions(page.Nodes), page.MapSVG)

	// Overlay nodes on map
	for _, n := range page.Nodes {
		fmt.Fprintf(w, `<a href="/nodes/%s" class="map-node" style="left:%.1f%%; top:%.1f%%;">
  <div class="map-node-dot" style="background:%s; border-color:%s; %s"></div>
  <div class="map-node-label">%s (%s)</div>
</a>
`, html.EscapeString(n.Name), n.X, n.Y, n.Color, n.Color, n.RingStyle,
			html.EscapeString(n.Name), html.EscapeString(n.Role))
	}

	fmt.Fprintf(w, `</div></div>

<div class="map-legend">
  <div class="legend-item"><div class="legend-dot" style="background:#7dd3fc;"></div>Client (%d)</div>
  <div class="legend-item"><div class="legend-dot" style="background:#a78bfa;"></div>Relay (%d)</div>
  <div class="legend-item"><div class="legend-dot" style="background:#4ade80;"></div>Exit (%d)</div>
  <div class="legend-item"><div class="legend-dot" style="background:#94a3b8;"></div>Observer (%d)</div>
</div>
</div>
`, page.Summary.Clients, page.Summary.Relays, page.Summary.Exits, page.Summary.Observers)

	if !page.HasNodes {
		fmt.Fprintf(w, `<div class="card">
<div class="empty-state">
  <div class="empty-state-icon">🗺️</div>
  <p class="empty-state-text">No nodes to display. <a href="/nodes">Add some nodes</a> to see them on the map.</p>
</div>
</div>
`)
	}

	writePageEnd(w)
}

// --- Audit ---

// RenderAudit writes the audit log HTML.
func RenderAudit(w io.Writer, page AuditPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "audit", SessionActive: true, SetupComplete: true})

	fmt.Fprintf(w, `<div class="card">
<div class="card-header">
  <h2 class="mb-0">Audit Log</h2>
  <span class="text-muted text-sm">%d total entries</span>
</div>

<div style="margin-bottom:16px;">
  <form method="GET" action="/audit" style="display:flex; gap:8px; flex-wrap:wrap;">
    <select name="filter" class="form-select" style="width:auto;">
      <option value="">All Types</option>
      <option value="LOGIN"%s>Login</option>
      <option value="SETUP"%s>Setup</option>
      <option value="PROVIDER"%s>Provider</option>
      <option value="NODE"%s>Node</option>
      <option value="ARTIFACT"%s>Artifact</option>
      <option value="PROVISION"%s>Provision</option>
    </select>
    <button type="submit" class="btn btn-secondary btn-sm">Filter</button>
  </form>
</div>
`,
		page.TotalCount,
		selected(page.Filter, "LOGIN"),
		selected(page.Filter, "SETUP"),
		selected(page.Filter, "PROVIDER"),
		selected(page.Filter, "NODE"),
		selected(page.Filter, "ARTIFACT"),
		selected(page.Filter, "PROVISION"),
	)

	if len(page.Entries) == 0 {
		fmt.Fprintf(w, `<div class="empty-state">
  <div class="empty-state-icon">📋</div>
  <p class="empty-state-text">No audit entries yet.</p>
</div>
`)
	} else {
		for i := len(page.Entries) - 1; i >= 0; i-- {
			e := page.Entries[i]
			outcomeClass := "outcome-" + e.Outcome
			ts := e.Timestamp.UTC().Format(time.RFC3339)
			detail := html.EscapeString(e.Detail)
			if e.Error != "" {
				detail += fmt.Sprintf(` <span class="text-error">(%s)</span>`, html.EscapeString(e.Error))
			}
			fmt.Fprintf(w, `<div class="entry-row">
  <span class="entry-time">%s</span>
  <span class="entry-action">%s</span>
  <span class="entry-actor">%s</span>
  <span class="entry-detail">%s</span>
  <span class="%s">%s</span>
</div>
`, html.EscapeString(ts), html.EscapeString(e.Action), html.EscapeString(e.Actor),
				detail, outcomeClass, html.EscapeString(e.Outcome))
		}
	}

	fmt.Fprintf(w, `</div>
`)
	writePageEnd(w)
}

// --- Health ---

// RenderHealth writes the structured health check HTML.
func RenderHealth(w io.Writer, page HealthPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "health", SessionActive: true, SetupComplete: true})

	checkRow := func(label string, ok bool, detail string) {
		icon := `<span class="text-success">✓</span>`
		if !ok {
			icon = `<span class="text-error">✗</span>`
		}
		fmt.Fprintf(w, `<tr>
  <td style="width:24px;">%s</td>
  <td>%s</td>
  <td class="text-muted">%s</td>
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
<h2>Storage</h2>
<table>
`)
	checkRow("Node Registry", page.RegistryOK, fmt.Sprintf("%d nodes", page.NodeCount))
	checkRow("Audit Log", page.AuditOK, fmt.Sprintf("%d entries", page.AuditEntryCount))
	checkRow("Secure Store", page.SecureStoreOK, "Encrypted storage")
	fmt.Fprintf(w, `</table>
</div>

<div class="card">
<h2>Security</h2>
<table>
`)
	checkRow("YubiKey", page.YubiKeyOK, page.YubiKeyHint)
	providerDetail := "No token configured"
	if page.ProviderTokenOK {
		providerDetail = "Token present (" + html.EscapeString(page.ProviderHint) + ")"
	}
	checkRow("Provider Token", page.ProviderTokenOK, providerDetail)
	fmt.Fprintf(w, `</table>
</div>

<div class="card">
<h2>Subsystems</h2>
<table>
`)
	for _, sub := range page.Subsystems {
		checkRow(sub.Name, sub.OK, sub.Detail)
	}
	fmt.Fprintf(w, `</table>
<p class="text-dim text-sm mt-0" style="margin-top:12px;">
  Health checks are local-only. No network probes to external nodes.
</p>
</div>
`)

	writePageEnd(w)
}

// --- Providers ---

// RenderProvider writes the cloud provider configuration HTML.
func RenderProvider(w io.Writer, page ProviderPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "providers", SessionActive: true, SetupComplete: true})

	fmt.Fprintf(w, `<div class="card">
<div class="card-header">
  <h2 class="mb-0">Provider Accounts</h2>
  <button class="btn btn-primary btn-sm" onclick="document.getElementById('add-provider-form').style.display='block'">Add Provider</button>
</div>

<div id="add-provider-form" style="display:none; margin-bottom:20px; padding:16px; background:var(--bg-tertiary); border-radius:8px;">
  <h3>Add Provider Account</h3>
  <form method="POST" action="/api/provider/token/set">
    <div class="form-group">
      <label class="form-label">Provider Type</label>
      <select name="type" class="form-select" required>
        <option value="digitalocean" selected>DigitalOcean</option>
        <option value="aws" disabled>AWS (Coming Soon)</option>
        <option value="gcp" disabled>GCP (Coming Soon)</option>
      </select>
    </div>
    <div class="form-group">
      <label class="form-label">Account Name</label>
      <input type="text" name="name" class="form-input" placeholder="e.g., Production DO Account">
    </div>
    <div class="form-group">
      <label class="form-label">API Token</label>
      <input type="password" name="token" class="form-input" required placeholder="Enter API token">
      <p class="text-dim text-xs" style="margin-top:4px;">Token is stored in OS credential store, never in plaintext.</p>
    </div>
    <div style="display:flex; gap:8px; justify-content:flex-end;">
      <button type="button" class="btn btn-secondary btn-sm" onclick="document.getElementById('add-provider-form').style.display='none'">Cancel</button>
      <button type="submit" class="btn btn-primary btn-sm">Add & Verify</button>
    </div>
  </form>
</div>
`)

	if len(page.Providers) == 0 && !page.TokenConfigured {
		fmt.Fprintf(w, `<div class="empty-state">
  <div class="empty-state-icon">☁️</div>
  <p class="empty-state-text">No provider accounts configured. Add one to enable cloud provisioning.</p>
</div>
`)
	} else {
		fmt.Fprintf(w, `<table>
<thead>
<tr>
  <th>Name</th>
  <th>Type</th>
  <th>Status</th>
  <th>Token</th>
  <th>Last Verified</th>
  <th>Actions</th>
</tr>
</thead>
<tbody>
`)
		if page.TokenConfigured {
			status := "Connected"
			statusClass := "text-success"
			fmt.Fprintf(w, `<tr>
  <td>Default Account</td>
  <td>DigitalOcean</td>
  <td class="%s">%s</td>
  <td class="text-dim">%s</td>
  <td class="text-dim">-</td>
  <td>
    <form method="POST" action="/api/provider/token/clear" style="display:inline;">
      <button type="submit" class="btn btn-danger btn-sm" onclick="return confirm('Remove this provider account?')">Remove</button>
    </form>
  </td>
</tr>
`, statusClass, status, html.EscapeString(page.TokenHint))
		}

		for _, p := range page.Providers {
			statusClass := "text-success"
			if p.Status != "connected" {
				statusClass = "text-error"
			}
			fmt.Fprintf(w, `<tr>
  <td>%s</td>
  <td>%s</td>
  <td class="%s">%s</td>
  <td class="text-dim">%s</td>
  <td class="text-dim">%s</td>
  <td>
    <form method="POST" action="/api/providers/accounts/remove" style="display:inline;">
      <input type="hidden" name="id" value="%s">
      <button type="submit" class="btn btn-danger btn-sm" onclick="return confirm('Remove this provider account?')">Remove</button>
    </form>
  </td>
</tr>
`, html.EscapeString(p.Name), html.EscapeString(p.Type), statusClass,
				html.EscapeString(p.Status), html.EscapeString(p.TokenHint), html.EscapeString(p.LastVerified),
				html.EscapeString(p.ID))
		}

		fmt.Fprintf(w, `</tbody>
</table>
`)
	}

	fmt.Fprintf(w, `</div>

<div class="card">
<h2>API Reference</h2>
<p class="text-muted text-sm">
  <code>GET /api/provider/status</code> — Check connection status<br>
  <code>GET /api/provider/regions</code> — List available regions<br>
  <code>GET /api/provider/sizes</code> — List VM sizes<br>
  <code>GET /api/provider/images</code> — List OS images
</p>
</div>
`)

	writePageEnd(w)
}

// --- Provision ---

// RenderProvision writes the provisioning workflow page.
func RenderProvision(w io.Writer, page ProvisionPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "provision", SessionActive: true, SetupComplete: true})

	fmt.Fprintf(w, `<div class="card">
<div class="card-header">
  <h2 class="mb-0">Provision Templates</h2>
</div>

<div class="alert alert-info text-sm">
  Provisioning creates cloud resources and registers nodes automatically.
  Nodes start in <strong>not_enrolled</strong> status until enrollment is issued.
</div>
`)

	if len(page.Templates) == 0 {
		fmt.Fprintf(w, `<div class="empty-state">
  <div class="empty-state-icon">🚀</div>
  <p class="empty-state-text">No provision templates. Create one to streamline node deployment.</p>
</div>
`)
	} else {
		fmt.Fprintf(w, `<table>
<thead>
<tr>
  <th>Name</th>
  <th>Region</th>
  <th>Size</th>
  <th>Image</th>
  <th>Actions</th>
</tr>
</thead>
<tbody>
`)
		for _, t := range page.Templates {
			fmt.Fprintf(w, `<tr>
  <td>%s</td>
  <td>%s</td>
  <td>%s</td>
  <td>%s</td>
  <td>
    <button class="btn btn-primary btn-sm">Use Template</button>
  </td>
</tr>
`, html.EscapeString(t.Name), html.EscapeString(t.Region), html.EscapeString(t.Size), html.EscapeString(t.Image))
		}
		fmt.Fprintf(w, `</tbody>
</table>
`)
	}

	fmt.Fprintf(w, `</div>
`)

	writePageEnd(w)
}

// --- Login ---

// RenderLogin writes the locked/login screen HTML.
func RenderLogin(w io.Writer, page LoginPage) {
	escaped := html.EscapeString(page.Title)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<link rel="icon" href="%s">
%s
</head>
<body>
<div class="shell">
`, escaped, LogoSVGDataURL(), pageCSS)

	subtitle := "Local operator panel · Secure authentication"
	if page.SetupRequired {
		subtitle = "Local operator panel · Initial admin setup required"
	}

	fmt.Fprintf(w, `<div style="max-width:440px; margin:60px auto 0; text-align:center;">
<div class="card" style="padding:40px 32px;">
%s
<h1 style="font-size:22px; margin:16px 0 8px;">%s</h1>
<p class="text-muted text-sm" style="margin:0 0 24px;">%s</p>
`, LogoSVG, escaped, subtitle)

	if page.RateLimit {
		fmt.Fprintf(w, `<div class="alert alert-warning">
  Too many attempts — please wait before trying again.
</div>
`)
	} else if page.ErrorMsg != "" {
		fmt.Fprintf(w, `<div class="alert alert-error">%s</div>
`, html.EscapeString(page.ErrorMsg))
	} else if page.DeviceHint != "" {
		fmt.Fprintf(w, `<div class="alert alert-info">%s</div>
`, html.EscapeString(page.DeviceHint))
	}

	if page.SetupRequired {
		fmt.Fprintf(w, `<a href="/setup" class="btn btn-primary btn-block">Begin Setup</a>
`)
	} else if !page.RateLimit {
		fmt.Fprintf(w, `<form method="POST" action="/login">
  <div class="form-group" style="text-align:left;">
    <label class="form-label">Operator Name</label>
    <input type="text" id="operator" name="operator" class="form-input" required autocomplete="off" placeholder="Enter your name (e.g., admin, kousha)">
  </div>
  <button type="submit" class="btn btn-primary btn-block">Unlock Panel</button>
  <p class="text-dim text-xs" style="margin-top:12px;">Local access only · Session-based authentication</p>
</form>
`)
	}

	fmt.Fprintf(w, `</div>
<p class="text-dim text-xs" style="margin-top:24px;">
  Session expires after 15 minutes of inactivity.<br>
  Bound to 127.0.0.1 · No network exposure.
</p>
</div>
</div>
</body>
</html>
`)
}

// --- Setup ---

// RenderSetup writes the setup wizard HTML.
func RenderSetup(w io.Writer, page SetupPage) {
	escaped := html.EscapeString(page.Title)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<link rel="icon" href="%s">
%s
</head>
<body>
<div class="shell">
`, escaped, LogoSVGDataURL(), pageCSS)

	fmt.Fprintf(w, `<div style="max-width:520px; margin:40px auto 0;">
<div class="card" style="padding:32px; text-align:center;">
%s
<h1 style="font-size:22px; margin:16px 0 8px;">%s</h1>
<p class="text-muted text-sm" style="margin:0 0 24px;">
  Step %d of %d · Linear setup · No skip
</p>
`, LogoSVG, escaped, page.Step+1, page.TotalSteps)

	// Progress bar
	progress := float64(page.Step) / float64(page.TotalSteps) * 100
	fmt.Fprintf(w, `<div style="background:var(--bg-tertiary); border-radius:4px; height:4px; margin-bottom:24px;">
  <div style="background:var(--accent-blue); border-radius:4px; height:4px; width:%.0f%%;"></div>
</div>
`, progress)

	// Step content
	fmt.Fprintf(w, `<div style="text-align:left;">
<h2 style="color:var(--accent-blue); font-size:16px; margin-bottom:12px;">%s</h2>
<p class="text-muted" style="line-height:1.6;">%s</p>
</div>
`, html.EscapeString(page.StepTitle), html.EscapeString(page.StepDesc))

	// YubiKey info for step 1
	if page.Step == 1 && page.YubiKeyInfo != nil {
		if page.YubiKeyInfo.Present {
			fmt.Fprintf(w, `<div class="alert alert-success text-sm" style="text-align:left; margin:16px 0;">
  <strong>YubiKey Detected</strong><br>
  Serial: %s · Firmware: %s<br>
  Slot: %s · Algorithm: %s
</div>
`, html.EscapeString(page.YubiKeyInfo.SerialNumber),
				html.EscapeString(page.YubiKeyInfo.FirmwareVer),
				html.EscapeString(page.YubiKeyInfo.SlotName),
				html.EscapeString(page.YubiKeyInfo.KeyAlgo))
		} else {
			fmt.Fprintf(w, `<div class="alert alert-error text-sm" style="margin:16px 0;">
  <strong>YubiKey Not Detected</strong><br>
  Please insert your YubiKey and refresh the page.
</div>
`)
		}
	}

	// Status badges
	if page.PubKeyHint != "" {
		fmt.Fprintf(w, `<div class="alert alert-info text-sm" style="text-align:left; margin:16px 0;">
  Key registered: <code>%s</code>
</div>
`, html.EscapeString(page.PubKeyHint))
	}
	if page.StoreStatus != "" {
		fmt.Fprintf(w, `<div class="alert alert-info text-sm" style="text-align:left; margin:16px 0;">
  %s
</div>
`, html.EscapeString(page.StoreStatus))
	}

	// Error display
	if page.ErrorMsg != "" {
		fmt.Fprintf(w, `<div class="alert alert-error" style="margin:16px 0;">%s</div>
`, html.EscapeString(page.ErrorMsg))
	}

	// Action area
	if page.Completed {
		fmt.Fprintf(w, `<div class="alert alert-success" style="margin:16px 0;">
  <strong>Setup complete!</strong> The manager is now operational.
</div>
<a href="/" class="btn btn-primary btn-block">Go to Dashboard</a>
`)
	} else {
		buttonLabel := "Continue"
		if page.Step == 0 {
			buttonLabel = "Begin Setup"
		}
		if page.Step == 3 {
			buttonLabel = "Finalize Setup"
		}
		fmt.Fprintf(w, `<form method="POST" action="/setup" style="margin-top:24px;">
  <input type="hidden" name="step" value="%d">
  <button type="submit" class="btn btn-primary btn-block">%s</button>
</form>
`, page.Step, html.EscapeString(buttonLabel))
	}

	fmt.Fprintf(w, `</div>
<p class="text-dim text-xs" style="margin-top:24px; text-align:center;">
  Private key never touches disk · Encryption key in OS credential store<br>
  All setup actions are audited.
</p>
</div>
</div>
</body>
</html>
`)
}

// --- Add Node Wizard ---

// RenderAddNodeWizard writes the multi-step Add Node wizard HTML.
func RenderAddNodeWizard(w io.Writer, page AddNodeWizardPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "nodes", SessionActive: true, SetupComplete: true})

	// Progress indicator
	steps := []string{"Intent", "Provider", "Configure", "Preview", "Apply"}
	fmt.Fprintf(w, `<div class="card" style="margin-bottom:24px;">
<div style="display:flex; justify-content:space-between; align-items:center;">
`)
	for i, step := range steps {
		activeClass := ""
		if i == page.Step {
			activeClass = "color:var(--accent-blue); font-weight:600;"
		} else if i < page.Step {
			activeClass = "color:var(--accent-green);"
		}
		fmt.Fprintf(w, `<div style="%s">%d. %s</div>`, activeClass, i+1, step)
	}
	fmt.Fprintf(w, `</div>
</div>
`)

	// Error message
	if page.ErrorMsg != "" {
		fmt.Fprintf(w, `<div class="alert alert-error" style="margin-bottom:16px;">%s</div>
`, html.EscapeString(page.ErrorMsg))
	}

	// Step content
	switch page.Step {
	case 0:
		renderWizardStep0Intent(w, page)
	case 1:
		renderWizardStep1Provider(w, page)
	case 2:
		renderWizardStep2Configure(w, page)
	case 3:
		renderWizardStep3Preview(w, page)
	default:
		renderWizardStep0Intent(w, page)
	}

	writePageEnd(w)
}

func renderWizardStep0Intent(w io.Writer, page AddNodeWizardPage) {
	fmt.Fprintf(w, `<div class="card">
<h2>Step 1: Choose Intent</h2>
<p class="text-muted">How would you like to add this node?</p>

<form method="POST" action="/nodes/add">
<input type="hidden" name="action" value="select_intent">
<input type="hidden" name="step" value="0">

<div style="display:grid; grid-template-columns:1fr 1fr; gap:16px; margin:24px 0;">
  <label style="cursor:pointer;">
    <div class="card" style="padding:24px; text-align:center; border:2px solid transparent;"
         onclick="this.style.borderColor='var(--accent-blue)'; document.getElementById('intent-provision').checked=true; document.querySelectorAll('.intent-card').forEach(c => c !== this && (c.style.borderColor='transparent'));"
         class="intent-card">
      <div style="font-size:48px; margin-bottom:12px;">☁️</div>
      <h3 style="margin:0 0 8px;">Provision New Node</h3>
      <p class="text-muted text-sm" style="margin:0;">Create a new VM in your cloud provider. Requires provider account.</p>
      <input type="radio" name="intent" value="provision" id="intent-provision" style="margin-top:12px;">
    </div>
  </label>

  <label style="cursor:pointer;">
    <div class="card" style="padding:24px; text-align:center; border:2px solid transparent;"
         onclick="this.style.borderColor='var(--accent-blue)'; document.getElementById('intent-manual').checked=true; document.querySelectorAll('.intent-card').forEach(c => c !== this && (c.style.borderColor='transparent'));"
         class="intent-card">
      <div style="font-size:48px; margin-bottom:12px;">📝</div>
      <h3 style="margin:0 0 8px;">Register Existing Node</h3>
      <p class="text-muted text-sm" style="margin:0;">Register an existing server. You'll install MESHX manually.</p>
      <input type="radio" name="intent" value="manual" id="intent-manual" style="margin-top:12px;">
    </div>
  </label>
</div>

<div style="display:flex; gap:12px; justify-content:flex-end;">
  <a href="/nodes" class="btn btn-secondary">Cancel</a>
  <button type="submit" class="btn btn-primary">Continue</button>
</div>
</form>
</div>
`)
}

func renderWizardStep1Provider(w io.Writer, page AddNodeWizardPage) {
	intent := page.Intent
	if intent == "" {
		intent = "provision"
	}

	fmt.Fprintf(w, `<div class="card">
<h2>Step 2: Select Provider Account</h2>
`)

	if intent == "manual" {
		// For manual registration, skip provider selection
		fmt.Fprintf(w, `<p class="text-muted">Manual registration doesn't require a provider account.</p>
<form method="POST" action="/nodes/add">
<input type="hidden" name="action" value="select_provider">
<input type="hidden" name="intent" value="%s">
<input type="hidden" name="step" value="1">
<div style="display:flex; gap:12px; justify-content:flex-end; margin-top:24px;">
  <a href="/nodes/add?step=0" class="btn btn-secondary">Back</a>
  <button type="submit" class="btn btn-primary">Continue</button>
</div>
</form>
`, html.EscapeString(intent))
	} else {
		// Show provider account selection
		if len(page.Accounts) == 0 {
			fmt.Fprintf(w, `<div class="alert alert-warning">
  No provider accounts configured. <a href="/providers">Configure a provider</a> first.
</div>
<div style="display:flex; gap:12px; justify-content:flex-end; margin-top:24px;">
  <a href="/nodes/add?step=0" class="btn btn-secondary">Back</a>
  <a href="/providers" class="btn btn-primary">Configure Provider</a>
</div>
`)
		} else {
			fmt.Fprintf(w, `<p class="text-muted">Select the provider account to use for provisioning.</p>
<form method="POST" action="/nodes/add">
<input type="hidden" name="action" value="select_provider">
<input type="hidden" name="intent" value="%s">
<input type="hidden" name="step" value="1">

<div class="form-group" style="margin:24px 0;">
  <label class="form-label">Provider Account</label>
  <select name="account_id" class="form-select" required>
`, html.EscapeString(intent))

			for _, acc := range page.Accounts {
				sel := ""
				if acc.ID == page.SelectedAccountID {
					sel = " selected"
				}
				fmt.Fprintf(w, `    <option value="%s"%s>%s (%s) - %s</option>
`, html.EscapeString(acc.ID), sel, html.EscapeString(acc.Name), html.EscapeString(acc.Type), html.EscapeString(acc.TokenHint))
			}

			fmt.Fprintf(w, `  </select>
</div>

<div style="display:flex; gap:12px; justify-content:flex-end;">
  <a href="/nodes/add?step=0" class="btn btn-secondary">Back</a>
  <button type="submit" class="btn btn-primary">Continue</button>
</div>
</form>
`)
		}
	}

	fmt.Fprintf(w, `</div>
`)
}

func renderWizardStep2Configure(w io.Writer, page AddNodeWizardPage) {
	intent := page.Intent
	if intent == "" {
		intent = "provision"
	}

	fmt.Fprintf(w, `<div class="card">
<h2>Step 3: Configure Node</h2>
`)

	if intent == "provision" {
		renderProvisionConfigForm(w, page)
	} else {
		renderManualConfigForm(w, page)
	}

	fmt.Fprintf(w, `</div>
`)
}

func renderProvisionConfigForm(w io.Writer, page AddNodeWizardPage) {
	fmt.Fprintf(w, `<p class="text-muted">Configure the node to be provisioned in your cloud provider.</p>

<form method="POST" action="/nodes/add" id="provisionForm">
<input type="hidden" name="action" value="configure_node">
<input type="hidden" name="intent" value="provision">
<input type="hidden" name="account_id" value="%s">
<input type="hidden" name="step" value="2">

<div style="display:grid; grid-template-columns:1fr 1fr; gap:16px; margin:24px 0;">
  <div class="form-group">
    <label class="form-label">Role *</label>
    <select name="role" id="roleSelect" class="form-select" required onchange="updateNodeName()">
      <option value="">Select role...</option>
      <option value="relay"%s>Relay</option>
      <option value="exit"%s>Exit</option>
      <option value="client"%s>Client</option>
      <option value="observer"%s>Observer</option>
    </select>
  </div>

  <div class="form-group">
    <label class="form-label">Node Name</label>
    <input type="text" name="node_name" id="nodeNameInput" class="form-input" required placeholder="Auto-generated" value="%s" readonly style="background:#1a1f2e; color:#64748b;">
    <small class="text-muted">Auto-generated from role + region + ID</small>
  </div>
`, html.EscapeString(page.SelectedAccountID),
		selected(page.NodeRole, "relay"),
		selected(page.NodeRole, "exit"),
		selected(page.NodeRole, "client"),
		selected(page.NodeRole, "observer"),
		html.EscapeString(page.NodeName))

	// Show capabilities if available
	if page.Capabilities != nil && page.Capabilities.Error == "" {
		// Regions
		fmt.Fprintf(w, `  <div class="form-group">
    <label class="form-label">Region *</label>
    <select name="region" id="regionSelect" class="form-select" required onchange="updateNodeName()">
      <option value="">Select region...</option>
`)
		for _, r := range page.Capabilities.Regions {
			if r.Available {
				sel := ""
				if r.Slug == page.SelectedRegion {
					sel = " selected"
				}
				fmt.Fprintf(w, `      <option value="%s"%s>%s (%s)</option>
`, html.EscapeString(r.Slug), sel, html.EscapeString(r.Name), html.EscapeString(r.Slug))
			}
		}
		fmt.Fprintf(w, `    </select>
  </div>

  <div class="form-group">
    <label class="form-label">Size *</label>
    <select name="size" class="form-select" required>
      <option value="">Select size...</option>
`)
		for _, s := range page.Capabilities.Sizes {
			if s.Available {
				sel := ""
				if s.Slug == page.SelectedSize {
					sel = " selected"
				}
				fmt.Fprintf(w, `      <option value="%s"%s>%s - %d vCPU, %.0fGB RAM, %dGB disk ($%.2f/mo)</option>
`, html.EscapeString(s.Slug), sel, html.EscapeString(s.Slug), s.VCPUs, s.MemoryGB, s.DiskGB, s.CostMonthly)
			}
		}
		fmt.Fprintf(w, `    </select>
  </div>

  <div class="form-group" style="grid-column:span 2;">
    <label class="form-label">Image *</label>
    <select name="image" class="form-select" required>
      <option value="">Select OS image...</option>
`)
		for _, img := range page.Capabilities.Images {
			sel := ""
			if fmt.Sprintf("%d", img.ID) == page.SelectedImage {
				sel = " selected"
			}
			fmt.Fprintf(w, `      <option value="%d"%s>%s - %s</option>
`, img.ID, sel, html.EscapeString(img.Distribution), html.EscapeString(img.Name))
		}
		fmt.Fprintf(w, `    </select>
  </div>
`)
	} else {
		// Capabilities not available
		errMsg := "Loading capabilities..."
		if page.Capabilities != nil && page.Capabilities.Error != "" {
			errMsg = page.Capabilities.Error
		}
		fmt.Fprintf(w, `  <div class="form-group" style="grid-column:span 2;">
    <div class="alert alert-warning">%s <a href="/api/providers/capabilities/refresh?account_id=%s" onclick="location.reload(); return false;">Refresh</a></div>
  </div>
`, html.EscapeString(errMsg), html.EscapeString(page.SelectedAccountID))
	}

	fmt.Fprintf(w, `</div>

<div style="display:flex; gap:12px; justify-content:flex-end;">
  <a href="/nodes/add?step=1&intent=provision" class="btn btn-secondary">Back</a>
  <button type="submit" class="btn btn-primary">Preview</button>
</div>
</form>

<script>
// Generate random 4-character ID
function generateId() {
  return Math.random().toString(36).substring(2, 6);
}

// Store the ID so it doesn't change on every update
var nodeId = generateId();

function updateNodeName() {
  var role = document.getElementById('roleSelect').value;
  var region = document.getElementById('regionSelect').value;
  var nameInput = document.getElementById('nodeNameInput');

  if (role && region) {
    nameInput.value = 'meshx-' + role + '-' + region.toLowerCase() + '-' + nodeId;
  } else if (role) {
    nameInput.value = 'meshx-' + role + '-' + nodeId;
  } else {
    nameInput.value = '';
  }
}

// Initialize on page load if values are already selected
document.addEventListener('DOMContentLoaded', function() {
  updateNodeName();
});
</script>
`)
}

func renderManualConfigForm(w io.Writer, page AddNodeWizardPage) {
	fmt.Fprintf(w, `<p class="text-muted">Register an existing server in the node registry.</p>

<form method="POST" action="/nodes/add">
<input type="hidden" name="action" value="apply_manual">
<input type="hidden" name="intent" value="manual">
<input type="hidden" name="step" value="2">

<div style="display:grid; grid-template-columns:1fr 1fr; gap:16px; margin:24px 0;">
  <div class="form-group">
    <label class="form-label">Node Name *</label>
    <input type="text" name="node_name" class="form-input" required placeholder="e.g., relay-us-east-01" value="%s">
  </div>

  <div class="form-group">
    <label class="form-label">Role *</label>
    <select name="role" class="form-select" required>
      <option value="">Select role...</option>
      <option value="relay"%s>Relay</option>
      <option value="exit"%s>Exit</option>
      <option value="client"%s>Client</option>
      <option value="observer"%s>Observer</option>
    </select>
  </div>

  <div class="form-group">
    <label class="form-label">Platform *</label>
    <select name="platform" class="form-select" required>
      <option value="linux"%s>Linux</option>
      <option value="darwin"%s>macOS</option>
      <option value="windows"%s>Windows</option>
    </select>
  </div>

  <div class="form-group">
    <label class="form-label">Region</label>
    <input type="text" name="region" class="form-input" placeholder="e.g., NYC1, SFO3, FRA1" value="%s">
  </div>
</div>

<div style="display:flex; gap:12px; justify-content:flex-end;">
  <a href="/nodes/add?step=1&intent=manual" class="btn btn-secondary">Back</a>
  <button type="submit" class="btn btn-primary">Register Node</button>
</div>
</form>
`, html.EscapeString(page.NodeName),
		selected(page.NodeRole, "relay"),
		selected(page.NodeRole, "exit"),
		selected(page.NodeRole, "client"),
		selected(page.NodeRole, "observer"),
		selected(page.Platform, "linux"),
		selected(page.Platform, "darwin"),
		selected(page.Platform, "windows"),
		html.EscapeString(page.SelectedRegion))
}

func renderWizardStep3Preview(w io.Writer, page AddNodeWizardPage) {
	fmt.Fprintf(w, `<div class="card">
<h2>Step 4: Review &amp; Apply</h2>
<p class="text-muted">Review the configuration before creating the node.</p>

<div class="card" style="background:var(--bg-tertiary); margin:24px 0;">
<h3>Node Configuration</h3>
<table>
  <tr><td class="text-muted" style="width:150px;">Name</td><td><strong>%s</strong></td></tr>
  <tr><td class="text-muted">Role</td><td><span class="badge badge-%s">%s</span></td></tr>
  <tr><td class="text-muted">Region</td><td>%s</td></tr>
  <tr><td class="text-muted">Size</td><td>%s</td></tr>
  <tr><td class="text-muted">Image</td><td>%s</td></tr>
  <tr><td class="text-muted">Provider</td><td>%s</td></tr>
</table>
</div>

<div class="alert alert-warning" style="margin-bottom:24px;">
  <strong>This action will create a billable resource in your cloud provider.</strong><br>
  The node is registered with <code>not_enrolled</code> status. Issue enrollment to activate it.
</div>

<form method="POST" action="/nodes/add">
<input type="hidden" name="action" value="apply_provision">
<input type="hidden" name="intent" value="provision">
<input type="hidden" name="account_id" value="%s">
<input type="hidden" name="node_name" value="%s">
<input type="hidden" name="role" value="%s">
<input type="hidden" name="region" value="%s">
<input type="hidden" name="size" value="%s">
<input type="hidden" name="image" value="%s">
<input type="hidden" name="step" value="3">

<div class="action-gate">
<div class="action-gate-title">Confirm Creation</div>
<div class="action-gate-desc">Enter your name for the audit log and click Create to provision this node.</div>

<div style="max-width:400px;">
  <div class="form-group">
    <label class="form-label">Operator Name *</label>
    <input type="text" name="operator" class="form-input" required placeholder="Your name">
  </div>
</div>

<div style="display:flex; gap:12px; justify-content:flex-end; margin-top:24px;">
  <a href="/nodes/add?step=2&intent=provision&account_id=%s&node_name=%s&role=%s&region=%s&size=%s&image=%s" class="btn btn-secondary">Back</a>
  <button type="submit" class="btn btn-primary">Create Node</button>
</div>
</div>
</form>
</div>
`,
		html.EscapeString(page.NodeName),
		html.EscapeString(page.NodeRole),
		html.EscapeString(page.NodeRole),
		html.EscapeString(page.SelectedRegion),
		html.EscapeString(page.SelectedSize),
		html.EscapeString(page.SelectedImage),
		html.EscapeString(page.SelectedAccountID),
		html.EscapeString(page.SelectedAccountID),
		html.EscapeString(page.NodeName),
		html.EscapeString(page.NodeRole),
		html.EscapeString(page.SelectedRegion),
		html.EscapeString(page.SelectedSize),
		html.EscapeString(page.SelectedImage),
		html.EscapeString(page.SelectedAccountID),
		html.EscapeString(page.NodeName),
		html.EscapeString(page.NodeRole),
		html.EscapeString(page.SelectedRegion),
		html.EscapeString(page.SelectedSize),
		html.EscapeString(page.SelectedImage))
}

// RenderProvisionSuccess writes the provisioning success page HTML.
func RenderProvisionSuccess(w io.Writer, page ProvisionSuccessPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "nodes", SessionActive: true, SetupComplete: true})

	fmt.Fprintf(w, `<div class="card">
<div style="text-align:center; padding:24px 0;">
  <div style="font-size:64px; margin-bottom:16px;">✓</div>
  <h2 style="color:var(--accent-green); margin:0 0 8px;">Node Provisioned Successfully</h2>
  <p class="text-muted">The node has been created and is waiting for activation.</p>
</div>

<div class="card" style="background:var(--bg-tertiary); margin:24px 0;">
<h3>Node Details</h3>
<table>
  <tr><td class="text-muted" style="width:150px;">Name</td><td><strong>%s</strong></td></tr>
  <tr><td class="text-muted">Role</td><td><span class="badge badge-%s">%s</span></td></tr>
  <tr><td class="text-muted">Region</td><td>%s</td></tr>
  <tr><td class="text-muted">Droplet ID</td><td><code>%d</code></td></tr>
  <tr><td class="text-muted">IP Address</td><td><code>%s</code></td></tr>
  <tr><td class="text-muted">Status</td><td><span class="status-not_enrolled">not_enrolled</span></td></tr>
</table>
</div>

<div class="alert alert-info">
<h3 style="margin:0 0 12px;">Next Steps</h3>
<ol style="margin:0; padding-left:20px;">
`,
		html.EscapeString(page.NodeName),
		html.EscapeString(page.Role),
		html.EscapeString(page.Role),
		html.EscapeString(page.Region),
		page.DropletID,
		html.EscapeString(page.IPAddress))

	for _, step := range page.NextSteps {
		fmt.Fprintf(w, `  <li>%s</li>
`, html.EscapeString(step))
	}

	fmt.Fprintf(w, `</ol>
</div>

<div style="display:flex; gap:12px; justify-content:center; margin-top:24px;">
  <a href="/nodes/%s" class="btn btn-primary">View Node Details</a>
  <a href="/nodes" class="btn btn-secondary">Back to Nodes</a>
</div>
</div>
`, html.EscapeString(page.NodeName))

	writePageEnd(w)
}

// RenderDropletsPage renders the droplets management page.
func RenderDropletsPage(w io.Writer, page DropletsPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "droplets", SessionActive: true, SetupComplete: true})

	if page.ErrorMsg != "" {
		fmt.Fprintf(w, `<div class="alert alert-danger">%s</div>`, html.EscapeString(page.ErrorMsg))
	}

	fmt.Fprintf(w, `<div class="card">
<div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:24px;">
  <div>
    <h2 style="margin:0;">Cloud Servers</h2>
    <p class="text-muted" style="margin:4px 0 0;">Manage meshx-managed servers across cloud providers</p>
  </div>
  <div style="display:flex; gap:12px;">
    <a href="/nodes/add?intent=provision" class="btn btn-primary">+ Create Server</a>
    <form method="post" action="/api/droplets/sync" style="display:inline;">
      <input type="hidden" name="account_id" value="%s">
      <button type="submit" class="btn btn-success">⬇ Sync to Registry</button>
    </form>
    <form method="post" action="/api/providers/capabilities/refresh" style="display:inline;">
      <input type="hidden" name="account_id" value="%s">
      <button type="submit" class="btn btn-secondary">↻ Refresh</button>
    </form>
  </div>
</div>
`, html.EscapeString(page.AccountID), html.EscapeString(page.AccountID))

	if len(page.Droplets) == 0 {
		fmt.Fprintf(w, `<div class="empty-state">
  <div class="empty-icon">☁️</div>
  <h3>No Servers Found</h3>
  <p class="text-muted">No meshx-managed servers found in this account.</p>
  <a href="/nodes/add?intent=provision" class="btn btn-primary">Create Your First Server</a>
</div>`)
	} else {
		fmt.Fprintf(w, `<table class="table">
<thead>
  <tr>
    <th>ID</th>
    <th>Name</th>
    <th>Status</th>
    <th>Region</th>
    <th>Size</th>
    <th>IP Address</th>
    <th>Actions</th>
  </tr>
</thead>
<tbody>
`)
		for _, d := range page.Droplets {
			ipAddress := ""
			for _, n := range d.NetworksV4 {
				if n.Type == "public" {
					ipAddress = n.IPAddress
					break
				}
			}

			statusClass := "badge-info"
			switch d.Status {
			case "active":
				statusClass = "badge-success"
			case "off", "archive":
				statusClass = "badge-secondary"
			case "new":
				statusClass = "badge-warning"
			}

			fmt.Fprintf(w, `  <tr>
    <td><code>%d</code></td>
    <td><strong>%s</strong></td>
    <td><span class="badge %s">%s</span></td>
    <td>%s</td>
    <td><code>%s</code></td>
    <td><code>%s</code></td>
    <td>
      <button type="button" class="btn btn-sm btn-danger" onclick="showDeleteModal(%d, '%s')">Delete</button>
    </td>
  </tr>
`,
				d.ID,
				html.EscapeString(d.Name),
				statusClass,
				html.EscapeString(d.Status),
				html.EscapeString(d.Region),
				html.EscapeString(d.SizeSlug),
				html.EscapeString(ipAddress),
				d.ID,
				html.EscapeString(d.Name))
		}

		fmt.Fprintf(w, `</tbody>
</table>`)
	}

	fmt.Fprintf(w, `</div>

<!-- Delete Modal -->
<div id="deleteModal" class="modal" style="display:none;">
  <div class="modal-content card">
    <h3>Delete Server</h3>
    <p>Are you sure you want to delete server <strong id="deleteDropletName"></strong>?</p>
    <p class="text-muted">This action cannot be undone. The server will be permanently destroyed.</p>

    <form id="deleteForm" method="post" action="/api/droplets/delete">
      <input type="hidden" name="droplet_id" id="deleteDropletId">
      <input type="hidden" name="account_id" value="%s">

      <div class="form-group">
        <label>Your Name (for audit log):</label>
        <input type="text" name="operator" required placeholder="Enter your name">
      </div>

      <div style="display:flex; gap:12px; justify-content:flex-end; margin-top:24px;">
        <button type="button" class="btn btn-secondary" onclick="hideDeleteModal()">Cancel</button>
        <button type="submit" class="btn btn-danger">Delete Server</button>
      </div>
    </form>
  </div>
</div>

<style>
.modal {
  position: fixed;
  top: 0;
  left: 0;
  width: 100%%;
  height: 100%%;
  background: rgba(0,0,0,0.8);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 1000;
}
.modal-content {
  max-width: 500px;
  width: 90%%;
}
</style>

<script>
function showDeleteModal(dropletId, dropletName) {
  document.getElementById('deleteDropletId').value = dropletId;
  document.getElementById('deleteDropletName').textContent = dropletName + ' (ID: ' + dropletId + ')';
  document.getElementById('deleteModal').style.display = 'flex';
}

function hideDeleteModal() {
  document.getElementById('deleteModal').style.display = 'none';
}

// Close modal when clicking outside
document.getElementById('deleteModal').addEventListener('click', function(e) {
  if (e.target === this) {
    hideDeleteModal();
  }
});
</script>
`, html.EscapeString(page.AccountID))

	writePageEnd(w)
}

// --- Helpers ---

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}

func selected(current, value string) string {
	if strings.EqualFold(current, value) {
		return " selected"
	}
	return ""
}

func countUniqueRegions(nodes []MapNode) int {
	regions := make(map[string]bool)
	for _, n := range nodes {
		if n.Region != "" {
			regions[n.Region] = true
		}
	}
	return len(regions)
}

// RenderMessage renders a success or error message page.
func RenderMessage(w io.Writer, page MessagePage) {
	writePageStart(w, page.Title)

	iconStyle := "color: var(--accent-green);"
	icon := "&#x2714;" // checkmark
	cardStyle := "border: 2px solid var(--accent-green);"
	if page.IsError {
		iconStyle = "color: var(--accent-red);"
		icon = "&#x2718;" // X mark
		cardStyle = "border: 2px solid var(--accent-red);"
	}

	fmt.Fprintf(w, `<div style="max-width:500px; margin:80px auto 0; text-align:center;">
<div class="card" style="padding:40px 32px; %s">
<div style="font-size:64px; margin-bottom:16px; %s">%s</div>
<h1 style="font-size:20px; color:#f1f5f9; margin:0 0 16px;">%s</h1>
<p style="color:#94a3b8; font-size:14px; margin:0 0 24px;">%s</p>
`,
		cardStyle,
		iconStyle,
		icon,
		html.EscapeString(page.Title),
		html.EscapeString(page.Message),
	)

	if page.BackLink != "" {
		fmt.Fprintf(w, `<a href="%s" class="btn btn-primary">Continue</a>
`, html.EscapeString(page.BackLink))
	}

	fmt.Fprintf(w, `</div>
</div>
`)

	writePageEnd(w)
}

// RenderYubiKeyTest writes the YubiKey test page.
func RenderYubiKeyTest(w io.Writer, page YubiKeyTestPage) {
	writeHeader(w, page.Title, NavState{CurrentPage: "", SessionActive: true, SetupComplete: true})

	fmt.Fprintf(w, `<div class="card">
<div class="card-header">
  <h2 class="mb-0">YubiKey Diagnostics</h2>
  <a href="/" class="btn btn-secondary btn-sm">Back to Dashboard</a>
</div>
`)

	// Detection status
	if page.Detected {
		fmt.Fprintf(w, `<div class="alert alert-success" style="margin-bottom:16px;">
  <strong>YubiKey Detected</strong>
</div>

<div style="display:grid; grid-template-columns:repeat(auto-fit, minmax(200px, 1fr)); gap:16px; margin-bottom:24px;">
  <div>
    <div class="text-dim text-xs">SERIAL NUMBER</div>
    <div>%s</div>
  </div>
  <div>
    <div class="text-dim text-xs">FIRMWARE</div>
    <div>%s</div>
  </div>
  <div>
    <div class="text-dim text-xs">SLOT</div>
    <div>%s</div>
  </div>
  <div>
    <div class="text-dim text-xs">KEY ALGORITHM</div>
    <div>%s</div>
  </div>
</div>
`,
			html.EscapeString(page.SerialNumber),
			html.EscapeString(page.FirmwareVer),
			html.EscapeString(page.SlotName),
			html.EscapeString(page.KeyAlgo))
	} else {
		fmt.Fprintf(w, `<div class="alert alert-error" style="margin-bottom:16px;">
  <strong>YubiKey Not Detected</strong><br>
  Please insert your YubiKey and refresh this page.
</div>
`)
	}

	if page.ErrorMsg != "" {
		fmt.Fprintf(w, `<div class="alert alert-warning" style="margin-bottom:16px;">
  %s
</div>
`, html.EscapeString(page.ErrorMsg))
	}

	// Touch test section
	if page.Detected {
		fmt.Fprintf(w, `<div style="border-top:1px solid var(--border-color); padding-top:20px; margin-top:20px;">
<h3>Touch Test</h3>
<p class="text-muted text-sm">Test your YubiKey's touch response. Click the button below, then touch your YubiKey when it blinks.</p>

<form method="POST" action="/yubikey/test">
  <input type="hidden" name="action" value="touch_test">
  <div class="form-group" style="margin-bottom:12px;">
    <label class="form-label">YubiKey PIN</label>
    <input type="password" name="pin" class="form-input" placeholder="Enter your YubiKey PIN" style="max-width:200px;">
  </div>
  <button type="submit" class="btn btn-primary">Test YubiKey Touch</button>
  <p class="text-dim text-xs" style="margin-top:8px;">Touch your YubiKey when it blinks after clicking the button.</p>
</form>
`)

		if page.TouchTested {
			if page.TestResult == "success" {
				fmt.Fprintf(w, `<div class="alert alert-success" style="margin-top:16px;">
  <strong>Touch Test Passed!</strong><br>
  Your YubiKey responded correctly to the touch request.
</div>
`)
			} else if page.TestResult == "failed" {
				fmt.Fprintf(w, `<div class="alert alert-error" style="margin-top:16px;">
  <strong>Touch Test Failed</strong><br>
  %s
</div>
`, html.EscapeString(page.ErrorMsg))
			}
		}

		fmt.Fprintf(w, `</div>
`)
	}

	fmt.Fprintf(w, `</div>
`)

	writePageEnd(w)
}
