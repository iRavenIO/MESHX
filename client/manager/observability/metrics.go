// Package observability provides Prometheus-compatible metrics and health
// reporting for the MESHX-Manager operator panel.
//
// Design:
//   - All metrics are read-only snapshots. No writes to external systems.
//   - Metrics expose operator-relevant counters: total actions, denied
//     actions, YubiKey touches, activation counts, audit log size.
//   - Text exposition format (Prometheus /metrics compatible).
//   - No external dependencies — metrics are computed from in-memory state.
package observability

import (
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/audit"
	"github.com/iRavenIO/MESHX/client/manager/store"
)

// Counters tracks operational metrics for the manager.
type Counters struct {
	// Action counters (atomic for concurrent access).
	TotalActions    atomic.Int64
	DeniedActions   atomic.Int64
	SuccessActions  atomic.Int64
	ErrorActions    atomic.Int64

	// YubiKey counters.
	YubiKeyTouches  atomic.Int64
	YubiKeyFailures atomic.Int64

	// Activation counters.
	ActivationAttempts atomic.Int64
	ActivationSuccess  atomic.Int64

	// Server start time.
	StartedAt time.Time
}

// NewCounters creates a Counters with the start time set to now.
func NewCounters() *Counters {
	return &Counters{
		StartedAt: time.Now().UTC(),
	}
}

// Snapshot represents a point-in-time view of all metrics.
type Snapshot struct {
	UptimeSeconds     float64
	TotalActions      int64
	DeniedActions     int64
	SuccessActions    int64
	ErrorActions      int64
	YubiKeyTouches    int64
	YubiKeyFailures   int64
	ActivationAttempts int64
	ActivationSuccess  int64
	NodeCount         int
	AuditEntryCount   int
	StartedAt         string
}

// CollectSnapshot gathers current metrics from counters, registry, and audit logger.
func CollectSnapshot(counters *Counters, registry *store.Registry, logger *audit.Logger) Snapshot {
	now := time.Now().UTC()
	return Snapshot{
		UptimeSeconds:      now.Sub(counters.StartedAt).Seconds(),
		TotalActions:       counters.TotalActions.Load(),
		DeniedActions:      counters.DeniedActions.Load(),
		SuccessActions:     counters.SuccessActions.Load(),
		ErrorActions:       counters.ErrorActions.Load(),
		YubiKeyTouches:     counters.YubiKeyTouches.Load(),
		YubiKeyFailures:    counters.YubiKeyFailures.Load(),
		ActivationAttempts: counters.ActivationAttempts.Load(),
		ActivationSuccess:  counters.ActivationSuccess.Load(),
		NodeCount:          registry.NodeCount(),
		AuditEntryCount:    logger.EntryCount(),
		StartedAt:          counters.StartedAt.Format(time.RFC3339),
	}
}

// WritePrometheus writes the snapshot in Prometheus text exposition format.
func WritePrometheus(w io.Writer, snap Snapshot) {
	fmt.Fprintf(w, "# HELP meshx_manager_uptime_seconds Time since meshx-manager started.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_uptime_seconds gauge\n")
	fmt.Fprintf(w, "meshx_manager_uptime_seconds %.2f\n\n", snap.UptimeSeconds)

	fmt.Fprintf(w, "# HELP meshx_manager_actions_total Total number of operator actions attempted.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_actions_total counter\n")
	fmt.Fprintf(w, "meshx_manager_actions_total %d\n\n", snap.TotalActions)

	fmt.Fprintf(w, "# HELP meshx_manager_actions_denied_total Actions denied by confirmation gates.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_actions_denied_total counter\n")
	fmt.Fprintf(w, "meshx_manager_actions_denied_total %d\n\n", snap.DeniedActions)

	fmt.Fprintf(w, "# HELP meshx_manager_actions_success_total Actions completed successfully.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_actions_success_total counter\n")
	fmt.Fprintf(w, "meshx_manager_actions_success_total %d\n\n", snap.SuccessActions)

	fmt.Fprintf(w, "# HELP meshx_manager_actions_error_total Actions that produced errors.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_actions_error_total counter\n")
	fmt.Fprintf(w, "meshx_manager_actions_error_total %d\n\n", snap.ErrorActions)

	fmt.Fprintf(w, "# HELP meshx_manager_yubikey_touches_total YubiKey touch operations attempted.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_yubikey_touches_total counter\n")
	fmt.Fprintf(w, "meshx_manager_yubikey_touches_total %d\n\n", snap.YubiKeyTouches)

	fmt.Fprintf(w, "# HELP meshx_manager_yubikey_failures_total YubiKey touch operations that failed.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_yubikey_failures_total counter\n")
	fmt.Fprintf(w, "meshx_manager_yubikey_failures_total %d\n\n", snap.YubiKeyFailures)

	fmt.Fprintf(w, "# HELP meshx_manager_activations_total Activation commands attempted.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_activations_total counter\n")
	fmt.Fprintf(w, "meshx_manager_activations_total %d\n\n", snap.ActivationAttempts)

	fmt.Fprintf(w, "# HELP meshx_manager_activations_success_total Activation commands completed.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_activations_success_total counter\n")
	fmt.Fprintf(w, "meshx_manager_activations_success_total %d\n\n", snap.ActivationSuccess)

	fmt.Fprintf(w, "# HELP meshx_manager_nodes_total Number of nodes in the registry.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_nodes_total gauge\n")
	fmt.Fprintf(w, "meshx_manager_nodes_total %d\n\n", snap.NodeCount)

	fmt.Fprintf(w, "# HELP meshx_manager_audit_entries_total Number of entries in the audit log.\n")
	fmt.Fprintf(w, "# TYPE meshx_manager_audit_entries_total gauge\n")
	fmt.Fprintf(w, "meshx_manager_audit_entries_total %d\n\n", snap.AuditEntryCount)
}
