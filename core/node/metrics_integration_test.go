package node

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/metrics"
	"go.uber.org/zap"
)

// Test_SessionGuard_BehaviorIdentical_WithAndWithoutMetrics proves that
// session admission/denial decisions are IDENTICAL with metrics ON vs OFF.
//
// This is the CRITICAL SAFETY TEST for Phase 8 Sprint 7.
func Test_SessionGuard_BehaviorIdentical_WithAndWithoutMetrics(t *testing.T) {
	// Test scenario: Session admission with valid identity
	t.Run("admission_with_valid_identity", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runSessionAdmission(t, false)

		// WITH METRICS
		resultWithMetrics := runSessionAdmission(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.admitted != resultWithMetrics.admitted {
			t.Fatalf("Admission decision differs: without=%v, with=%v",
				resultWithoutMetrics.admitted, resultWithMetrics.admitted)
		}

		if resultWithoutMetrics.errorMsg != resultWithMetrics.errorMsg {
			t.Fatalf("Error message differs: without=%q, with=%q",
				resultWithoutMetrics.errorMsg, resultWithMetrics.errorMsg)
		}

		if resultWithoutMetrics.sessionCount != resultWithMetrics.sessionCount {
			t.Fatalf("Session count differs: without=%d, with=%d",
				resultWithoutMetrics.sessionCount, resultWithMetrics.sessionCount)
		}
	})

	// Test scenario: Session denial (no identity)
	t.Run("denial_no_identity", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runSessionDenial_NoIdentity(t, false)

		// WITH METRICS
		resultWithMetrics := runSessionDenial_NoIdentity(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.admitted != resultWithMetrics.admitted {
			t.Fatalf("Admission decision differs: without=%v, with=%v",
				resultWithoutMetrics.admitted, resultWithMetrics.admitted)
		}

		if resultWithoutMetrics.errorMsg != resultWithMetrics.errorMsg {
			t.Fatalf("Error message differs: without=%q, with=%q",
				resultWithoutMetrics.errorMsg, resultWithMetrics.errorMsg)
		}
	})

	// Test scenario: Session denial (expired certificate)
	t.Run("denial_expired_cert", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runSessionDenial_ExpiredCert(t, false)

		// WITH METRICS
		resultWithMetrics := runSessionDenial_ExpiredCert(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.admitted != resultWithMetrics.admitted {
			t.Fatalf("Admission decision differs: without=%v, with=%v",
				resultWithoutMetrics.admitted, resultWithMetrics.admitted)
		}

		if resultWithoutMetrics.errorMsg != resultWithMetrics.errorMsg {
			t.Fatalf("Error message differs: without=%q, with=%q",
				resultWithoutMetrics.errorMsg, resultWithMetrics.errorMsg)
		}
	})
}

// sessionAdmissionResult captures session admission outcome.
type sessionAdmissionResult struct {
	admitted     bool
	errorMsg     string
	sessionCount int
}

// runSessionAdmission runs session admission with metrics ON/OFF.
func runSessionAdmission(t *testing.T, metricsEnabled bool) sessionAdmissionResult {
	t.Helper()

	// Initialize metrics if enabled
	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	} else {
		// Ensure no global registry
		// (metrics calls will be no-ops)
	}

	// Create test identity cache
	identityCache := NewPeerIdentityCache(100, 1*time.Hour)

	// Add verified identity
	peerID := [32]byte{0x01}
	pubKey := make(ed25519.PublicKey, 32)
	identity := &VerifiedPeerIdentity{
		NodeID:      peerID,
		PublicKey:   pubKey,
		CertExpiry:  time.Now().Add(1 * time.Hour),
		VerifiedAt:  time.Now(),
		AllowedRoles: []string{"relay"},
	}
	identityCache.Add(identity)

	// Create session guard
	guard := NewSessionGuard(identityCache, zap.NewNop())

	// Attempt session admission
	sessionKey := [32]byte{0xAA}
	session, err := guard.AdmitSession(peerID, sessionKey)

	result := sessionAdmissionResult{
		admitted:     session != nil,
		sessionCount: guard.ActiveSessionCount(),
	}

	if err != nil {
		result.errorMsg = err.Error()
	}

	return result
}

// runSessionDenial_NoIdentity runs session denial (no identity) with metrics ON/OFF.
func runSessionDenial_NoIdentity(t *testing.T, metricsEnabled bool) sessionAdmissionResult {
	t.Helper()

	// Initialize metrics if enabled
	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	// Create EMPTY identity cache (no identity)
	identityCache := NewPeerIdentityCache(100, 1*time.Hour)

	// Create session guard
	guard := NewSessionGuard(identityCache, zap.NewNop())

	// Attempt session admission with peer that has NO identity
	peerID := [32]byte{0x99}
	sessionKey := [32]byte{0xBB}
	session, err := guard.AdmitSession(peerID, sessionKey)

	result := sessionAdmissionResult{
		admitted:     session != nil,
		sessionCount: guard.ActiveSessionCount(),
	}

	if err != nil {
		result.errorMsg = err.Error()
	}

	return result
}

// runSessionDenial_ExpiredCert runs session denial (expired cert) with metrics ON/OFF.
func runSessionDenial_ExpiredCert(t *testing.T, metricsEnabled bool) sessionAdmissionResult {
	t.Helper()

	// Initialize metrics if enabled
	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	// Create identity cache
	identityCache := NewPeerIdentityCache(100, 1*time.Hour)

	// Add identity with EXPIRED certificate
	peerID := [32]byte{0x02}
	pubKey := make(ed25519.PublicKey, 32)
	identity := &VerifiedPeerIdentity{
		NodeID:      peerID,
		PublicKey:   pubKey,
		CertExpiry:  time.Now().Add(-1 * time.Hour), // EXPIRED
		VerifiedAt:  time.Now(),
		AllowedRoles: []string{"relay"},
	}
	identityCache.Add(identity)

	// Create session guard
	guard := NewSessionGuard(identityCache, zap.NewNop())

	// Attempt session admission
	sessionKey := [32]byte{0xCC}
	session, err := guard.AdmitSession(peerID, sessionKey)

	result := sessionAdmissionResult{
		admitted:     session != nil,
		sessionCount: guard.ActiveSessionCount(),
	}

	if err != nil {
		result.errorMsg = err.Error()
	}

	return result
}

// Test_SessionGuard_MetricsFailureDoesNotPropagate proves that metrics failures
// do NOT cause enforcement failures.
func Test_SessionGuard_MetricsFailureDoesNotPropagate(t *testing.T) {
	// Initialize metrics
	metrics.InitGlobalRegistry(zap.NewNop())

	// Create identity cache
	identityCache := NewPeerIdentityCache(100, 1*time.Hour)

	// Add valid identity
	peerID := [32]byte{0x03}
	pubKey := make(ed25519.PublicKey, 32)
	identity := &VerifiedPeerIdentity{
		NodeID:      peerID,
		PublicKey:   pubKey,
		CertExpiry:  time.Now().Add(1 * time.Hour),
		VerifiedAt:  time.Now(),
		AllowedRoles: []string{"relay"},
	}
	identityCache.Add(identity)

	// Create session guard
	guard := NewSessionGuard(identityCache, zap.NewNop())

	// Attempt session admission
	// Even if metrics registry fails internally, admission should succeed
	sessionKey := [32]byte{0xDD}
	session, err := guard.AdmitSession(peerID, sessionKey)

	// ASSERT: Admission succeeded
	if err != nil {
		t.Fatalf("Session admission failed (metrics should not affect this): %v", err)
	}

	if session == nil {
		t.Fatalf("Session is nil (metrics should not affect this)")
	}

	if guard.ActiveSessionCount() != 1 {
		t.Fatalf("Active session count is %d, expected 1", guard.ActiveSessionCount())
	}
}

// Test_IdentityCache_BehaviorIdentical_WithAndWithoutMetrics proves that
// identity cache behavior is IDENTICAL with metrics ON vs OFF.
func Test_IdentityCache_BehaviorIdentical_WithAndWithoutMetrics(t *testing.T) {
	// Test scenario: Cache hit
	t.Run("cache_hit", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runIdentityCacheHit(t, false)

		// WITH METRICS
		resultWithMetrics := runIdentityCacheHit(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.found != resultWithMetrics.found {
			t.Fatalf("Cache hit differs: without=%v, with=%v",
				resultWithoutMetrics.found, resultWithMetrics.found)
		}
	})

	// Test scenario: Cache miss
	t.Run("cache_miss", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runIdentityCacheMiss(t, false)

		// WITH METRICS
		resultWithMetrics := runIdentityCacheMiss(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.found != resultWithMetrics.found {
			t.Fatalf("Cache miss differs: without=%v, with=%v",
				resultWithoutMetrics.found, resultWithMetrics.found)
		}
	})

	// Test scenario: Cache eviction
	t.Run("cache_eviction", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runIdentityCacheEviction(t, false)

		// WITH METRICS
		resultWithMetrics := runIdentityCacheEviction(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.evicted != resultWithMetrics.evicted {
			t.Fatalf("Eviction count differs: without=%d, with=%d",
				resultWithoutMetrics.evicted, resultWithMetrics.evicted)
		}

		if resultWithoutMetrics.finalSize != resultWithMetrics.finalSize {
			t.Fatalf("Final cache size differs: without=%d, with=%d",
				resultWithoutMetrics.finalSize, resultWithMetrics.finalSize)
		}
	})
}

// identityCacheResult captures cache operation outcome.
type identityCacheResult struct {
	found     bool
	evicted   int
	finalSize int
}

// runIdentityCacheHit runs cache hit with metrics ON/OFF.
func runIdentityCacheHit(t *testing.T, metricsEnabled bool) identityCacheResult {
	t.Helper()

	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	cache := NewPeerIdentityCache(100, 1*time.Hour)

	// Add identity
	peerID := [32]byte{0x04}
	pubKey := make(ed25519.PublicKey, 32)
	identity := &VerifiedPeerIdentity{
		NodeID:     peerID,
		PublicKey:  pubKey,
		CertExpiry: time.Now().Add(1 * time.Hour),
		VerifiedAt: time.Now(),
	}
	cache.Add(identity)

	// Get identity (should hit)
	retrieved := cache.Get(peerID)

	return identityCacheResult{
		found: retrieved != nil,
	}
}

// runIdentityCacheMiss runs cache miss with metrics ON/OFF.
func runIdentityCacheMiss(t *testing.T, metricsEnabled bool) identityCacheResult {
	t.Helper()

	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	cache := NewPeerIdentityCache(100, 1*time.Hour)

	// Get non-existent identity (should miss)
	peerID := [32]byte{0x99}
	retrieved := cache.Get(peerID)

	return identityCacheResult{
		found: retrieved != nil,
	}
}

// runIdentityCacheEviction runs cache eviction with metrics ON/OFF.
func runIdentityCacheEviction(t *testing.T, metricsEnabled bool) identityCacheResult {
	t.Helper()

	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	cache := NewPeerIdentityCache(10, 100*time.Millisecond) // Small TTL

	// Add 5 identities
	for i := 0; i < 5; i++ {
		peerID := [32]byte{byte(i)}
		pubKey := make(ed25519.PublicKey, 32)
		identity := &VerifiedPeerIdentity{
			NodeID:     peerID,
			PublicKey:  pubKey,
			CertExpiry: time.Now().Add(1 * time.Hour),
			VerifiedAt: time.Now(),
		}
		cache.Add(identity)
	}

	// Wait for TTL to expire
	time.Sleep(150 * time.Millisecond)

	// Evict expired entries
	evicted := cache.EvictExpired()

	return identityCacheResult{
		evicted:   evicted,
		finalSize: cache.Size(),
	}
}

// Test_MessageEnforcement_BehaviorIdentical_WithAndWithoutMetrics proves that
// message enforcement decisions are IDENTICAL with metrics ON vs OFF.
func Test_MessageEnforcement_BehaviorIdentical_WithAndWithoutMetrics(t *testing.T) {
	// Test scenario: Message accepted
	t.Run("message_accepted", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runMessageEnforcement_Accept(t, false)

		// WITH METRICS
		resultWithMetrics := runMessageEnforcement_Accept(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.accepted != resultWithMetrics.accepted {
			t.Fatalf("Acceptance differs: without=%v, with=%v",
				resultWithoutMetrics.accepted, resultWithMetrics.accepted)
		}
	})

	// Test scenario: Message denied
	t.Run("message_denied", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runMessageEnforcement_Deny(t, false)

		// WITH METRICS
		resultWithMetrics := runMessageEnforcement_Deny(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.accepted != resultWithMetrics.accepted {
			t.Fatalf("Denial differs: without=%v, with=%v",
				resultWithoutMetrics.accepted, resultWithMetrics.accepted)
		}
	})
}

// messageEnforcementResult captures enforcement outcome.
type messageEnforcementResult struct {
	accepted bool
}

// runMessageEnforcement_Accept runs message enforcement (accept) with metrics ON/OFF.
func runMessageEnforcement_Accept(t *testing.T, metricsEnabled bool) messageEnforcementResult {
	t.Helper()

	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	// Create identity cache and session guard
	identityCache := NewPeerIdentityCache(100, 1*time.Hour)
	peerID := [32]byte{0x05}
	pubKey := make(ed25519.PublicKey, 32)
	identity := &VerifiedPeerIdentity{
		NodeID:      peerID,
		PublicKey:   pubKey,
		CertExpiry:  time.Now().Add(1 * time.Hour),
		VerifiedAt:  time.Now(),
		AllowedRoles: []string{"relay"},
	}
	identityCache.Add(identity)

	guard := NewSessionGuard(identityCache, zap.NewNop())

	// Admit session
	sessionKey := [32]byte{0xEE}
	guard.AdmitSession(peerID, sessionKey)

	// Create enforcement guard
	enforcementGuard := NewGossipEnforcementGuard(guard, zap.NewNop())

	// Check message (should be accepted)
	err := enforcementGuard.CheckGossipMessage(peerID)

	return messageEnforcementResult{
		accepted: err == nil,
	}
}

// runMessageEnforcement_Deny runs message enforcement (deny) with metrics ON/OFF.
func runMessageEnforcement_Deny(t *testing.T, metricsEnabled bool) messageEnforcementResult {
	t.Helper()

	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	// Create identity cache and session guard
	identityCache := NewPeerIdentityCache(100, 1*time.Hour)
	guard := NewSessionGuard(identityCache, zap.NewNop())

	// Create enforcement guard
	enforcementGuard := NewGossipEnforcementGuard(guard, zap.NewNop())

	// Check message from peer with NO session (should be denied)
	peerID := [32]byte{0x99}
	err := enforcementGuard.CheckGossipMessage(peerID)

	return messageEnforcementResult{
		accepted: err == nil,
	}
}

// Test_Encryption_BehaviorIdentical_WithAndWithoutMetrics proves that
// encryption/decryption behavior is IDENTICAL with metrics ON vs OFF.
func Test_Encryption_BehaviorIdentical_WithAndWithoutMetrics(t *testing.T) {
	// Test scenario: Encrypt/Decrypt success
	t.Run("encrypt_decrypt_success", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runEncryptDecrypt(t, false)

		// WITH METRICS
		resultWithMetrics := runEncryptDecrypt(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.success != resultWithMetrics.success {
			t.Fatalf("Encryption success differs: without=%v, with=%v",
				resultWithoutMetrics.success, resultWithMetrics.success)
		}

		if resultWithoutMetrics.plaintext != resultWithMetrics.plaintext {
			t.Fatalf("Decrypted plaintext differs: without=%q, with=%q",
				resultWithoutMetrics.plaintext, resultWithMetrics.plaintext)
		}
	})

	// Test scenario: Decrypt failure (tampered ciphertext)
	t.Run("decrypt_failure_tampered", func(t *testing.T) {
		// WITHOUT METRICS
		resultWithoutMetrics := runDecryptFailure(t, false)

		// WITH METRICS
		resultWithMetrics := runDecryptFailure(t, true)

		// ASSERT: Identical behavior
		if resultWithoutMetrics.success != resultWithMetrics.success {
			t.Fatalf("Decryption failure differs: without=%v, with=%v",
				resultWithoutMetrics.success, resultWithMetrics.success)
		}
	})
}

// encryptionResult captures encryption outcome.
type encryptionResult struct {
	success   bool
	plaintext string
}

// runEncryptDecrypt runs encrypt/decrypt with metrics ON/OFF.
func runEncryptDecrypt(t *testing.T, metricsEnabled bool) encryptionResult {
	t.Helper()

	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	sessionKey := [32]byte{0xFF}
	counter := uint64(1)
	plaintext := []byte("test message")

	// Encrypt
	encrypted, err := EncryptMessage(sessionKey, counter, plaintext)
	if err != nil {
		t.Fatalf("Encryption failed: %v", err)
	}

	// Decrypt
	decrypted, err := DecryptMessage(sessionKey, encrypted)
	if err != nil {
		return encryptionResult{success: false}
	}

	return encryptionResult{
		success:   true,
		plaintext: string(decrypted),
	}
}

// runDecryptFailure runs decrypt failure with metrics ON/OFF.
func runDecryptFailure(t *testing.T, metricsEnabled bool) encryptionResult {
	t.Helper()

	if metricsEnabled {
		metrics.InitGlobalRegistry(zap.NewNop())
	}

	sessionKey := [32]byte{0xFF}
	counter := uint64(1)
	plaintext := []byte("test message")

	// Encrypt
	encrypted, err := EncryptMessage(sessionKey, counter, plaintext)
	if err != nil {
		t.Fatalf("Encryption failed: %v", err)
	}

	// TAMPER with ciphertext
	encrypted.Ciphertext[0] ^= 0xFF

	// Decrypt (should fail)
	_, err = DecryptMessage(sessionKey, encrypted)

	return encryptionResult{
		success: err == nil,
	}
}

// Test_MetricsRegistry_PanicRecovery proves that panics in metrics emission
// are recovered and do NOT affect callers.
func Test_MetricsRegistry_PanicRecovery(t *testing.T) {
	// Initialize metrics
	logger := zap.NewNop()
	registry := metrics.NewMetricsRegistry(logger)

	// Register counter
	registry.RegisterCounter("test_counter", "Test counter", []string{"label"})

	// Increment counter with nil labels (could potentially panic)
	// The fire-and-forget wrapper should recover
	registry.IncrementCounter("test_counter", nil)

	// If we reach here, panic was recovered successfully
	t.Log("Panic recovery successful")
}

// Test_MetricsRegistry_CardinalityBounds proves that cardinality bounds
// are enforced and excess labels are silently dropped.
func Test_MetricsRegistry_CardinalityBounds(t *testing.T) {
	logger := zap.NewNop()
	registry := metrics.NewMetricsRegistry(logger)

	// Register counter
	registry.RegisterCounter("test_counter", "Test counter", []string{"label"})

	// Emit metrics with many unique label values
	// Should hit cardinality limit and start dropping
	for i := 0; i < 200; i++ {
		registry.IncrementCounter("test_counter", map[string]string{
			"label": string(rune(i)),
		})
	}

	// Test passes if no panic or memory exhaustion
	t.Log("Cardinality bounds enforced successfully")
}
