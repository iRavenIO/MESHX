// meshx-manager — MESHX Local Operator Panel
//
// Phase 12: Single binary that serves a local-only web panel for orchestrating
// the full operator workflow: key setup → enrollment → issuance → distribution → activation.
//
// Usage:
//
//	sudo ./meshx-manager --data-dir /opt/meshx/manager
//
// The panel binds exclusively to 127.0.0.1:9090. No network exposure.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/iRavenIO/MESHX/client/manager"
)

func main() {
	dataDir := flag.String("data-dir", filepath.Join(os.TempDir(), "meshx-manager"), "Directory for audit logs, node registry, and artifact output")
	bindAddr := flag.String("bind", manager.DefaultBindAddr, "Bind address (must be loopback)")
	flag.Parse()

	cfg := manager.Config{
		BindAddr: *bindAddr,
		DataDir:  *dataDir,
	}

	srv, err := manager.NewServer(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "meshx-manager: init failed: %v\n", err)
		os.Exit(1)
	}

	// Graceful shutdown on SIGINT/SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Printf("meshx-manager: listening on %s (data: %s)\n", cfg.BindAddr, cfg.DataDir)

	if err := srv.Run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-manager: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("meshx-manager: shutdown complete")
}
