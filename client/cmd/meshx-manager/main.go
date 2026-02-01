// meshx-manager — MESHX Local Operator Panel v2
//
// Single binary that serves a local-only web panel for orchestrating
// the full operator workflow: key setup → enrollment → issuance → distribution → activation.
//
// Uses Docker-based node deployment for simplified operations.
//
// Usage:
//
//	./meshx-manager --data-dir ~/.meshx/manager
//
// The panel binds exclusively to 127.0.0.1:9090. No network exposure.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	v2 "github.com/iRavenIO/MESHX/client/manager/v2"
)

func main() {
	// Load default config
	cfg := v2.DefaultConfig()

	// Override with flags
	flag.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Directory for database, audit logs, and artifacts")
	flag.StringVar(&cfg.BindAddr, "bind", cfg.BindAddr, "Bind address (must be loopback)")
	flag.BoolVar(&cfg.Debug, "debug", cfg.Debug, "Enable debug logging")
	flag.Parse()

	// Override with environment variables (highest precedence)
	envCfg := v2.ConfigFromEnv()
	if os.Getenv("MESHX_DATA_DIR") != "" {
		cfg.DataDir = envCfg.DataDir
	}
	if os.Getenv("MESHX_BIND_ADDR") != "" {
		cfg.BindAddr = envCfg.BindAddr
	}
	if os.Getenv("MESHX_DEBUG") != "" {
		cfg.Debug = envCfg.Debug
	}
	if os.Getenv("MESHX_DISABLE_YUBIKEY") != "" {
		cfg.DisableYubiKey = envCfg.DisableYubiKey
	}

	// Create and start server
	srv, err := v2.NewServer(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "meshx-manager: init failed: %v\n", err)
		os.Exit(1)
	}

	// Graceful shutdown on SIGINT/SIGTERM
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Run server in goroutine
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Run()
	}()

	// Wait for shutdown signal or error
	select {
	case <-ctx.Done():
		fmt.Println("\nmeshx-manager: shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(os.Stderr, "meshx-manager: shutdown error: %v\n", err)
		}
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "meshx-manager: %v\n", err)
			os.Exit(1)
		}
	}

	fmt.Println("meshx-manager: shutdown complete")
}
