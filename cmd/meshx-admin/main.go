package main

import (
	"fmt"
	"os"

	"github.com/iRavenIO/MESHX/cmd/meshx-admin/cmd"
)

// meshx-admin: Operator CLI for MESHX Phase 7 Crisis Operations
//
// This tool provides explicit, auditable control over the crisis decision loop:
// - Issue signed TestPlans
// - Collect and verify reports
// - Generate signed AppliedConfigs
// - Control enforcement
// - Handle rollback and revocation
//
// Philosophy:
// - No implicit actions
// - No hidden defaults
// - Every operation is signed and auditable
// - Operator mistakes fail loudly

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
