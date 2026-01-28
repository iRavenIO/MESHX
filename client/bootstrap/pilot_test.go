package bootstrap

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/keystore"
)

// TestPilot_3NodeDecryptAndJoin validates the full enrollment lifecycle:
// admin issues bundles → each node decrypts → persists keystore → reloads → joins network.
func TestPilot_3NodeDecryptAndJoin(t *testing.T) {
	passphrase := "pilot-test-passphrase-minimum-16"
	roles := []string{"client", "relay", "exit"}

	// Track admitted nodes
	admittedCerts := make(map[string]bool)
	pilotDialer := func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error {
		admittedCerts[certificate] = true
		return nil
	}

	for i, role := range roles {
		t.Run(fmt.Sprintf("node_%s", role), func(t *testing.T) {
			tmpDir := t.TempDir()

			// Generate node identity
			_, privKey, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatalf("keygen: %v", err)
			}

			salt := make([]byte, 32)
			rand.Read(salt)
			iterations := 100000

			encrypted := encryptTestKey(t, privKey, passphrase, salt, iterations)
			cert := fmt.Sprintf("-----BEGIN CERTIFICATE-----\nrole:%s:node%d\n-----END CERTIFICATE-----", role, i)

			bundle := &EnrollmentBundle{
				Version: 1,
				Identity: IdentityPayload{
					NodeID:               fmt.Sprintf("pilot_node_%d", i),
					Certificate:          cert,
					PrivateKeyEncrypted:  encrypted,
					EncryptionSalt:       base64.StdEncoding.EncodeToString(salt),
					EncryptionIterations: iterations,
				},
				Seeds: []string{"192.0.2.1:9000"},
			}

			// Step 1: Decrypt private key from bundle
			decrypted, err := decryptBundlePrivateKey(bundle, passphrase)
			if err != nil {
				t.Fatalf("decrypt failed: %v", err)
			}
			if string(decrypted) != string(privKey) {
				t.Fatal("decrypted key does not match original")
			}

			// Step 2: Persist to keystore
			keystorePath := filepath.Join(tmpDir, fmt.Sprintf("keystore_%d.json", i))
			if err := keystore.EncryptAndStore(
				passphrase,
				iterations,
				decrypted,
				cert,
				bundle.Identity.NodeID,
				keystorePath,
			); err != nil {
				t.Fatalf("keystore store failed: %v", err)
			}

			// Step 3: Reload from keystore
			identity, err := keystore.DecryptAndLoad(keystorePath, passphrase)
			if err != nil {
				t.Fatalf("keystore load failed: %v", err)
			}
			if string(identity.PrivateKey) != string(privKey) {
				t.Fatal("keystore roundtrip: key mismatch")
			}
			if identity.Certificate != cert {
				t.Fatal("keystore roundtrip: cert mismatch")
			}

			// Step 4: Join network via stub dialer
			err = ConnectToSeeds(bundle.Seeds, identity, pilotDialer)
			if err != nil {
				t.Fatalf("join failed: %v", err)
			}
		})
	}

	// Verify all 3 nodes were admitted
	if len(admittedCerts) != 3 {
		t.Errorf("expected 3 admitted certs, got %d", len(admittedCerts))
	}
}

// TestPilot_GuardDeniesUnknownNode validates that an unenrolled node cannot join.
func TestPilot_GuardDeniesUnknownNode(t *testing.T) {
	passphrase := "pilot-guard-test-passphrase-16ch"

	// Known certs — only these are admitted by the guard
	knownCerts := map[string]bool{
		"known_cert_data": true,
	}

	guardDialer := func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error {
		if knownCerts[certificate] {
			return nil
		}
		return fmt.Errorf("session guard denied")
	}

	// Create bundle for UNKNOWN node
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	salt := make([]byte, 32)
	rand.Read(salt)
	encrypted := encryptTestKey(t, privKey, passphrase, salt, 100000)

	bundle := &EnrollmentBundle{
		Version: 1,
		Identity: IdentityPayload{
			NodeID:               "unknown_node",
			Certificate:          "unknown_cert_not_in_guard",
			PrivateKeyEncrypted:  encrypted,
			EncryptionSalt:       base64.StdEncoding.EncodeToString(salt),
			EncryptionIterations: 100000,
		},
		Seeds: []string{"192.0.2.1:9000"},
	}

	// Decrypt succeeds (bundle is validly encrypted)
	decrypted, err := decryptBundlePrivateKey(bundle, passphrase)
	if err != nil {
		t.Fatalf("decrypt should succeed for valid bundle: %v", err)
	}

	identity := &keystore.DecryptedIdentity{
		PrivateKey:  decrypted,
		Certificate: bundle.Identity.Certificate,
		NodeID:      bundle.Identity.NodeID,
	}

	// Join must fail — guard denies unknown cert
	err = ConnectToSeeds(bundle.Seeds, identity, guardDialer)
	if err == nil {
		t.Fatal("expected join failure for unknown node, got nil")
	}
	t.Logf("correctly rejected: %v", err)

	// Verify the node that IS known can join
	knownBundle := &EnrollmentBundle{
		Version: 1,
		Identity: IdentityPayload{
			NodeID:               "known_node",
			Certificate:          "known_cert_data",
			PrivateKeyEncrypted:  encrypted, // reuse encrypted key (not important for this test)
			EncryptionSalt:       base64.StdEncoding.EncodeToString(salt),
			EncryptionIterations: 100000,
		},
		Seeds: []string{"192.0.2.1:9000"},
	}
	_ = knownBundle

	knownIdentity := &keystore.DecryptedIdentity{
		PrivateKey:  decrypted,
		Certificate: "known_cert_data",
		NodeID:      "known_node",
	}

	err = ConnectToSeeds([]string{"192.0.2.1:9000"}, knownIdentity, guardDialer)
	if err != nil {
		t.Fatalf("known node should be admitted, got: %v", err)
	}
}

// TestPilot_DecryptKeystoreRoundtrip validates decrypt → persist → reload for a single node.
func TestPilot_DecryptKeystoreRoundtrip(t *testing.T) {
	passphrase := "roundtrip-test-passphrase-16chr"

	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}

	salt := make([]byte, 32)
	rand.Read(salt)
	iterations := 100000

	encrypted := encryptTestKey(t, privKey, passphrase, salt, iterations)
	cert := "-----BEGIN CERTIFICATE-----\nroundtrip_test\n-----END CERTIFICATE-----"

	bundle := &EnrollmentBundle{
		Version: 1,
		Identity: IdentityPayload{
			NodeID:               "roundtrip_node",
			Certificate:          cert,
			PrivateKeyEncrypted:  encrypted,
			EncryptionSalt:       base64.StdEncoding.EncodeToString(salt),
			EncryptionIterations: iterations,
		},
		Seeds: []string{"192.0.2.1:9000"},
	}

	// Decrypt
	decrypted, err := decryptBundlePrivateKey(bundle, passphrase)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}

	// Persist
	tmpDir := t.TempDir()
	keystorePath := filepath.Join(tmpDir, "roundtrip.json")
	if err := keystore.EncryptAndStore(passphrase, iterations, decrypted, cert, "roundtrip_node", keystorePath); err != nil {
		t.Fatalf("persist: %v", err)
	}

	// Reload
	loaded, err := keystore.DecryptAndLoad(keystorePath, passphrase)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}

	// Verify complete roundtrip
	if string(loaded.PrivateKey) != string(privKey) {
		t.Error("roundtrip: private key mismatch")
	}
	if loaded.Certificate != cert {
		t.Error("roundtrip: certificate mismatch")
	}
	if loaded.NodeID != "roundtrip_node" {
		t.Error("roundtrip: nodeID mismatch")
	}

	// Verify loaded key can sign and original key can verify
	message := []byte("test message for roundtrip verification")
	sig := ed25519.Sign(loaded.PrivateKey, message)
	pubKey := loaded.PrivateKey.Public().(ed25519.PublicKey)
	if !ed25519.Verify(pubKey, message, sig) {
		t.Error("roundtrip: signature verification failed")
	}

	// Cross-verify: original key's public matches loaded key's public
	origPub := privKey.Public().(ed25519.PublicKey)
	if string(origPub) != string(pubKey) {
		t.Error("roundtrip: public key mismatch between original and loaded")
	}

	t.Logf("roundtrip verified: decrypt → keystore → reload → sign/verify (elapsed: immediate)")
}

// TestPilot_JoinBudgetExhaustion validates deterministic budget behavior under load.
func TestPilot_JoinBudgetExhaustion(t *testing.T) {
	seeds := []string{"192.0.2.1:9000", "192.0.2.2:9000", "192.0.2.3:9000", "192.0.2.4:9000"}
	attemptLog := make([]string, 0, maxTotalAttempts)

	dialer := func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error {
		attemptLog = append(attemptLog, endpoint)
		return fmt.Errorf("all seeds unreachable")
	}

	identity := makeTestIdentity()
	start := time.Now()
	err := ConnectToSeeds(seeds, identity, dialer)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected ErrJoinExhausted")
	}
	if len(attemptLog) != maxTotalAttempts {
		t.Errorf("expected %d attempts, got %d: %v", maxTotalAttempts, len(attemptLog), attemptLog)
	}

	// With test overrides (100ms timeout, 1ms backoff), total should be well under 2s
	if elapsed > 2*time.Second {
		t.Errorf("budget exhaustion took too long: %v", elapsed)
	}
	t.Logf("budget exhausted in %d attempts, %v", len(attemptLog), elapsed)
}
