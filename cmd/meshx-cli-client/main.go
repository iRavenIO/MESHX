// MESHX CLI Client - Test mesh network connectivity
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/ioutil"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/pkg/client"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// ClientBundle is the enrollment bundle format
type ClientBundle struct {
	Version  int              `json:"version"`
	Identity IdentityPayload  `json:"identity"`
	Seeds    []string         `json:"seeds"`
	Metadata BundleMetadata   `json:"metadata"`
}

type IdentityPayload struct {
	NodeID      string `json:"node_id"`
	Certificate string `json:"certificate"`
	PrivateKey  string `json:"private_key"`
	PublicKey   string `json:"public_key"`
}

type BundleMetadata struct {
	IssuedAt    string `json:"issued_at"`
	IssuedBy    string `json:"issued_by"`
	Description string `json:"description"`
}

func main() {
	// Flags
	bundlePath := flag.String("bundle", "", "Path to enrollment bundle JSON file")
	testDest := flag.String("dest", "api.ipify.org:80", "Destination to test (host:port)")
	flag.Parse()

	// Check bundle path
	if *bundlePath == "" {
		// Try default location
		homeDir, _ := os.UserHomeDir()
		defaultPath := homeDir + "/Downloads/meshx-client-393e13be.json"
		if _, err := os.Stat(defaultPath); err == nil {
			*bundlePath = defaultPath
		} else {
			fmt.Println("Usage: meshx-cli-client -bundle <path-to-bundle.json>")
			fmt.Println("  or place bundle at ~/Downloads/meshx-client-393e13be.json")
			os.Exit(1)
		}
	}

	// Setup logger with debug
	config := zap.NewDevelopmentConfig()
	config.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	config.Level = zap.NewAtomicLevelAt(zap.DebugLevel)
	logger, _ := config.Build()
	defer logger.Sync()

	// Load bundle
	logger.Info("Loading bundle", zap.String("path", *bundlePath))
	bundleData, err := ioutil.ReadFile(*bundlePath)
	if err != nil {
		logger.Fatal("Failed to read bundle", zap.Error(err))
	}

	var bundle ClientBundle
	if err := json.Unmarshal(bundleData, &bundle); err != nil {
		logger.Fatal("Failed to parse bundle", zap.Error(err))
	}

	logger.Info("Bundle loaded",
		zap.String("node_id", bundle.Identity.NodeID),
		zap.Int("seeds_count", len(bundle.Seeds)),
		zap.String("issued_by", bundle.Metadata.IssuedBy),
	)

	// Print seeds
	fmt.Println("\n=== Seeds ===")
	for i, seed := range bundle.Seeds {
		fmt.Printf("  [%d] %s\n", i, seed)
	}
	fmt.Println()

	// Decode private key
	privKeyBytes, err := base64.StdEncoding.DecodeString(bundle.Identity.PrivateKey)
	if err != nil {
		logger.Fatal("Failed to decode private key", zap.Error(err))
	}
	privKey := ed25519.PrivateKey(privKeyBytes)
	pubKey := privKey.Public().(ed25519.PublicKey)

	identityKey := &crypto.IdentityKey{
		PrivateKey: privKey,
		PublicKey:  pubKey,
	}

	nodeID := crypto.DeriveNodeID(pubKey)
	logger.Info("Identity loaded",
		zap.String("node_id", hex.EncodeToString(nodeID[:])),
	)

	// Parse seeds to find relay and exit
	var entryRelay string
	var exitNodeID []byte

	for _, seed := range bundle.Seeds {
		// Parse seed: nodeid@ip:port?params
		atIdx := strings.Index(seed, "@")
		if atIdx <= 0 {
			continue
		}

		nodeIDHex := seed[:atIdx]
		rest := seed[atIdx+1:]

		// Extract host:port
		qIdx := strings.Index(rest, "?")
		var hostPort string
		var params string
		if qIdx > 0 {
			hostPort = rest[:qIdx]
			params = rest[qIdx+1:]
		} else {
			hostPort = rest
		}

		// Check role
		if strings.Contains(params, "role=relay") {
			entryRelay = hostPort
			logger.Info("Found relay", zap.String("addr", hostPort))
		} else if strings.Contains(params, "role=exit") {
			exitNodeID, _ = hex.DecodeString(nodeIDHex)
			logger.Info("Found exit", zap.String("node_id", nodeIDHex[:16]+"..."))
		}
	}

	if entryRelay == "" {
		logger.Fatal("No relay found in seeds")
	}
	if len(exitNodeID) == 0 {
		logger.Fatal("No exit found in seeds")
	}

	// Create mesh client
	logger.Info("Creating mesh client...")
	meshClient, err := client.New(&client.Config{
		IdentityKey: identityKey,
		Logger:      logger,
	})
	if err != nil {
		logger.Fatal("Failed to create client", zap.Error(err))
	}

	// Connect to mesh
	fmt.Println("\n=== Connecting to Mesh ===")
	logger.Info("Connecting to entry relay", zap.String("relay", entryRelay))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err = meshClient.Connect(ctx, entryRelay)
	cancel()
	if err != nil {
		logger.Fatal("Failed to connect", zap.Error(err))
	}
	logger.Info("Connected to relay!")

	// Wait for gossip to propagate
	fmt.Println("\n=== Waiting for Gossip ===")
	logger.Info("Waiting 5 seconds for gossip...")
	time.Sleep(5 * time.Second)

	// Test opening a flow
	fmt.Println("\n=== Testing Flow ===")
	logger.Info("Opening flow", zap.String("dest", *testDest), zap.String("exit", hex.EncodeToString(exitNodeID)[:16]+"..."))

	flowCtx, flowCancel := context.WithTimeout(context.Background(), 30*time.Second)
	flow, err := meshClient.OpenFlow(flowCtx, exitNodeID, *testDest)
	flowCancel()
	if err != nil {
		logger.Error("Failed to open flow", zap.Error(err))
	} else {
		logger.Info("Flow opened successfully!")

		// Send HTTP request
		req := "GET / HTTP/1.1\r\nHost: api.ipify.org\r\nConnection: close\r\n\r\n"
		logger.Debug("Sending HTTP request", zap.Int("size", len(req)))

		n, err := flow.Write([]byte(req))
		if err != nil {
			logger.Error("Write failed", zap.Error(err))
		} else {
			logger.Info("Request sent", zap.Int("bytes", n))
		}

		// Wait for response
		fmt.Println("\n=== Waiting for Response ===")
		logger.Info("Waiting for response...")

		buf := make([]byte, 4096)
		flow.SetReadDeadline(time.Now().Add(15 * time.Second))
		n, err = flow.Read(buf)
		if err != nil {
			logger.Error("Read failed", zap.Error(err))
		} else {
			fmt.Println("\n=== Response ===")
			fmt.Println(string(buf[:n]))
		}

		flow.Close()
	}

	// Keep running for debugging
	fmt.Println("\n=== Client Running ===")
	fmt.Println("Press Ctrl+C to exit")

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	logger.Info("Shutting down...")
	meshClient.Close()
}
