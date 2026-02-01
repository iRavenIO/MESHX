// meshx-desktop — MESHX Desktop Client
//
// A VPN-like client that routes traffic through the MESHX mesh network.
// Supports both GUI (macOS/Windows) and CLI (Linux) modes.
//
// Usage:
//
//	# Start in SOCKS5 mode (MVP)
//	meshx-desktop start --mode client --socks 127.0.0.1:1080 --prefer-exit DE
//
//	# Start for GUI integration (IPC server only)
//	meshx-desktop --data-dir ~/.meshx
//
//	# Import enrollment bundle
//	meshx-desktop import --bundle /path/to/bundle.json
//
//	# Show status
//	meshx-desktop status
//
//	# Stop the service
//	meshx-desktop stop
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/iRavenIO/MESHX/client/desktop/exit"
	"github.com/iRavenIO/MESHX/client/desktop/service"
)

func main() {
	// Check if a subcommand is provided
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "start":
			startCmd(os.Args[2:])
			return
		case "import":
			importCmd(os.Args[2:])
			return
		case "status":
			statusCmd(os.Args[2:])
			return
		case "stop":
			stopCmd(os.Args[2:])
			return
		case "exits":
			exitsCmd(os.Args[2:])
			return
		case "help", "-h", "--help":
			printHelp()
			return
		case "-version", "--version":
			printVersion()
			return
		}
	}

	// Default: run in GUI integration mode (backward compatible)
	runGUIMode()
}

// printHelp prints usage information.
func printHelp() {
	fmt.Println(`meshx-desktop — MESHX Desktop Client

USAGE:
    meshx-desktop [command] [options]

COMMANDS:
    start     Start the MESHX client and connect
    import    Import an enrollment bundle
    status    Show connection status
    stop      Stop the running service
    exits     List available exit regions

GUI MODE (no command):
    meshx-desktop [--data-dir DIR]

    Starts the IPC server for GUI integration (macOS/Windows apps).

START OPTIONS:
    --mode client           Client mode (default, connects through mesh)
    --socks ADDR            SOCKS5 proxy listen address (default: 127.0.0.1:1080)
    --prefer-exit COUNTRY   Preferred exit country code (e.g., DE, NL, US)
    --avoid-exit COUNTRIES  Comma-separated countries to avoid
    --entry ADDR            Entry relay address (uses seeds from bundle if not specified)
    --data-dir DIR          Data directory for identity/config
    --passphrase PASS       Keystore passphrase (use env MESHX_PASSPHRASE instead)

IMPORT OPTIONS:
    --bundle PATH           Path to enrollment bundle file
    --bundle-pass PASS      Bundle encryption passphrase
    --local-pass PASS       Local keystore passphrase (min 16 chars)
    --data-dir DIR          Data directory for identity/config

EXAMPLES:
    # Start with German exit preference
    meshx-desktop start --mode client --socks 127.0.0.1:1080 --prefer-exit DE

    # Start avoiding US exits
    meshx-desktop start --avoid-exit US,UK

    # Import enrollment bundle
    meshx-desktop import --bundle ~/Downloads/meshx-bundle.json

    # Check connection status
    meshx-desktop status

VERSION:
    ` + service.Version + ` (built ` + service.BuildDate + `, commit ` + service.GitCommit + `)
`)
}

// printVersion prints version information.
func printVersion() {
	fmt.Printf("meshx-desktop %s\n", service.Version)
	fmt.Printf("Build Date: %s\n", service.BuildDate)
	fmt.Printf("Git Commit: %s\n", service.GitCommit)
}

// startCmd handles the "start" subcommand.
func startCmd(args []string) {
	fs := flag.NewFlagSet("start", flag.ExitOnError)

	mode := fs.String("mode", "client", "Operating mode: client")
	socks := fs.String("socks", "127.0.0.1:1080", "SOCKS5 proxy listen address")
	preferExit := fs.String("prefer-exit", "", "Preferred exit country code (e.g., DE, NL)")
	avoidExit := fs.String("avoid-exit", "", "Comma-separated countries to avoid")
	exitNodeHex := fs.String("exit", "", "Exit node ID (hex-encoded, 64 chars)")
	entry := fs.String("entry", "", "Entry relay address (host:port)")
	dataDir := fs.String("data-dir", defaultDataDirectory(), "Data directory")
	passphrase := fs.String("passphrase", "", "Keystore passphrase (prefer MESHX_PASSPHRASE env)")

	fs.Parse(args)

	// Validate mode
	if *mode != "client" {
		fmt.Fprintf(os.Stderr, "meshx-desktop: unsupported mode: %s (only 'client' supported)\n", *mode)
		os.Exit(1)
	}

	// Get passphrase from env if not provided
	if *passphrase == "" {
		*passphrase = os.Getenv("MESHX_PASSPHRASE")
	}

	// Check data directory permissions BEFORE attempting to create
	if err := checkDataDirPermissions(*dataDir); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: %v\n", err)
		os.Exit(1)
	}

	// Ensure data directory exists
	if err := os.MkdirAll(*dataDir, 0700); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to create data directory: %v\n", err)
		os.Exit(1)
	}

	// Build exit preferences
	var exitPrefs exit.Preferences
	if *preferExit != "" {
		exitPrefs.Mode = exit.ModeCountry
		exitPrefs.PreferredCountry = strings.ToUpper(*preferExit)
	} else {
		exitPrefs.Mode = exit.ModeAuto
	}
	if *avoidExit != "" {
		parts := strings.Split(*avoidExit, ",")
		for _, p := range parts {
			exitPrefs.AvoidedCountries = append(exitPrefs.AvoidedCountries, strings.TrimSpace(strings.ToUpper(p)))
		}
	}

	// Create daemon configuration
	cfg := service.DefaultDaemonConfig()
	cfg.DataDir = *dataDir
	cfg.TransportMode = service.ModeSocks5
	cfg.Socks5Addr = *socks
	cfg.ExitPreferences = exitPrefs

	// Create daemon
	daemon, err := service.NewDaemon(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to create daemon: %v\n", err)
		os.Exit(1)
	}

	// Start daemon
	if err := daemon.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to start daemon: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("meshx-desktop: service started\n")
	fmt.Printf("  IPC socket: %s\n", daemon.IPCServer().SocketPath())

	// Check if identity exists and load
	identityMgr := daemon.IdentityManager()
	if !identityMgr.HasIdentity() {
		fmt.Fprintf(os.Stderr, "meshx-desktop: no identity configured\n")
		fmt.Fprintf(os.Stderr, "  Run: meshx-desktop import --bundle <path>\n")
		daemon.Stop()
		os.Exit(1)
	}

	// Try to load identity (Version 2 format - no passphrase needed)
	if err := identityMgr.Load(); err != nil {
		// Fall back to passphrase-based unlock for Version 1 keystores
		if *passphrase == "" {
			*passphrase = os.Getenv("MESHX_PASSPHRASE")
		}
		if *passphrase == "" {
			fmt.Fprintf(os.Stderr, "meshx-desktop: encrypted keystore requires passphrase\n")
			fmt.Fprintf(os.Stderr, "  Use --passphrase or set MESHX_PASSPHRASE\n")
			fmt.Fprintf(os.Stderr, "  Or re-import your bundle to use passphrase-free mode\n")
			daemon.Stop()
			os.Exit(1)
		}
		if err := identityMgr.Unlock(*passphrase); err != nil {
			fmt.Fprintf(os.Stderr, "meshx-desktop: failed to unlock identity: %v\n", err)
			daemon.Stop()
			os.Exit(1)
		}
	}

	fmt.Printf("  Identity: loaded\n")

	// Parse exit node ID if provided
	var exitNodeID []byte
	if *exitNodeHex != "" {
		var err error
		exitNodeID, err = hex.DecodeString(*exitNodeHex)
		if err != nil {
			fmt.Fprintf(os.Stderr, "meshx-desktop: invalid exit node ID: %v\n", err)
			daemon.Stop()
			os.Exit(1)
		}
		if len(exitNodeID) != 32 {
			fmt.Fprintf(os.Stderr, "meshx-desktop: exit node ID must be 64 hex chars (32 bytes)\n")
			daemon.Stop()
			os.Exit(1)
		}
		fmt.Printf("  Exit node: %s...\n", (*exitNodeHex)[:16])
	}

	// Connect to mesh
	ctx := context.Background()
	if err := daemon.Connect(ctx, exitNodeID, *entry); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to connect: %v\n", err)
		daemon.Stop()
		os.Exit(1)
	}

	// Wait for connection to establish
	time.Sleep(500 * time.Millisecond)

	fmt.Printf("  SOCKS5 proxy: %s\n", daemon.Socks5Addr())
	fmt.Printf("\nmeshx-desktop: connected to MESHX network\n")
	if *preferExit != "" {
		fmt.Printf("  Exit preference: %s (soft hint, fail-open)\n", *preferExit)
	}
	fmt.Printf("\nConfigure your applications to use SOCKS5 proxy at %s\n", daemon.Socks5Addr())

	// Wait for shutdown signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	<-sigCh

	fmt.Println("\nmeshx-desktop: shutting down...")

	if err := daemon.Stop(); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: shutdown error: %v\n", err)
	}

	fmt.Println("meshx-desktop: shutdown complete")
}

// importCmd handles the "import" subcommand.
func importCmd(args []string) {
	fs := flag.NewFlagSet("import", flag.ExitOnError)

	bundle := fs.String("bundle", "", "Path to enrollment bundle file")
	bundlePass := fs.String("bundle-pass", "", "Bundle encryption passphrase (if bundle is encrypted)")
	localPass := fs.String("local-pass", "", "Local keystore passphrase (optional, min 16 chars if used)")
	dataDir := fs.String("data-dir", defaultDataDirectory(), "Data directory")

	fs.Parse(args)

	if *bundle == "" {
		fmt.Fprintf(os.Stderr, "meshx-desktop: --bundle is required\n")
		os.Exit(1)
	}

	// Check data directory permissions BEFORE attempting to create
	if err := checkDataDirPermissions(*dataDir); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: %v\n", err)
		os.Exit(1)
	}

	// Ensure data directory exists
	if err := os.MkdirAll(*dataDir, 0700); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to create data directory: %v\n", err)
		os.Exit(1)
	}

	// Create identity manager
	cfg := service.DefaultDaemonConfig()
	cfg.DataDir = *dataDir
	daemon, err := service.NewDaemon(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to create daemon: %v\n", err)
		os.Exit(1)
	}

	identityMgr := daemon.IdentityManager()

	// Import bundle
	fmt.Printf("Importing enrollment bundle...\n")
	if *localPass != "" {
		// Use encrypted storage (Version 1) if local passphrase provided
		if err := identityMgr.ImportBundle(*bundle, *bundlePass, *localPass); err != nil {
			fmt.Fprintf(os.Stderr, "meshx-desktop: failed to import bundle: %v\n", err)
			os.Exit(1)
		}
	} else {
		// Use unencrypted storage (Version 2) - simpler user experience
		if err := identityMgr.ImportBundleSimple(*bundle, *bundlePass); err != nil {
			fmt.Fprintf(os.Stderr, "meshx-desktop: failed to import bundle: %v\n", err)
			os.Exit(1)
		}
	}

	// Get identity info - try Load() first for Version 2, then Unlock() for Version 1
	if err := identityMgr.Load(); err != nil {
		if *localPass != "" {
			if err := identityMgr.Unlock(*localPass); err != nil {
				fmt.Fprintf(os.Stderr, "meshx-desktop: warning: could not verify import: %v\n", err)
				os.Exit(1)
			}
		} else {
			fmt.Fprintf(os.Stderr, "meshx-desktop: warning: could not verify import: %v\n", err)
			os.Exit(1)
		}
	}

	ident, _ := identityMgr.GetIdentity()

	fmt.Printf("\nImport successful!\n")
	fmt.Printf("  Node ID: %s\n", ident.NodeID)
	fmt.Printf("  Seeds: %d entry relay(s)\n", len(ident.Seeds))
	fmt.Printf("  Keystore: %s/identity.keystore\n", *dataDir)
	fmt.Printf("\nYou can now start the client with:\n")
	if *localPass != "" {
		fmt.Printf("  meshx-desktop start --passphrase <your-local-passphrase>\n")
	} else {
		fmt.Printf("  meshx-desktop start\n")
	}
}

// statusCmd handles the "status" subcommand.
func statusCmd(args []string) {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	dataDir := fs.String("data-dir", defaultDataDirectory(), "Data directory")
	verbose := fs.Bool("v", false, "Verbose output")
	jsonOutput := fs.Bool("json", false, "JSON output")
	fs.Parse(args)

	// Try to connect to IPC socket
	socketPath := socketPathForPlatform(*dataDir)

	conn, err := net.DialTimeout("unix", socketPath, 2*time.Second)
	if err != nil {
		if *jsonOutput {
			fmt.Printf(`{"state":"DISCONNECTED","service_running":false}` + "\n")
		} else {
			fmt.Printf("meshx-desktop status: DISCONNECTED\n")
			fmt.Printf("  Service: not running\n")
			fmt.Printf("  Socket: %s (not found)\n", socketPath)
		}
		os.Exit(1)
	}
	defer conn.Close()

	// Send status request
	req := map[string]interface{}{
		"id":     1,
		"method": "status",
	}
	encoder := json.NewEncoder(conn)
	decoder := json.NewDecoder(conn)

	if err := encoder.Encode(req); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to send request: %v\n", err)
		os.Exit(1)
	}

	var resp map[string]interface{}
	if err := decoder.Decode(&resp); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to read response: %v\n", err)
		os.Exit(1)
	}

	if errMsg, ok := resp["error"].(string); ok && errMsg != "" {
		fmt.Fprintf(os.Stderr, "meshx-desktop: error: %s\n", errMsg)
		os.Exit(1)
	}

	result, _ := resp["result"].(map[string]interface{})

	// Extract all fields
	state, _ := result["State"].(float64)
	exitCountry, _ := result["ExitCountry"].(string)
	exitRegion, _ := result["ExitRegion"].(string)
	exitIP, _ := result["ExitIP"].(string)
	exitNodeID, _ := result["ExitNodeID"].(string)
	entryRelay, _ := result["EntryRelay"].(string)
	latency, _ := result["LatencyMs"].(float64)
	bytesUp, _ := result["BytesUp"].(float64)
	bytesDown, _ := result["BytesDown"].(float64)
	connectedAt, _ := result["ConnectedAtUnix"].(float64)
	lastError, _ := result["Error"].(string)
	killSwitch, _ := result["KillSwitchEnabled"].(bool)

	stateNames := []string{"DISCONNECTED", "CONNECTING", "CONNECTED", "DISCONNECTING", "ERROR"}
	stateName := "UNKNOWN"
	if int(state) < len(stateNames) {
		stateName = stateNames[int(state)]
	}

	// Calculate uptime
	var uptimeStr string
	if connectedAt > 0 {
		duration := time.Since(time.Unix(int64(connectedAt), 0))
		uptimeStr = formatDuration(duration)
	}

	// Truncate exit node ID for display
	exitNodeIDShort := ""
	if len(exitNodeID) > 16 {
		exitNodeIDShort = exitNodeID[:16] + "..."
	} else {
		exitNodeIDShort = exitNodeID
	}

	// JSON output
	if *jsonOutput {
		output := map[string]interface{}{
			"state":         stateName,
			"service":       true,
			"socks_address": "127.0.0.1:1080",
		}
		if stateName == "CONNECTED" {
			output["exit_country"] = exitCountry
			output["exit_region"] = exitRegion
			output["exit_ip"] = exitIP
			output["exit_node_id"] = exitNodeID
			output["entry_relay"] = entryRelay
			output["latency_ms"] = int(latency)
			output["bytes_up"] = uint64(bytesUp)
			output["bytes_down"] = uint64(bytesDown)
			output["uptime"] = uptimeStr
		}
		if killSwitch {
			output["kill_switch"] = true
		}
		if lastError != "" {
			output["last_error"] = lastError
		}
		jsonBytes, _ := json.MarshalIndent(output, "", "  ")
		fmt.Println(string(jsonBytes))
		return
	}

	// Human-readable output
	fmt.Printf("meshx-desktop status: %s\n", stateName)
	fmt.Printf("  Service: running\n")
	fmt.Printf("  SOCKS5: 127.0.0.1:1080\n")

	if stateName == "CONNECTED" {
		fmt.Printf("\n")
		fmt.Printf("Exit Node:\n")
		fmt.Printf("  Country: %s\n", exitCountry)
		if exitRegion != "" && *verbose {
			fmt.Printf("  Region: %s\n", exitRegion)
		}
		if exitIP != "" {
			fmt.Printf("  IP: %s\n", exitIP)
		}
		if exitNodeIDShort != "" && *verbose {
			fmt.Printf("  Node ID: %s\n", exitNodeIDShort)
		}
		if entryRelay != "" && *verbose {
			fmt.Printf("  Entry: %s\n", entryRelay)
		}

		fmt.Printf("\n")
		fmt.Printf("Connection:\n")
		fmt.Printf("  Latency: %d ms\n", int(latency))
		if uptimeStr != "" {
			fmt.Printf("  Uptime: %s\n", uptimeStr)
		}
		fmt.Printf("  Traffic: ↑ %s / ↓ %s\n", formatBytes(uint64(bytesUp)), formatBytes(uint64(bytesDown)))
	}

	if killSwitch {
		fmt.Printf("\n")
		fmt.Printf("Kill Switch: ENABLED\n")
	}

	if lastError != "" {
		fmt.Printf("\n")
		fmt.Printf("Last Error: %s\n", lastError)
	}

	// Check certificate expiry (placeholder - would come from identity manager)
	// TODO: Add certificate expiry check when identity includes cert info
}

// formatDuration formats a duration for display.
func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	return fmt.Sprintf("%dd %dh", days, hours)
}

// formatBytes formats bytes for human-readable display.
func formatBytes(b uint64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)
	switch {
	case b >= GB:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(GB))
	case b >= MB:
		return fmt.Sprintf("%.2f MB", float64(b)/float64(MB))
	case b >= KB:
		return fmt.Sprintf("%.2f KB", float64(b)/float64(KB))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// stopCmd handles the "stop" subcommand.
func stopCmd(args []string) {
	fs := flag.NewFlagSet("stop", flag.ExitOnError)
	dataDir := fs.String("data-dir", defaultDataDirectory(), "Data directory")
	fs.Parse(args)

	// Try to connect to IPC socket
	socketPath := socketPathForPlatform(*dataDir)

	conn, err := net.DialTimeout("unix", socketPath, 2*time.Second)
	if err != nil {
		fmt.Printf("meshx-desktop: service not running\n")
		os.Exit(0)
	}
	defer conn.Close()

	// Send shutdown request
	req := map[string]interface{}{
		"id":     1,
		"method": "shutdown",
	}
	encoder := json.NewEncoder(conn)
	if err := encoder.Encode(req); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to send request: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("meshx-desktop: shutdown signal sent")
}

// exitsCmd handles the "exits" subcommand.
func exitsCmd(args []string) {
	fs := flag.NewFlagSet("exits", flag.ExitOnError)
	dataDir := fs.String("data-dir", defaultDataDirectory(), "Data directory")
	fs.Parse(args)

	// Try to connect to running daemon via IPC
	socketPath := socketPathForPlatform(*dataDir)

	conn, err := net.DialTimeout("unix", socketPath, 2*time.Second)
	if err != nil {
		// Daemon not running, show cached/seed exits from registry
		fmt.Printf("meshx-desktop: service not running (showing seed exits)\n\n")
		showSeedExits()
		return
	}
	defer conn.Close()

	// Send exits request
	req := map[string]interface{}{
		"id":     1,
		"method": "exits",
	}
	encoder := json.NewEncoder(conn)
	decoder := json.NewDecoder(conn)

	if err := encoder.Encode(req); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to send request: %v\n", err)
		os.Exit(1)
	}

	var resp map[string]interface{}
	if err := decoder.Decode(&resp); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to read response: %v\n", err)
		os.Exit(1)
	}

	if errMsg, ok := resp["error"].(string); ok && errMsg != "" {
		fmt.Fprintf(os.Stderr, "meshx-desktop: error: %s\n", errMsg)
		os.Exit(1)
	}

	result, _ := resp["result"].(map[string]interface{})
	exitsByCountry, _ := result["exits"].(map[string]interface{})

	if len(exitsByCountry) == 0 {
		fmt.Println("meshx-desktop: no exit nodes discovered yet")
		fmt.Println("\nNote: Exit nodes are discovered via the mesh network.")
		fmt.Println("Connect to discover available exits.")
		return
	}

	fmt.Printf("Available Exit Regions:\n\n")
	fmt.Printf("%-6s  %-20s  %s\n", "CODE", "REGION", "EXITS")
	fmt.Printf("%-6s  %-20s  %s\n", "----", "------", "-----")

	for country, exits := range exitsByCountry {
		exitList, ok := exits.([]interface{})
		if !ok {
			continue
		}
		region := getRegionName(country)
		fmt.Printf("%-6s  %-20s  %d exit(s)\n", country, region, len(exitList))
	}

	fmt.Printf("\nTo prefer an exit region:\n")
	fmt.Printf("  meshx-desktop start --prefer-exit <CODE>\n")
}

// showSeedExits shows default/hardcoded exit regions when daemon is not running.
func showSeedExits() {
	fmt.Printf("Seed Exit Regions (from enrollment bundle):\n\n")
	fmt.Printf("%-6s  %-20s\n", "CODE", "REGION")
	fmt.Printf("%-6s  %-20s\n", "----", "------")

	// These are typical seed regions - actual exits come from the mesh
	seedRegions := []string{"DE", "NL", "CH", "SE", "FI"}
	for _, code := range seedRegions {
		region := getRegionName(code)
		fmt.Printf("%-6s  %-20s\n", code, region)
	}

	fmt.Printf("\nNote: Run 'meshx-desktop start' to discover current exits.\n")
	fmt.Printf("Exit preference is SOFT: if preferred exit is unavailable,\n")
	fmt.Printf("traffic will route through any healthy exit.\n")
}

// getRegionName returns a human-readable name for a country code.
func getRegionName(code string) string {
	regions := map[string]string{
		"DE": "Germany",
		"NL": "Netherlands",
		"CH": "Switzerland",
		"SE": "Sweden",
		"FI": "Finland",
		"US": "United States",
		"GB": "United Kingdom",
		"FR": "France",
		"CA": "Canada",
		"AU": "Australia",
		"JP": "Japan",
		"SG": "Singapore",
	}
	if name, ok := regions[code]; ok {
		return name
	}
	return code
}

// runGUIMode runs the daemon in GUI integration mode (original behavior).
func runGUIMode() {
	defaultDataDir := defaultDataDirectory()

	dataDir := flag.String("data-dir", defaultDataDir, "Directory for identity keystore and logs")
	version := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *version {
		printVersion()
		os.Exit(0)
	}

	// Check data directory permissions BEFORE attempting to create
	if err := checkDataDirPermissions(*dataDir); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: %v\n", err)
		os.Exit(1)
	}

	// Ensure data directory exists
	if err := os.MkdirAll(*dataDir, 0700); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to create data directory: %v\n", err)
		os.Exit(1)
	}

	// Create daemon configuration
	cfg := service.DefaultDaemonConfig()
	cfg.DataDir = *dataDir

	// Create daemon
	daemon, err := service.NewDaemon(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to create daemon: %v\n", err)
		os.Exit(1)
	}

	// Start daemon
	if err := daemon.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: failed to start daemon: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("meshx-desktop: service started (socket: %s)\n", daemon.IPCServer().SocketPath())

	// Wait for shutdown signal
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-ctx.Done()

	fmt.Println("meshx-desktop: shutting down...")

	// Stop daemon
	if err := daemon.Stop(); err != nil {
		fmt.Fprintf(os.Stderr, "meshx-desktop: shutdown error: %v\n", err)
	}

	fmt.Println("meshx-desktop: shutdown complete")
}

// defaultDataDirectory returns the platform-specific default data directory.
func defaultDataDirectory() string {
	switch runtime.GOOS {
	case "darwin":
		home, _ := os.UserHomeDir()
		return filepath.Join(home, "Library", "Application Support", "MESHX")
	case "windows":
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			home, _ := os.UserHomeDir()
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(localAppData, "MESHX")
	default:
		if xdgConfig := os.Getenv("XDG_CONFIG_HOME"); xdgConfig != "" {
			return filepath.Join(xdgConfig, "meshx")
		}
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".config", "meshx")
	}
}

// socketPathForPlatform returns the IPC socket path for status/stop commands.
func socketPathForPlatform(dataDir string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(dataDir, "meshx.sock")
	case "windows":
		return `\\.\pipe\meshx-desktop`
	default:
		if xdgRuntime := os.Getenv("XDG_RUNTIME_DIR"); xdgRuntime != "" {
			return filepath.Join(xdgRuntime, "meshx.sock")
		}
		return filepath.Join(dataDir, "meshx.sock")
	}
}

// checkDataDirPermissions verifies that the data directory is writable by the current user.
// If the directory exists but is not writable (e.g., created by sudo), it exits with
// explicit fix instructions. This prevents silent failures.
func checkDataDirPermissions(dataDir string) error {
	// Check if directory exists
	info, err := os.Stat(dataDir)
	if os.IsNotExist(err) {
		// Directory doesn't exist yet, will be created with correct permissions
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot stat data directory: %w", err)
	}

	if !info.IsDir() {
		return fmt.Errorf("data path exists but is not a directory: %s", dataDir)
	}

	// Try to write a test file to verify write permission
	testFile := filepath.Join(dataDir, ".meshx-permission-test")
	f, err := os.Create(testFile)
	if err != nil {
		// Cannot write - likely permission issue
		return dataDirectoryPermissionError(dataDir)
	}
	f.Close()
	os.Remove(testFile)

	return nil
}

// dataDirectoryPermissionError returns a detailed error with fix instructions.
func dataDirectoryPermissionError(dataDir string) error {
	currentUser, _ := user.Current()
	username := "your-user"
	if currentUser != nil {
		username = currentUser.Username
	}

	msg := fmt.Sprintf(`Data directory is not writable: %s

This commonly happens when the directory was created by sudo/root.

To fix, run one of:

  # Option 1: Remove and recreate (loses existing data)
  rm -rf %s

  # Option 2: Change ownership (preserves data)
  sudo chown -R %s %s

Then run meshx-desktop again as a normal user (without sudo).

IMPORTANT: Never run meshx-desktop with sudo for SOCKS5 mode.
`, dataDir, dataDir, username, dataDir)

	return fmt.Errorf("%s", msg)
}
