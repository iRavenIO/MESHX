package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/core/node"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

type ExitConfig struct {
	// Node identity
	IdentityKeyFile string `mapstructure:"identity_key"`
	AdminPubKeyFile string `mapstructure:"admin_pub_key"`

	// Network
	ListenAddr string   `mapstructure:"listen_addr"`
	SeedNodes  []string `mapstructure:"seed_nodes"`

	// Membership
	TargetDegree int `mapstructure:"target_degree"`
	MaxDegree    int `mapstructure:"max_degree"`

	// Exit-specific
	AllowedDests     []string `mapstructure:"allowed_dests"`
	MaxFlows         int      `mapstructure:"max_flows"`
	MaxBandwidthMbps int      `mapstructure:"max_bandwidth_mbps"`

	// Monitoring
	MetricsAddr string `mapstructure:"metrics_addr"`
	HealthAddr  string `mapstructure:"health_addr"`
	LogLevel    string `mapstructure:"log_level"`
	LogFile     string `mapstructure:"log_file"`
}

var (
	cfgFile         string
	cfg             ExitConfig
	meshxNode       *node.Node
	artifactWatcher *node.ArtifactWatcher
	logger          *zap.Logger
	reloadChan      = make(chan os.Signal, 1)
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "meshx-exit",
		Short: "MESHX Exit Node",
		Long:  "Run a MESHX overlay network exit node for egress traffic",
		RunE:  runExit,
	}

	rootCmd.Flags().StringVarP(&cfgFile, "config", "c", "", "Config file (default: /etc/meshx/exit.yaml)")
	rootCmd.Flags().String("listen", "0.0.0.0:4433", "Listen address")
	rootCmd.Flags().String("identity", "/etc/meshx/exit.key", "Identity private key file")
	rootCmd.Flags().String("admin-pub", "/etc/meshx/admin.pub", "Admin public key file")
	rootCmd.Flags().String("metrics", "127.0.0.1:9090", "Metrics HTTP address (localhost only)")
	rootCmd.Flags().String("health", "127.0.0.1:9091", "Health HTTP address (localhost only)")
	rootCmd.Flags().String("log-level", "info", "Log level (debug, info, warn, error)")
	rootCmd.Flags().StringSlice("seeds", []string{}, "Seed node endpoints")
	rootCmd.Flags().StringSlice("allowed-dests", []string{"*"}, "Allowed destination patterns")
	rootCmd.Flags().Int("max-flows", 10000, "Maximum concurrent flows")

	viper.BindPFlag("listen_addr", rootCmd.Flags().Lookup("listen"))
	viper.BindPFlag("identity_key", rootCmd.Flags().Lookup("identity"))
	viper.BindPFlag("admin_pub_key", rootCmd.Flags().Lookup("admin-pub"))
	viper.BindPFlag("metrics_addr", rootCmd.Flags().Lookup("metrics"))
	viper.BindPFlag("health_addr", rootCmd.Flags().Lookup("health"))
	viper.BindPFlag("log_level", rootCmd.Flags().Lookup("log-level"))
	viper.BindPFlag("seed_nodes", rootCmd.Flags().Lookup("seeds"))
	viper.BindPFlag("allowed_dests", rootCmd.Flags().Lookup("allowed-dests"))
	viper.BindPFlag("max_flows", rootCmd.Flags().Lookup("max-flows"))

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runExit(cmd *cobra.Command, args []string) error {
	// Load config
	if err := loadConfig(); err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Setup logger
	var err error
	logger, err = setupLogger(cfg.LogLevel, cfg.LogFile)
	if err != nil {
		return fmt.Errorf("failed to setup logger: %w", err)
	}
	defer logger.Sync()

	logger.Info("Starting MESHX Exit Node",
		zap.String("listen", cfg.ListenAddr),
		zap.Int("target_degree", cfg.TargetDegree),
		zap.Int("max_degree", cfg.MaxDegree),
		zap.Int("max_flows", cfg.MaxFlows),
		zap.Strings("allowed_dests", cfg.AllowedDests),
	)

	// Load identity key
	identityKey, err := loadIdentityKey(cfg.IdentityKeyFile)
	if err != nil {
		return fmt.Errorf("failed to load identity key: %w", err)
	}

	nodeID := crypto.DeriveNodeID(identityKey.PublicKey)
	logger.Info("Node identity",
		zap.String("node_id", hex.EncodeToString(nodeID[:])),
	)

	// Load admin public key (optional)
	var adminPubKey *core.AdminPublicKey
	if cfg.AdminPubKeyFile != "" {
		adminPubKey, err = loadAdminPublicKey(cfg.AdminPubKeyFile, logger)
		if err != nil {
			logger.Warn("Failed to load admin public key, continuing without admin support",
				zap.Error(err))
		} else {
			logger.Info("Admin support enabled",
				zap.String("algorithm", adminPubKey.Algorithm().String()),
				zap.String("key_id", adminPubKey.KeyID().String()))
		}
	}

	// Parse seed nodes
	seedDescriptors, err := parseSeedNodes(cfg.SeedNodes)
	if err != nil {
		return fmt.Errorf("failed to parse seed nodes: %w", err)
	}

	// Convert admin public key to internal type
	var internalAdminKey *adminkey.AdminPublicKey
	if adminPubKey != nil {
		internalAdminKey, err = adminkey.NewAdminPublicKeyFromBytes(adminPubKey.Bytes())
		if err != nil {
			return fmt.Errorf("failed to convert admin public key: %w", err)
		}
	}

	// Create node
	nodeConfig := &node.Config{
		IdentityKey:    identityKey,
		Role:           node.NodeRoleExit,
		AdminPublicKey: internalAdminKey,
		ListenAddr:     cfg.ListenAddr,
		TargetDegree:   cfg.TargetDegree,
		MaxDegree:      cfg.MaxDegree,
		SeedNodes:      seedDescriptors,
		Logger:         logger,
	}

	meshxNode, err = node.New(nodeConfig)
	if err != nil {
		return fmt.Errorf("failed to create node: %w", err)
	}

	// Start monitoring endpoints
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go startMetricsServer(ctx, cfg.MetricsAddr)
	go startHealthServer(ctx, cfg.HealthAddr)

	// Start node
	if err := meshxNode.Start(); err != nil {
		return fmt.Errorf("failed to start node: %w", err)
	}

	// Start artifact watcher for Manager sync support
	var watcherCancel context.CancelFunc
	watcherCtx, watcherCancel := context.WithCancel(ctx)
	artifactWatcher, err = node.NewArtifactWatcher(meshxNode, node.ArtifactWatcherConfig{
		Logger: logger,
	})
	if err != nil {
		logger.Warn("Failed to create artifact watcher, sync via Manager will not work",
			zap.Error(err))
	} else {
		go func() {
			if err := artifactWatcher.Start(watcherCtx); err != nil && err != context.Canceled {
				logger.Error("Artifact watcher error", zap.Error(err))
			}
		}()
		logger.Info("Artifact watcher started",
			zap.String("watch_dir", "/var/lib/meshx/artifacts/pending"))
	}

	// Setup signal handling
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	signal.Notify(reloadChan, syscall.SIGHUP)

	logger.Info("Exit node running")

	// Wait for shutdown or reload signal
	for {
		sig := <-sigChan
		switch sig {
		case syscall.SIGHUP:
			logger.Info("Received SIGHUP, reloading configuration")
			if err := handleReload(); err != nil {
				logger.Error("Config reload failed", zap.Error(err))
			} else {
				logger.Info("Config reloaded successfully")
			}
		case syscall.SIGINT, syscall.SIGTERM:
			logger.Info("Received shutdown signal, stopping...")
			// Stop artifact watcher first
			if watcherCancel != nil {
				watcherCancel()
			}
			cancel()
			if err := meshxNode.Stop(); err != nil {
				logger.Error("Error during shutdown", zap.Error(err))
			}
			logger.Info("Shutdown complete")
			return nil
		}
	}
}

func loadConfig() error {
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else {
		viper.SetConfigName("exit")
		viper.AddConfigPath("/etc/meshx")
		viper.AddConfigPath("$HOME/.meshx")
		viper.AddConfigPath(".")
	}

	// Set defaults
	viper.SetDefault("target_degree", 8)
	viper.SetDefault("max_degree", 16)
	viper.SetDefault("max_flows", 10000)
	viper.SetDefault("max_bandwidth_mbps", 1000)
	viper.SetDefault("log_level", "info")
	viper.SetDefault("allowed_dests", []string{"*"})

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return err
		}
		// Config file not found, use defaults
	}

	if err := viper.Unmarshal(&cfg); err != nil {
		return err
	}

	// Handle 'seeds' as alias for 'seed_nodes' (YAML compatibility)
	// This fixes the config parsing bug where YAML uses 'seeds:' but struct expects 'seed_nodes'
	if len(cfg.SeedNodes) == 0 {
		if seeds := viper.GetStringSlice("seeds"); len(seeds) > 0 {
			cfg.SeedNodes = seeds
		}
	}

	// Debug: Log loaded seeds for troubleshooting
	if len(cfg.SeedNodes) > 0 {
		fmt.Printf("Loaded %d seed node(s) from config:\n", len(cfg.SeedNodes))
		for i, seed := range cfg.SeedNodes {
			fmt.Printf("  [%d] %s\n", i, seed)
		}
	} else {
		fmt.Println("Note: No seed nodes configured (exit nodes can bootstrap standalone)")
	}

	return nil
}

func setupLogger(level, logFile string) (*zap.Logger, error) {
	// Parse log level
	var zapLevel zapcore.Level
	if err := zapLevel.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("invalid log level: %s", level)
	}

	// Configure encoder
	encoderConfig := zapcore.EncoderConfig{
		TimeKey:        "ts",
		LevelKey:       "level",
		NameKey:        "logger",
		CallerKey:      "caller",
		MessageKey:     "msg",
		StacktraceKey:  "stacktrace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.StringDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	var writeSyncer zapcore.WriteSyncer
	if logFile != "" {
		// Use lumberjack for log rotation
		writeSyncer = zapcore.AddSync(&lumberjack.Logger{
			Filename:   logFile,
			MaxSize:    100, // megabytes
			MaxBackups: 10,
			MaxAge:     30, // days
			Compress:   true,
		})
	} else {
		writeSyncer = zapcore.AddSync(os.Stdout)
	}

	core := zapcore.NewCore(
		zapcore.NewJSONEncoder(encoderConfig),
		writeSyncer,
		zapLevel,
	)

	return zap.New(core, zap.AddCaller()), nil
}

func loadIdentityKey(path string) (*crypto.IdentityKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		// If key doesn't exist, generate a new one
		if os.IsNotExist(err) {
			logger.Info("Identity key not found, generating new key", zap.String("path", path))
			key, err := crypto.GenerateIdentityKey()
			if err != nil {
				return nil, fmt.Errorf("failed to generate key: %w", err)
			}

			if err := os.WriteFile(path, key.PrivateKey, 0600); err != nil {
				return nil, fmt.Errorf("failed to save key: %w", err)
			}

			return key, nil
		}
		return nil, err
	}

	if len(data) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("invalid key size: %d", len(data))
	}

	privKey := ed25519.PrivateKey(data)
	pubKey := privKey.Public().(ed25519.PublicKey)

	return &crypto.IdentityKey{
		PrivateKey: privKey,
		PublicKey:  pubKey,
	}, nil
}

func loadAdminPublicKey(path string, logger *zap.Logger) (*core.AdminPublicKey, error) {
	logger.Info("Loading admin public key",
		zap.String("path", path))

	// Step 1: Read file
	data, err := os.ReadFile(path)
	if err != nil {
		logger.Error("Failed to read admin public key file",
			zap.String("path", path),
			zap.Error(err))
		return nil, err
	}
	logger.Debug("Read admin public key file",
		zap.Int("raw_size", len(data)))

	// Step 2: Trim whitespace (handles trailing newline from echo command)
	data = bytes.TrimSpace(data)
	logger.Debug("Trimmed whitespace from admin key data",
		zap.Int("trimmed_size", len(data)))

	// Step 3: Check if hex-encoded
	hexEncoded := isHexEncoded(data)
	logger.Debug("Checked hex encoding",
		zap.Bool("is_hex_encoded", hexEncoded))

	// Step 4: Decode hex if needed
	if hexEncoded {
		decoded, err := hex.DecodeString(string(data))
		if err != nil {
			logger.Error("Failed to decode hex admin key",
				zap.Int("hex_length", len(data)),
				zap.Error(err))
			return nil, fmt.Errorf("failed to decode hex admin key: %w", err)
		}
		logger.Debug("Decoded hex admin key",
			zap.Int("hex_length", len(data)),
			zap.Int("decoded_length", len(decoded)))
		data = decoded
	}

	// Step 5: Detect algorithm by key size
	var algorithm core.KeyAlgorithm
	var algorithmName string
	switch len(data) {
	case 32: // Ed25519
		algorithm = core.KeyAlgorithmEd25519
		algorithmName = "Ed25519"
		logger.Info("Detected Ed25519 admin key",
			zap.Int("key_size", len(data)))
	case 65: // ECDSA-P256 uncompressed (0x04 prefix)
		algorithm = core.KeyAlgorithmECDSA_P256
		algorithmName = "ECDSA-P256"
		if data[0] != 0x04 {
			logger.Error("Invalid ECDSA-P256 key format: missing 0x04 prefix",
				zap.Uint8("first_byte", data[0]))
			return nil, fmt.Errorf("invalid ECDSA-P256 key format: expected 0x04 prefix, got 0x%02x", data[0])
		}
		logger.Info("Detected ECDSA-P256 admin key",
			zap.Int("key_size", len(data)))
	default:
		logger.Error("Invalid admin public key size",
			zap.Int("size", len(data)),
			zap.String("expected", "32 (Ed25519) or 65 (ECDSA-P256)"))
		return nil, fmt.Errorf("invalid admin public key size: %d bytes (expected 32 for Ed25519 or 65 for ECDSA-P256)", len(data))
	}

	// Step 6: Create AdminPublicKey with detected algorithm
	adminKey, err := core.NewAdminPublicKey(data, algorithm)
	if err != nil {
		logger.Error("Failed to create admin public key",
			zap.String("algorithm", algorithmName),
			zap.Error(err))
		return nil, err
	}

	logger.Info("Successfully loaded admin public key",
		zap.String("algorithm", algorithmName),
		zap.String("key_id", adminKey.KeyID().String()))

	return adminKey, nil
}

// isHexEncoded checks if all bytes are valid hex characters (0-9, a-f, A-F)
func isHexEncoded(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	for _, b := range data {
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
			return false
		}
	}
	return true
}

func parseSeedNodes(seeds []string) ([]bootstrap.SeedDescriptor, error) {
	return node.ParseSeedNodes(seeds)
}

func startMetricsServer(ctx context.Context, addr string) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())

	server := &http.Server{
		Addr:    addr,
		Handler: mux,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdownCtx)
	}()

	logger.Info("Metrics server listening", zap.String("addr", addr))
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("Metrics server failed", zap.Error(err))
	}
}

func startHealthServer(ctx context.Context, addr string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/ready", handleReady)
	mux.HandleFunc("/stats", handleStats)

	server := &http.Server{
		Addr:    addr,
		Handler: mux,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdownCtx)
	}()

	logger.Info("Health server listening", zap.String("addr", addr))
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("Health server failed", zap.Error(err))
	}
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	if meshxNode == nil {
		http.Error(w, "node not initialized", http.StatusServiceUnavailable)
		return
	}

	health := meshxNode.GetHealth()

	w.Header().Set("Content-Type", "application/json")
	if health.Status == "healthy" {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusServiceUnavailable)
	}

	json.NewEncoder(w).Encode(health)
}

func handleReady(w http.ResponseWriter, r *http.Request) {
	if meshxNode == nil {
		http.Error(w, "node not initialized", http.StatusServiceUnavailable)
		return
	}

	health := meshxNode.GetHealth()

	if health.Status == "healthy" || health.Status == "degraded" {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ready\n"))
	} else {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
	}
}

func handleStats(w http.ResponseWriter, r *http.Request) {
	if meshxNode == nil {
		http.Error(w, "node not initialized", http.StatusServiceUnavailable)
		return
	}

	stats := meshxNode.GetStats()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

func handleReload() error {
	// Reload configuration
	if err := loadConfig(); err != nil {
		return fmt.Errorf("failed to reload config: %w", err)
	}

	// TODO: Apply config changes to running node
	// For now, just log the reload
	logger.Info("Configuration reloaded (dynamic reconfiguration not yet implemented)")

	return nil
}
