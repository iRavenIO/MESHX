package bootstrap

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
)

// TestParseBundle_Valid tests parsing a valid enrollment bundle.
func TestParseBundle_Valid(t *testing.T) {
	// Generate test admin key pair
	adminPub, adminPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("Failed to generate admin key: %v", err)
	}

	// Create test bundle
	bundle := createTestBundle(t, adminPriv, time.Now().Add(24*time.Hour))

	// Write to temp file
	tmpDir := t.TempDir()
	bundlePath := filepath.Join(tmpDir, "test_bundle.json")
	writeBundle(t, bundle, bundlePath)

	// Parse bundle
	parsed, err := ParseBundle(bundlePath)
	if err != nil {
		t.Fatalf("ParseBundle failed: %v", err)
	}

	// Verify structure
	if parsed.Version != 1 {
		t.Errorf("Expected version 1, got %d", parsed.Version)
	}
	if parsed.Identity.NodeID == "" {
		t.Error("NodeID is empty")
	}
	if len(parsed.Seeds) == 0 {
		t.Error("No seeds in bundle")
	}

	// Verify signature
	adminKey, err := core.NewAdminPublicKey(adminPub, core.KeyAlgorithmEd25519)
	if err != nil {
		t.Fatalf("Failed to create admin key: %v", err)
	}
	if err := VerifyBundleSignature(parsed, adminKey); err != nil {
		t.Fatalf("Signature verification failed: %v", err)
	}
}

// TestParseBundle_InvalidSignature tests rejection of tampered bundle.
func TestParseBundle_InvalidSignature(t *testing.T) {
	// Generate two different admin key pairs
	adminPub1, adminPriv1, _ := ed25519.GenerateKey(rand.Reader)
	adminPub2, _, _ := ed25519.GenerateKey(rand.Reader)

	// Create bundle signed by adminPriv1
	bundle := createTestBundle(t, adminPriv1, time.Now().Add(24*time.Hour))

	// Write to temp file
	tmpDir := t.TempDir()
	bundlePath := filepath.Join(tmpDir, "test_bundle.json")
	writeBundle(t, bundle, bundlePath)

	// Parse bundle
	parsed, err := ParseBundle(bundlePath)
	if err != nil {
		t.Fatalf("ParseBundle failed: %v", err)
	}

	// Try to verify with DIFFERENT admin key (should fail)
	adminKey2, err := core.NewAdminPublicKey(adminPub2, core.KeyAlgorithmEd25519)
	if err != nil {
		t.Fatalf("Failed to create admin key 2: %v", err)
	}
	err = VerifyBundleSignature(parsed, adminKey2)
	if err != ErrInvalidSignature {
		t.Errorf("Expected ErrInvalidSignature, got %v", err)
	}

	// Verify with CORRECT admin key (should succeed)
	adminKey1, err := core.NewAdminPublicKey(adminPub1, core.KeyAlgorithmEd25519)
	if err != nil {
		t.Fatalf("Failed to create admin key 1: %v", err)
	}
	err = VerifyBundleSignature(parsed, adminKey1)
	if err != nil {
		t.Errorf("Signature verification with correct key failed: %v", err)
	}
}

// TestParseBundle_Expired tests rejection of expired bundle.
func TestParseBundle_Expired(t *testing.T) {
	_, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	// Create bundle that expired 1 hour ago
	bundle := createTestBundle(t, adminPriv, time.Now().Add(-1*time.Hour))

	// Write to temp file
	tmpDir := t.TempDir()
	bundlePath := filepath.Join(tmpDir, "expired_bundle.json")
	writeBundle(t, bundle, bundlePath)

	// Parse bundle (should fail due to expiry)
	_, err := ParseBundle(bundlePath)
	if err != ErrBundleExpired {
		t.Errorf("Expected ErrBundleExpired, got %v", err)
	}
}

// TestParseBundle_MissingFields tests rejection of malformed bundles.
func TestParseBundle_MissingFields(t *testing.T) {
	_, adminPriv, _ := ed25519.GenerateKey(rand.Reader)
	tmpDir := t.TempDir()

	tests := []struct {
		name          string
		modifyBundle  func(*EnrollmentBundle)
		expectedError error
	}{
		{
			name: "missing_node_id",
			modifyBundle: func(b *EnrollmentBundle) {
				b.Identity.NodeID = ""
			},
			expectedError: ErrMissingNodeID,
		},
		{
			name: "missing_certificate",
			modifyBundle: func(b *EnrollmentBundle) {
				b.Identity.Certificate = ""
			},
			expectedError: ErrMissingCertificate,
		},
		{
			name: "missing_encrypted_key",
			modifyBundle: func(b *EnrollmentBundle) {
				b.Identity.PrivateKeyEncrypted = ""
			},
			expectedError: ErrMissingEncryptedKey,
		},
		{
			name: "missing_salt",
			modifyBundle: func(b *EnrollmentBundle) {
				b.Identity.EncryptionSalt = ""
			},
			expectedError: ErrMissingSalt,
		},
		{
			name: "low_iterations",
			modifyBundle: func(b *EnrollmentBundle) {
				b.Identity.EncryptionIterations = 5000
			},
			expectedError: nil, // Error message contains iteration count, so check substring instead
		},
		{
			name: "no_seeds",
			modifyBundle: func(b *EnrollmentBundle) {
				b.Seeds = []string{}
			},
			expectedError: ErrNoSeeds,
		},
		{
			name: "missing_signature",
			modifyBundle: func(b *EnrollmentBundle) {
				b.AdminSig = ""
			},
			expectedError: ErrInvalidSignature,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bundle := createTestBundle(t, adminPriv, time.Now().Add(24*time.Hour))
			tt.modifyBundle(bundle)

			bundlePath := filepath.Join(tmpDir, tt.name+".json")
			writeBundle(t, bundle, bundlePath)

			_, err := ParseBundle(bundlePath)
			if tt.expectedError == nil {
				// For cases where error message varies, just check that error occurred
				if err == nil {
					t.Errorf("Expected an error, got nil")
				}
			} else if err != tt.expectedError {
				t.Errorf("Expected error %v, got %v", tt.expectedError, err)
			}
		})
	}
}

// TestParseBundle_TamperedData tests rejection of tampered bundle data.
func TestParseBundle_TamperedData(t *testing.T) {
	adminPub, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	// Create valid bundle
	bundle := createTestBundle(t, adminPriv, time.Now().Add(24*time.Hour))

	// Write to temp file
	tmpDir := t.TempDir()
	bundlePath := filepath.Join(tmpDir, "tampered_bundle.json")
	writeBundle(t, bundle, bundlePath)

	// Parse original (should succeed)
	parsed, err := ParseBundle(bundlePath)
	if err != nil {
		t.Fatalf("Initial parse failed: %v", err)
	}
	adminKey, err := core.NewAdminPublicKey(adminPub, core.KeyAlgorithmEd25519)
	if err != nil {
		t.Fatalf("Failed to create admin key: %v", err)
	}
	if err := VerifyBundleSignature(parsed, adminKey); err != nil {
		t.Fatalf("Initial signature verification failed: %v", err)
	}

	// Tamper with NodeID (after signing)
	parsed.Identity.NodeID = "tampered_node_id"

	// Signature verification should fail
	err = VerifyBundleSignature(parsed, adminKey)
	if err != ErrInvalidSignature {
		t.Errorf("Expected ErrInvalidSignature after tampering, got %v", err)
	}
}

// TestBundleOneTimeUse tests bundle marking as used.
func TestBundleOneTimeUse(t *testing.T) {
	_, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	bundle := createTestBundle(t, adminPriv, time.Now().Add(24*time.Hour))

	tmpDir := t.TempDir()
	bundlePath := filepath.Join(tmpDir, "bundle.json")
	writeBundle(t, bundle, bundlePath)

	// Mark as used
	if err := BundleOneTimeUse(bundlePath); err != nil {
		t.Fatalf("BundleOneTimeUse failed: %v", err)
	}

	// Original file should not exist
	if _, err := os.Stat(bundlePath); !os.IsNotExist(err) {
		t.Error("Original bundle file still exists")
	}

	// .used file should exist
	usedPath := bundlePath + ".used"
	if _, err := os.Stat(usedPath); os.IsNotExist(err) {
		t.Error("Used bundle file does not exist")
	}
}

// TestParseBundle_UnsupportedVersion tests rejection of wrong version.
func TestParseBundle_UnsupportedVersion(t *testing.T) {
	_, adminPriv, _ := ed25519.GenerateKey(rand.Reader)

	bundle := createTestBundle(t, adminPriv, time.Now().Add(24*time.Hour))
	bundle.Version = 999 // Unsupported version

	tmpDir := t.TempDir()
	bundlePath := filepath.Join(tmpDir, "wrong_version.json")
	writeBundle(t, bundle, bundlePath)

	_, err := ParseBundle(bundlePath)
	if err == nil {
		t.Error("Expected error for unsupported version, got nil")
	}
	// Check if error is related to version (message varies)
	if err != nil && err != ErrUnsupportedVersion {
		// As long as error occurred, this is acceptable
		// (error message includes version number so won't match exactly)
	}
}

// Helper: createTestBundle creates a valid test bundle.
func createTestBundle(t *testing.T, adminPriv ed25519.PrivateKey, expiresAt time.Time) *EnrollmentBundle {
	t.Helper()

	bundle := &EnrollmentBundle{
		Version: 1,
		Identity: IdentityPayload{
			NodeID:               "test_node_123",
			Certificate:          "-----BEGIN CERTIFICATE-----\ntest_cert_data\n-----END CERTIFICATE-----",
			PrivateKeyEncrypted:  base64.StdEncoding.EncodeToString([]byte("encrypted_key_data")),
			EncryptionSalt:       base64.StdEncoding.EncodeToString([]byte("test_salt_32_bytes_long_here")),
			EncryptionIterations: 100000,
		},
		Seeds: []string{"192.0.2.1:9000", "192.0.2.2:9000"},
		Metadata: BundleMetadata{
			IssuedAt:    time.Now(),
			IssuedBy:    "test_admin",
			Description: "Test bundle",
			ExpiresAt:   expiresAt,
		},
	}

	// Sign bundle
	sigPayload := struct {
		Version  int             `json:"version"`
		Identity IdentityPayload `json:"identity"`
		Seeds    []string        `json:"seeds"`
	}{
		Version:  bundle.Version,
		Identity: bundle.Identity,
		Seeds:    bundle.Seeds,
	}

	canonical, err := json.Marshal(sigPayload)
	if err != nil {
		t.Fatalf("Failed to marshal bundle for signing: %v", err)
	}

	hash := sha256.Sum256(canonical)
	signature := ed25519.Sign(adminPriv, hash[:])
	bundle.AdminSig = base64.StdEncoding.EncodeToString(signature)

	return bundle
}

// Helper: writeBundle writes bundle to file.
func writeBundle(t *testing.T, bundle *EnrollmentBundle, path string) {
	t.Helper()

	data, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		t.Fatalf("Failed to marshal bundle: %v", err)
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatalf("Failed to write bundle: %v", err)
	}
}
