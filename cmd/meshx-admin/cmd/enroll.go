package cmd

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/spf13/cobra"
)

var enrollCmd = &cobra.Command{
	Use:   "enroll",
	Short: "Manage node enrollment and membership certificates",
	Long: `Issue membership certificates and enrollment bundles for new nodes.

This is the secure enrollment mechanism for Phase 8:
  • Admin generates node identity keys
  • Admin signs membership certificate
  • Admin creates encrypted enrollment bundle
  • Node operator receives bundle via secure out-of-band channel
  • Node cannot join network without valid certificate

All certificates are time-bounded and admin-signed.`,
}

var enrollIssueCmd = &cobra.Command{
	Use:   "issue",
	Short: "Issue a new node enrollment bundle",
	Long: `Generate a complete enrollment bundle for a new node.

This command:
  1. Generates a new Ed25519 keypair for the node
  2. Creates an admin-signed membership certificate
  3. Packages everything into an encrypted enrollment bundle
  4. Outputs the bundle file for secure delivery to node operator

The bundle file is encrypted with a passphrase and can be safely
transported over insecure channels.

Required flags:
  --node-id: Unique identifier for the node (e.g., "client-iran-001")
  --allowed-roles: Comma-separated roles (client, relay, exit)
  --platform: Node platform (mobile, desktop, server)
  --duration: Certificate validity duration (e.g., 90d, 180d, 365d)
  --passphrase: Passphrase for encrypting bundle (min 12 chars)
  --admin-key: Path to admin Ed25519 private key
  --seed-nodes: Comma-separated seed node addresses (e.g., "seed1.example.com:9000")

Optional flags:
  --region: Region code (e.g., IR, US, DE)
  --output: Output bundle filename (default: <node-id>-bundle.json)

Example:
  meshx-admin enroll issue \
    --node-id client-iran-001 \
    --allowed-roles client \
    --platform mobile \
    --duration 90d \
    --passphrase "secure-passphrase-for-node-001" \
    --admin-key ~/.meshx/admin.key \
    --seed-nodes "seed1.example.com:9000,seed2.example.com:9000" \
    --region IR \
    --output client-iran-001-bundle.json`,
	RunE: runEnrollIssue,
}

var (
	// enroll issue flags
	enrollNodeID      string
	enrollAllowedRoles string
	enrollPlatform     string
	enrollDuration     string
	enrollPassphrase   string
	enrollAdminKey     string
	enrollSeedNodes    string
	enrollRegion       string
	enrollOutput       string
)

func init() {
	// enroll issue
	enrollIssueCmd.Flags().StringVar(&enrollNodeID, "node-id", "", "Node identifier (required)")
	enrollIssueCmd.Flags().StringVar(&enrollAllowedRoles, "allowed-roles", "", "Comma-separated roles: client, relay, exit (required)")
	enrollIssueCmd.Flags().StringVar(&enrollPlatform, "platform", "", "Platform: mobile, desktop, server (required)")
	enrollIssueCmd.Flags().StringVar(&enrollDuration, "duration", "", "Certificate validity (e.g., 90d, 180d) (required)")
	enrollIssueCmd.Flags().StringVar(&enrollPassphrase, "passphrase", "", "Bundle encryption passphrase (min 12 chars) (required)")
	enrollIssueCmd.Flags().StringVar(&enrollAdminKey, "admin-key", "", "Path to admin private key (required)")
	enrollIssueCmd.Flags().StringVar(&enrollSeedNodes, "seed-nodes", "", "Comma-separated seed node addresses (required)")
	enrollIssueCmd.Flags().StringVar(&enrollRegion, "region", "", "Region code (optional)")
	enrollIssueCmd.Flags().StringVar(&enrollOutput, "output", "", "Output bundle filename (default: <node-id>-bundle.json)")

	enrollIssueCmd.MarkFlagRequired("node-id")
	enrollIssueCmd.MarkFlagRequired("allowed-roles")
	enrollIssueCmd.MarkFlagRequired("platform")
	enrollIssueCmd.MarkFlagRequired("duration")
	enrollIssueCmd.MarkFlagRequired("passphrase")
	enrollIssueCmd.MarkFlagRequired("admin-key")
	enrollIssueCmd.MarkFlagRequired("seed-nodes")

	enrollCmd.AddCommand(enrollIssueCmd)
}

func runEnrollIssue(cmd *cobra.Command, args []string) error {
	printInfo("Generating node enrollment bundle...")

	// Parse duration
	duration, err := parseDuration(enrollDuration)
	if err != nil {
		return fmt.Errorf("invalid duration: %w", err)
	}

	// Parse allowed roles
	roles := strings.Split(enrollAllowedRoles, ",")
	for i, role := range roles {
		roles[i] = strings.TrimSpace(role)
	}

	// Validate roles
	validRoles := map[string]bool{"client": true, "relay": true, "exit": true}
	for _, role := range roles {
		if !validRoles[role] {
			return fmt.Errorf("invalid role: %s (must be client, relay, or exit)", role)
		}
	}

	// Validate platform
	validPlatforms := map[string]bool{"mobile": true, "desktop": true, "server": true}
	if !validPlatforms[enrollPlatform] {
		return fmt.Errorf("invalid platform: %s (must be mobile, desktop, or server)", enrollPlatform)
	}

	// Validate passphrase length
	if len(enrollPassphrase) < 12 {
		return fmt.Errorf("passphrase too short (minimum 12 characters)")
	}

	// Parse seed nodes
	seedNodes := strings.Split(enrollSeedNodes, ",")
	for i, seed := range seedNodes {
		seedNodes[i] = strings.TrimSpace(seed)
	}
	if len(seedNodes) == 0 {
		return fmt.Errorf("at least one seed node required")
	}

	printInfo("Configuration:")
	printInfo("  Node ID: %s", enrollNodeID)
	printInfo("  Allowed roles: %s", strings.Join(roles, ", "))
	printInfo("  Platform: %s", enrollPlatform)
	printInfo("  Duration: %v", duration)
	printInfo("  Region: %s", enrollRegion)
	printInfo("  Seed nodes: %d", len(seedNodes))

	// Load admin key
	adminPrivKey, adminPubKey, err := loadOperatorKey(enrollAdminKey)
	if err != nil {
		return fmt.Errorf("failed to load admin key: %w", err)
	}

	printInfo("Admin public key: %s", hex.EncodeToString(adminPubKey[:8]))

	// Generate node keypair
	printInfo("Generating node Ed25519 keypair...")
	nodePub, nodePriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("failed to generate node keypair: %w", err)
	}

	printInfo("Node public key: %s", hex.EncodeToString(nodePub[:8]))

	// Create membership certificate
	now := time.Now()
	expiresAt := now.Add(duration)

	cert := controlplane.NewMembershipCertificate(
		enrollNodeID,
		nodePub,
		roles,
		enrollPlatform,
		now,
		expiresAt,
	)

	if enrollRegion != "" {
		cert.Region = enrollRegion
	}

	// Sign certificate
	printInfo("Signing membership certificate...")
	if err := controlplane.SignCertificate(cert, adminPrivKey); err != nil {
		return fmt.Errorf("failed to sign certificate: %w", err)
	}

	printSuccess("Membership certificate created and signed")
	printInfo("  Valid from: %s", cert.IssuedAt.Format(time.RFC3339))
	printInfo("  Valid until: %s", cert.ExpiresAt.Format(time.RFC3339))
	printInfo("  Validity: %v", duration)

	// Create bootstrap config
	bootstrap := controlplane.NetworkBootstrap{
		SeedNodes:       seedNodes,
		ProtocolVersion: "1.0",
		AdminPublicKey:  adminPubKey,
	}

	// Set default policies based on platform
	switch enrollPlatform {
	case "mobile":
		bootstrap.DefaultMaxBandwidthMbps = 5
		bootstrap.DefaultChunkSizeKB = 16
	case "desktop":
		bootstrap.DefaultMaxBandwidthMbps = 100
		bootstrap.DefaultChunkSizeKB = 16
	case "server":
		bootstrap.DefaultMaxBandwidthMbps = 1000
		bootstrap.DefaultChunkSizeKB = 32
	}

	// Create bundle payload
	payload := &controlplane.NodeBundlePayload{
		NodePrivateKey: nodePriv,
		NodePublicKey:  nodePub,
		MembershipCert: cert,
		Bootstrap:      bootstrap,
	}

	// Create bundle
	bundle := controlplane.NewNodeBundle(enrollNodeID, enrollPlatform, nodePriv, nodePub, cert, bootstrap)

	// Encrypt bundle
	printInfo("Encrypting bundle with passphrase...")
	if err := bundle.Encrypt(payload, enrollPassphrase); err != nil {
		return fmt.Errorf("failed to encrypt bundle: %w", err)
	}

	printSuccess("Bundle encrypted (Argon2id + XChaCha20-Poly1305)")

	// Determine output filename
	outputFile := enrollOutput
	if outputFile == "" {
		outputFile = fmt.Sprintf("%s-bundle.json", enrollNodeID)
	}

	// Save bundle to file
	printInfo("Saving bundle to: %s", outputFile)
	if err := bundle.SaveToFile(outputFile); err != nil {
		return fmt.Errorf("failed to save bundle: %w", err)
	}

	printSuccess("Enrollment bundle created successfully")
	printInfo("")
	printInfo("Bundle file: %s", outputFile)
	printInfo("Node ID: %s", enrollNodeID)
	printInfo("Node public key fingerprint: %s", hex.EncodeToString(nodePub[:16]))
	printInfo("Certificate expires: %s", cert.ExpiresAt.Format("2006-01-02"))
	printInfo("")
	printWarning("IMPORTANT NEXT STEPS:")
	printInfo("  1. Securely deliver bundle file to node operator")
	printInfo("  2. Provide passphrase via separate secure channel (not with bundle file!)")
	printInfo("  3. Node operator will decrypt bundle and install on node")
	printInfo("  4. Node will join network using certificate")
	printInfo("")
	printInfo("To decrypt bundle (node operator will run):")
	printInfo("  meshx-node init --bundle %s --passphrase <passphrase>", outputFile)

	return nil
}

// parseDuration parses duration strings like "90d", "180d", "1y"
func parseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return 0, fmt.Errorf("invalid duration format")
	}

	// Extract number and unit
	unit := s[len(s)-1:]
	numberStr := s[:len(s)-1]

	var number int
	if _, err := fmt.Sscanf(numberStr, "%d", &number); err != nil {
		return 0, fmt.Errorf("invalid duration number: %w", err)
	}

	switch unit {
	case "d":
		return time.Duration(number) * 24 * time.Hour, nil
	case "h":
		return time.Duration(number) * time.Hour, nil
	case "m":
		return time.Duration(number) * time.Minute, nil
	case "y":
		return time.Duration(number) * 365 * 24 * time.Hour, nil
	default:
		return 0, fmt.Errorf("unknown duration unit: %s (use d, h, m, or y)", unit)
	}
}
