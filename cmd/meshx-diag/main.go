// meshx-diag - Diagnostic tool for MESHX nodes
// Phase X D3: Local Observability without central dependencies
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
)

var (
	// Flags
	nodeAddr   string
	outputJSON bool
	limit      int
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "meshx-diag",
		Short: "Diagnostic tool for MESHX overlay network nodes",
		Long: `meshx-diag provides local debugging capabilities for MESHX nodes.

All commands operate on local node state without requiring central logging/monitoring.

Examples:
  # Dump complete node state
  meshx-diag dump --node unix:///var/run/meshx.sock

  # Show recent events
  meshx-diag events --node unix:///var/run/meshx.sock --limit 20

  # Explain why node is degraded
  meshx-diag why degraded --node unix:///var/run/meshx.sock

  # Trace a flow
  meshx-diag trace flow <flow-id> --node unix:///var/run/meshx.sock

  # Show path state
  meshx-diag paths --node unix:///var/run/meshx.sock
`,
	}

	rootCmd.PersistentFlags().StringVar(&nodeAddr, "node", "unix:///var/run/meshx.sock", "Node address (unix socket or TCP)")
	rootCmd.PersistentFlags().BoolVar(&outputJSON, "json", false, "Output in JSON format")

	// Subcommands
	rootCmd.AddCommand(dumpCmd())
	rootCmd.AddCommand(eventsCmd())
	rootCmd.AddCommand(whyCmd())
	rootCmd.AddCommand(traceCmd())
	rootCmd.AddCommand(pathsCmd())
	rootCmd.AddCommand(flowsCmd())
	rootCmd.AddCommand(invariantsCmd())

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// dumpCmd dumps complete node state
func dumpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dump",
		Short: "Dump complete node state",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			// Connect to node (placeholder - would use gRPC/Unix socket)
			fmt.Printf("Connecting to node at %s...\n", nodeAddr)

			// Fetch state dump
			// TODO: In real implementation: client.DumpState(ctx)
			dump := getExampleStateDump()

			if outputJSON {
				fmt.Println(dump.JSON)
			} else {
				fmt.Println(dump.Text)
			}

			return nil
		},
	}

	return cmd
}

// eventsCmd shows recent events
func eventsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "events",
		Short: "Show recent events from timeline",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			fmt.Printf("Fetching recent events from %s...\n\n", nodeAddr)

			// In real implementation: client.GetEvents(ctx, limit)
			events := getExampleEvents()

			fmt.Printf("Recent Events (last %d):\n\n", limit)
			for i, event := range events {
				fmt.Printf("%d. [%s] %s: %s -> %s\n",
					i+1,
					event.Timestamp.Format("15:04:05"),
					event.Type,
					event.FromState,
					event.ToState,
				)
				fmt.Printf("   Reason: %s\n", event.Reason)
				if event.Sampled {
					fmt.Printf("   (Sampled - similar events suppressed)\n")
				}
				fmt.Println()
			}

			_ = ctx
			return nil
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 10, "Number of events to show")

	return cmd
}

// whyCmd explains system state
func whyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "why [degraded|blocked|failed]",
		Short: "Explain why the system is in a particular state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			question := args[0]

			fmt.Printf("Analyzing: Why %s?\n\n", question)

			// In real implementation: client.Why(ctx, question)
			explanation := getExampleWhy(question)

			fmt.Println(explanation)

			return nil
		},
	}

	return cmd
}

// traceCmd traces flows or paths
func traceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trace [flow|path] <id>",
		Short: "Trace a flow or path through the network",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			traceType := args[0]
			id := args[1]

			fmt.Printf("Tracing %s: %s\n\n", traceType, id)

			// In real implementation: client.Trace(ctx, traceType, id)
			trace := getExampleTrace(traceType, id)

			fmt.Println(trace)

			return nil
		},
	}

	return cmd
}

// pathsCmd shows path state
func pathsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "paths",
		Short: "Show current path state",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("Path State:")
			fmt.Println()

			// In real implementation: client.GetPaths(ctx)
			paths := getExamplePaths()

			fmt.Println(paths)

			return nil
		},
	}

	return cmd
}

// flowsCmd shows active flows
func flowsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "flows",
		Short: "Show active flows",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("Active Flows:")
			fmt.Println()

			// In real implementation: client.GetFlows(ctx)
			flows := getExampleFlows()

			fmt.Println(flows)

			return nil
		},
	}

	return cmd
}

// invariantsCmd shows invariant violation status
func invariantsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "invariants",
		Short: "Show invariant violation status",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("Invariant Status:")
			fmt.Println()

			// In real implementation: client.GetInvariants(ctx)
			status := getExampleInvariants()

			fmt.Println(status)

			return nil
		},
	}

	return cmd
}

// Example data for demonstration (would be replaced with real node queries)

type ExampleStateDump struct {
	JSON string
	Text string
}

func getExampleStateDump() ExampleStateDump {
	return ExampleStateDump{
		JSON: `{"node_id":"a1b2c3d4","timestamp":"2026-01-26T12:00:00Z","degradation":{"layer":1,"reason":"high_rtt"},"paths":{"active":2,"standby":1},"flows":{"active":5,"blocked":0}}`,
		Text: `=== NODE STATE DUMP ===
Node ID: a1b2c3d4e5f6g7h8
Time: 2026-01-26T12:00:00Z

--- Degradation ---
Current Layer: 1 (Mild)
Reason: Primary path RTT >200ms for 30s
Since: 2026-01-26T11:58:30Z

--- Paths ---
Active: 2 paths
Standby: 1 paths
Dead: 0 paths

--- Flows ---
Active: 5 flows
Blocked: 0 flows
Total Setup OK: 42
Total Setup Errors: 1

--- Control Plane ---
Max Epoch: 1523
Staleness: FRESH
Authorized Nodes: 247
Revoked Nodes: 3

--- Invariants ---
Total Violations: 0
Status: All invariants satisfied
`,
	}
}

type ExampleEvent struct {
	Timestamp time.Time
	Type      string
	FromState string
	ToState   string
	Reason    string
	Sampled   bool
}

func getExampleEvents() []ExampleEvent {
	now := time.Now()
	return []ExampleEvent{
		{
			Timestamp: now.Add(-1 * time.Minute),
			Type:      "DEGRADATION",
			FromState: "Healthy",
			ToState:   "Mild",
			Reason:    "Primary path RTT >200ms for 30s",
			Sampled:   false,
		},
		{
			Timestamp: now.Add(-3 * time.Minute),
			Type:      "PATH_CHANGE",
			FromState: "primary",
			ToState:   "secondary",
			Reason:    "RTT degraded: 250ms",
			Sampled:   false,
		},
	}
}

func getExampleWhy(question string) string {
	switch question {
	case "degraded":
		return `Degraded to Mild (Layer 1) at 2026-01-26T11:58:30Z
Reason: Primary path RTT >200ms for 30s

Recent degradation history (2 events):
  1. Healthy -> Mild: Primary path RTT >200ms for 30s (2m ago)
  2. Mild -> Healthy: RTT returned to normal <100ms (15m ago)

Suggested Actions:
- Check network connectivity to primary relay
- Consider probing alternative paths
- Review path metrics: meshx-diag paths
`
	case "blocked":
		return `No flows currently blocked.

Flows can be blocked when:
- Staleness state is TOO_STALE (MaxEpoch >500 behind)
- Exit node is revoked
- No healthy paths available

Current state: FRESH (MaxEpoch: 1523)
`
	default:
		return fmt.Sprintf("Unknown question: %s", question)
	}
}

func getExampleTrace(traceType, id string) string {
	if traceType == "flow" {
		return `Flow Trace: flow-abc123
Destination: example.com:443
Exit Node: exit-node-xyz

Path:
  1. local-node-a1b2c3d4
  2. relay-node-e5f6g7h8 (RTT: 50ms)
  3. relay-node-i9j0k1l2 (RTT: 120ms)
  4. exit-node-xyz (RTT: 180ms total)

Chunks Sent: 1,523
Bytes Sent: 1.2 MB
State: active
Setup Time: 2026-01-26T11:45:00Z
`
	}

	return `Path Trace: path-123
Exit: exit-node-xyz
Role: primary
State: healthy

Hops:
  1. relay-e5f6g7h8 (RTT: 50ms, Loss: 0.1%)
  2. relay-i9j0k1l2 (RTT: 70ms, Loss: 0.2%)
  3. exit-xyz (Total RTT: 180ms, Total Loss: 0.3%)

Last Probe: 10s ago
Score: 0.92
`
}

func getExamplePaths() string {
	return `Active Paths (2):
  1. path-123 [primary] -> exit-xyz
     RTT: 180ms, Loss: 0.3%, Score: 0.92
     Hops: 3
  2. path-456 [secondary] -> exit-xyz
     RTT: 220ms, Loss: 0.5%, Score: 0.85
     Hops: 3

Standby Paths (1):
  1. path-789 [standby] -> exit-abc
     RTT: 250ms, Loss: 1.2%, Score: 0.75
     Hops: 4

Dead Paths: 0

Last Probe: 10s ago
Next Probe: in 20s
`
}

func getExampleFlows() string {
	return `Active Flows (5):
  1. flow-abc123 -> example.com:443
     Exit: exit-xyz, Paths: 2, Bytes: 1.2 MB
     State: active, RTT: 180ms
  2. flow-def456 -> api.example.com:443
     Exit: exit-xyz, Paths: 2, Bytes: 450 KB
     State: active, RTT: 185ms
  3. flow-ghi789 -> cdn.example.com:443
     Exit: exit-abc, Paths: 1, Bytes: 3.5 MB
     State: active, RTT: 250ms

Blocked Flows: 0
Total Setup OK: 42
Total Setup Errors: 1
`
}

func getExampleInvariants() string {
	return `Invariant Status (all satisfied):

  ✓ NO_SELF_REVOCATION (0 violations)
  ✓ BOUNDED_RESOURCES (0 violations)
    - Gossip queue: 45/10000
    - Zombie buffer: 0/100
    - Retry queue: 12/1000
  ✓ NO_RETRY_STORM (0 violations)
    - Dials last minute: 8/60
    - Reconnects last minute: 2/30
  ✓ NO_OSCILLATION (0 violations)
    - State changes last minute: 1/5
  ✓ CONTROL_PLANE_PRIORITY (0 violations)
  ✓ AUTH_BOUNDARY (0 violations)
  ✓ FORWARD_SECRECY (0 violations)

Total Violations (all time): 0
Last Check: just now
`
}
