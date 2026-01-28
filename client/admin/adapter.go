package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/iRavenIO/MESHX/client/cert"
	"github.com/iRavenIO/MESHX/client/runtime"
)

// ReadOnlyAdapter provides the admin panel's SOLE access to system state.
//
// CRITICAL DESIGN GUARANTEES:
//   1. NO mutation methods exist on this type.
//   2. All methods return SNAPSHOTS (value copies, not references to live state).
//   3. No goroutines are spawned by this adapter.
//   4. No network activity is initiated.
//   5. Admin panel failure cannot affect runtime (adapter holds no locks on runtime).
//
// The adapter captures a point-in-time snapshot and returns it.
// The snapshot is disconnected from live state — changes after capture are invisible.
//
// Compile-time enforcement:
//   This type exposes ONLY snapshot-returning methods.
//   There are no Write, Set, Send, Trigger, or Close methods.
type ReadOnlyAdapter struct {
	rt       *runtime.ClientRuntime // READ ONLY — never written through
	certRef  *cert.MembershipCertificate // READ ONLY — display only
	profile  *runtime.BehaviorProfile    // READ ONLY — display only
	auditLog []AuditEntry                // Append-only (copies on read)
}

// NewReadOnlyAdapter creates an adapter backed by live system references.
// The adapter NEVER writes to any of these references.
//
// Parameters are stored as read-only pointers. The adapter reads current state
// to produce snapshots but never modifies the objects.
func NewReadOnlyAdapter(
	rt *runtime.ClientRuntime,
	c *cert.MembershipCertificate,
	p *runtime.BehaviorProfile,
) *ReadOnlyAdapter {
	return &ReadOnlyAdapter{
		rt:       rt,
		certRef:  c,
		profile:  p,
		auditLog: make([]AuditEntry, 0),
	}
}

// AddAuditEntry appends an audit record (append-only, no deletion).
// This is the ONLY "write" on the adapter — it writes to the audit log only,
// which is local to the admin panel and does NOT affect runtime.
func (a *ReadOnlyAdapter) AddAuditEntry(category, message string) {
	a.auditLog = append(a.auditLog, AuditEntry{
		Timestamp: time.Now(),
		Category:  category,
		Message:   message,
	})
}

// TakeSnapshot captures current system state as an immutable snapshot.
// This is a PURE READ operation. No state is modified.
func (a *ReadOnlyAdapter) TakeSnapshot() SystemSnapshot {
	return SystemSnapshot{
		TakenAt:     time.Now(),
		Certificate: a.takeCertSnapshot(),
		Runtime:     a.takeRuntimeSnapshot(),
		Metrics:     a.takeMetricsSnapshot(),
		AuditLog:    a.takeAuditLogSnapshot(),
		Profile:     a.takeProfileSnapshot(),
		Health:      a.takeHealthSnapshot(),
	}
}

// --- Snapshot capture methods (all read-only) ---

func (a *ReadOnlyAdapter) takeCertSnapshot() CertSnapshot {
	if a.certRef == nil {
		return CertSnapshot{Available: false}
	}

	status := cert.CheckCertificateStatus(a.certRef)

	return CertSnapshot{
		NodeID:         a.certRef.NodeID,
		Role:           a.certRef.Role,
		Platform:       a.certRef.Platform,
		NotBefore:      a.certRef.NotBefore,
		NotAfter:       a.certRef.NotAfter,
		Status:         certStatusString(status),
		SigFingerprint: sigFingerprint(a.certRef.AdminSig),
		Available:      true,
	}
}

func (a *ReadOnlyAdapter) takeRuntimeSnapshot() RuntimeSnapshot {
	if a.rt == nil {
		return RuntimeSnapshot{State: "UNAVAILABLE"}
	}

	state := a.rt.State()
	events := a.rt.Events()

	snap := RuntimeSnapshot{
		State:          state.String(),
		ActiveSessions: a.rt.ActiveSessionCount(),
		EventCount:     len(events),
	}

	if len(events) > 0 {
		last := events[len(events)-1]
		snap.LastEventMessage = last.Message
		snap.LastEventTime = last.Timestamp
	}

	return snap
}

func (a *ReadOnlyAdapter) takeMetricsSnapshot() MetricsSnapshot {
	snap := MetricsSnapshot{
		SnapshotTime: time.Now(),
	}

	if a.rt != nil {
		snap.ActivePeerCount = a.rt.ActiveSessionCount()
	}

	// Aggregate labels only — no values that reveal per-peer state.
	snap.Labels = []string{
		"active_sessions",
		"gossip_inflight",
		"runtime_state",
	}

	return snap
}

func (a *ReadOnlyAdapter) takeAuditLogSnapshot() AuditLogSnapshot {
	// Return a copy — caller cannot modify our internal log.
	entries := make([]AuditEntry, len(a.auditLog))
	copy(entries, a.auditLog)

	return AuditLogSnapshot{
		Entries: entries,
		Total:   len(entries),
	}
}

func (a *ReadOnlyAdapter) takeProfileSnapshot() ProfileSnapshot {
	if a.profile == nil {
		return ProfileSnapshot{Available: false}
	}

	profileType := "NORMAL"
	// Crisis profiles would have specific markers in Phase 8.
	// Client runtime never autonomously determines profile type.

	return ProfileSnapshot{
		ProfileID:   a.profile.ProfileID,
		Version:     a.profile.Version,
		Description: a.profile.Description,
		Type:        profileType,
		Gossip: GossipParamDisplay{
			Fanout:         a.profile.Gossip.Fanout,
			IntervalMS:     a.profile.Gossip.IntervalMS,
			MaxMessageSize: a.profile.Gossip.MaxMessageSize,
		},
		Session: SessionParamDisplay{
			MaxSessions:     a.profile.Session.MaxSessions,
			CheckIntervalMS: a.profile.Session.CheckIntervalMS,
		},
		Recovery: RecoveryParamDisplay{
			MinPeers:      a.profile.Recovery.MinPeers,
			MaxAttempts:   a.profile.Recovery.MaxAttempts,
			BackoffBaseMS: a.profile.Recovery.BackoffBaseMS,
		},
		IssuedAt:  a.profile.IssuedAt,
		ExpiresAt: a.profile.ExpiresAt,
		Available: true,
	}
}

func (a *ReadOnlyAdapter) takeHealthSnapshot() HealthSnapshot {
	snap := HealthSnapshot{
		SessionStatus:      "NONE",
		RecoveryStatus:     "IDLE",
		CertificateStatus:  "UNAVAILABLE",
		MetricsServerStatus: "RUNNING", // Admin panel's own HTTP server
		OverallHealth:      "HEALTHY",
	}

	if a.certRef != nil {
		status := cert.CheckCertificateStatus(a.certRef)
		snap.CertificateStatus = certStatusString(status)

		if status == cert.CertExpired {
			snap.OverallHealth = "CRITICAL"
		} else if status == cert.CertExpiringSoon {
			snap.OverallHealth = "DEGRADED"
		}
	}

	if a.rt != nil {
		state := a.rt.State()
		switch state {
		case runtime.StateConnected:
			snap.SessionStatus = "ACTIVE"
		case runtime.StateDegraded:
			snap.SessionStatus = "TERMINATED"
			snap.RecoveryStatus = "EXHAUSTED"
			snap.OverallHealth = "CRITICAL"
		case runtime.StateConnecting:
			snap.SessionStatus = "NONE"
			snap.RecoveryStatus = "IN_PROGRESS"
			snap.OverallHealth = "DEGRADED"
		case runtime.StateHalted:
			snap.SessionStatus = "NONE"
			snap.OverallHealth = "CRITICAL"
		}
	}

	return snap
}

// --- Helper functions ---

func certStatusString(status cert.CertificateStatus) string {
	switch status {
	case cert.CertValid:
		return "VALID"
	case cert.CertExpired:
		return "EXPIRED"
	case cert.CertExpiringSoon:
		return "EXPIRING_SOON"
	case cert.CertNotYetValid:
		return "NOT_YET_VALID"
	default:
		return "UNKNOWN"
	}
}

func sigFingerprint(sig []byte) string {
	if len(sig) == 0 {
		return ""
	}
	h := sha256.Sum256(sig)
	return hex.EncodeToString(h[:])[:16] // First 16 hex chars
}
