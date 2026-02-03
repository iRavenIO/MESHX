package main

import (
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/bootstrap"
)

// Version information
const (
	Version = "0.1.0-sprint1"
	PhaseName = "Phase 9 Sprint 1: Client Bootstrap & Identity"
)

func main() {
	// Command-line flags
	bundlePath := flag.String("bundle", "", "Path to enrollment bundle (required for first run)")
	keystorePath := flag.String("keystore", "~/.meshx/keystore.enc", "Path to encrypted keystore")
	passphrase := flag.String("passphrase", "", "Keystore passphrase (INSECURE: use env var MESHX_PASSPHRASE instead)")
	adminPubKeyB64 := flag.String("admin-pubkey", "", "Admin public key (base64-encoded)")
	version := flag.Bool("version", false, "Print version and exit")

	flag.Parse()

	// Version flag
	if *version {
		fmt.Printf("MESHX Client %s\n", Version)
		fmt.Printf("%s\n", PhaseName)
		os.Exit(0)
	}

	// Sprint 1 is bootstrap-only (no runtime yet)
	fmt.Println("========================================")
	fmt.Println("MESHX Client Bootstrap")
	fmt.Println("Phase 9 Sprint 1: Client Bootstrap & Identity")
	fmt.Println("========================================")
	fmt.Println()

	// Validate required flags
	if *bundlePath == "" {
		fmt.Println("ERROR: --bundle is required for Sprint 1")
		fmt.Println()
		fmt.Println("Usage:")
		flag.PrintDefaults()
		os.Exit(1)
	}

	if *adminPubKeyB64 == "" {
		fmt.Println("ERROR: --admin-pubkey is required")
		os.Exit(1)
	}

	// Get passphrase (prefer env var for security)
	passphraseValue := os.Getenv("MESHX_PASSPHRASE")
	if passphraseValue == "" {
		passphraseValue = *passphrase
	}
	if passphraseValue == "" {
		fmt.Println("ERROR: Passphrase required (set MESHX_PASSPHRASE env var)")
		os.Exit(1)
	}

	// Parse admin public key (supports both Ed25519 and ECDSA-P256)
	adminPubKeyBytes, err := base64.StdEncoding.DecodeString(*adminPubKeyB64)
	if err != nil {
		fmt.Printf("ERROR: Invalid admin public key: %v\n", err)
		os.Exit(1)
	}

	// Detect algorithm by key size
	var adminPubKey *core.AdminPublicKey
	switch len(adminPubKeyBytes) {
	case 32: // Ed25519
		adminPubKey, err = core.NewAdminPublicKey(adminPubKeyBytes, core.KeyAlgorithmEd25519)
	case 65: // ECDSA-P256 (uncompressed with 0x04 prefix)
		adminPubKey, err = core.NewAdminPublicKey(adminPubKeyBytes, core.KeyAlgorithmECDSA_P256)
	default:
		fmt.Printf("ERROR: Invalid admin public key size: %d bytes (expected 32 for Ed25519 or 65 for ECDSA-P256)\n", len(adminPubKeyBytes))
		os.Exit(1)
	}
	if err != nil {
		fmt.Printf("ERROR: Invalid admin public key: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Using %s admin public key: %s\n", adminPubKey.Algorithm(), adminPubKey.KeyID())

	// Bootstrap configuration
	config := bootstrap.BootstrapConfig{
		BundlePath:       *bundlePath,
		KeystorePath:     *keystorePath,
		Passphrase:       passphraseValue,
		AdminPublicKey:   adminPubKey,
		ExpectedRole:     "client",
		ExpectedPlatform: runtime.GOOS,
		JoinTimeout:      30 * 1e9, // 30 seconds
		MaxJoinAttempts:  3,
	}

	// Run bootstrap state machine
	fmt.Println("Starting bootstrap process...")
	fmt.Println()

	sm := bootstrap.NewBootstrapStateMachine(config)
	result := sm.Run()

	// Handle result
	if result.State == bootstrap.StateReady {
		fmt.Println("========================================")
		fmt.Println("✅ BOOTSTRAP SUCCESSFUL")
		fmt.Println("========================================")
		fmt.Printf("NodeID: %s\n", result.Identity.NodeID)
		fmt.Printf("Keystore: %s\n", *keystorePath)
		fmt.Printf("Seeds: %v\n", result.Seeds)
		fmt.Println()
		fmt.Println("NOTE: Sprint 1 is bootstrap-only.")
		fmt.Println("Network join functionality will be implemented in Sprint 2.")
		os.Exit(0)
	} else {
		fmt.Println("========================================")
		fmt.Println("❌ BOOTSTRAP FAILED")
		fmt.Println("========================================")
		fmt.Printf("State: %s\n", result.State)
		fmt.Printf("Reason: %s\n", result.FailureReason)
		if result.Error != nil {
			fmt.Printf("Error: %v\n", result.Error)
		}
		os.Exit(1)
	}
}
