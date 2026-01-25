package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/iRavenIO/MESHX/internal/common"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

type ExitConfig struct {
	ListenAddr   string   `mapstructure:"listen_addr"`
	IdentityKey  string   `mapstructure:"identity_key"`
	AdminPubKey  string   `mapstructure:"admin_pub_key"`
	MetricsAddr  string   `mapstructure:"metrics_addr"`
	AllowedDests []string `mapstructure:"allowed_dests"`
	MaxFlows     int      `mapstructure:"max_flows"`
}

var (
	cfgFile string
	cfg     ExitConfig
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "exit",
		Short: "MESHX Exit Node",
		Long:  "Run a MESHX overlay network exit node for egress traffic",
		RunE:  runExit,
	}

	rootCmd.Flags().StringVarP(&cfgFile, "config", "c", "", "Config file (default: exit.yaml)")
	rootCmd.Flags().String("listen", "0.0.0.0:4433", "Listen address")
	rootCmd.Flags().String("identity", "exit.key", "Identity private key file")
	rootCmd.Flags().String("admin-pub", "admin.key.pub", "Admin public key file")
	rootCmd.Flags().String("metrics", "0.0.0.0:9090", "Metrics HTTP address")
	rootCmd.Flags().StringSlice("allowed-dests", []string{"*"}, "Allowed destination patterns")
	rootCmd.Flags().Int("max-flows", 10000, "Maximum concurrent flows")

	viper.BindPFlag("listen_addr", rootCmd.Flags().Lookup("listen"))
	viper.BindPFlag("identity_key", rootCmd.Flags().Lookup("identity"))
	viper.BindPFlag("admin_pub_key", rootCmd.Flags().Lookup("admin-pub"))
	viper.BindPFlag("metrics_addr", rootCmd.Flags().Lookup("metrics"))
	viper.BindPFlag("allowed_dests", rootCmd.Flags().Lookup("allowed-dests"))
	viper.BindPFlag("max_flows", rootCmd.Flags().Lookup("max-flows"))

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runExit(cmd *cobra.Command, args []string) error {
	// Load config
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else {
		viper.SetConfigName("exit")
		viper.AddConfigPath(".")
		viper.AddConfigPath("/etc/meshx")
	}

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return fmt.Errorf("failed to read config: %w", err)
		}
	}

	if err := viper.Unmarshal(&cfg); err != nil {
		return fmt.Errorf("failed to parse config: %w", err)
	}

	// Setup logger
	logger, err := common.NewLogger("info")
	if err != nil {
		return fmt.Errorf("failed to create logger: %w", err)
	}
	defer logger.Sync()

	logger.Info("Starting MESHX Exit Node",
		zap.String("listen", cfg.ListenAddr),
		zap.Int("max_flows", cfg.MaxFlows),
		zap.Strings("allowed_dests", cfg.AllowedDests),
	)

	// Load identity key
	identityKey, err := loadIdentityKey(cfg.IdentityKey)
	if err != nil {
		return fmt.Errorf("failed to load identity key: %w", err)
	}

	nodeID := crypto.DeriveNodeID(identityKey.PublicKey)
	logger.Info("Node identity",
		zap.String("node_id", hex.EncodeToString(nodeID[:])),
	)

	// Setup metrics
	go func() {
		http.Handle("/metrics", promhttp.Handler())
		logger.Info("Metrics server listening", zap.String("addr", cfg.MetricsAddr))
		if err := http.ListenAndServe(cfg.MetricsAddr, nil); err != nil {
			logger.Error("Metrics server failed", zap.Error(err))
		}
	}()

	logger.Info("Exit node running (minimal implementation)")
	logger.Info("Full networking features coming soon...")

	// Wait for shutdown signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	logger.Info("Shutting down...")
	logger.Info("Shutdown complete")
	return nil
}

func loadIdentityKey(path string) (*crypto.IdentityKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		// If key doesn't exist, generate a new one
		if os.IsNotExist(err) {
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
