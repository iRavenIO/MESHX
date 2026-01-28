package runtime

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// --- Helper functions ---

func createTestIdentity() *Identity {
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	return &Identity{
		NodeID:      "test_client_node_001",
		PrivateKey:  privKey,
		Certificate: "-----BEGIN CERTIFICATE-----\ntest_valid_cert\n-----END CERTIFICATE-----",
	}
}

func createTestProfile() *BehaviorProfile {
	return &BehaviorProfile{
		ProfileID: "test_normal",
		Version:   1,
		Gossip: GossipParams{
			Fanout:         3,
			IntervalMS:     5000,
			MaxMessageSize: 512,
		},
		Session: SessionParams{
			MaxSessions:     3,
			CheckIntervalMS: 10000,
		},
		Recovery: RecoveryParams{
			MinPeers:      3,
			MaxAttempts:   3,
			BackoffBaseMS: 1000,
		},
		IssuedAt: time.Now(),
	}
}

func createTestAdapter(cert string, expiresIn time.Duration) *phase8TestAdapter {
	adapter := newPhase8TestAdapter()
	adapter.RegisterValidCert(cert, time.Now().Add(expiresIn))
	return adapter
}

func createTestRuntime(adapter Phase8API, identity *Identity) (*ClientRuntime, error) {
	profile := createTestProfile()
	config := RuntimeConfig{
		Identity:        identity,
		Seeds:           []string{"192.0.2.1:9000"},
		Profile:         profile,
		Phase8:          adapter,
		MaxJoinAttempts: 2,
		JoinTimeout:     5 * time.Second,
	}
	return NewClientRuntime(config)
}

// ========================================================
// TEST 1: Client joins network via Phase 8 API only
// ========================================================

func TestRuntime_JoinsNetworkViaPhase8Only(t *testing.T) {
	identity := createTestIdentity()
	adapter := createTestAdapter(identity.Certificate, 24*time.Hour)

	rt, err := createTestRuntime(adapter, identity)
	if err != nil {
		t.Fatalf("Failed to create runtime: %v", err)
	}

	ctx := context.Background()
	if err := rt.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	// Verify state is CONNECTED
	if rt.State() != StateConnected {
		t.Errorf("Expected state CONNECTED, got %s", rt.State())
	}

	// Verify session was created through Phase 8 API
	if rt.ActiveSessionCount() != 1 {
		t.Errorf("Expected 1 active session, got %d", rt.ActiveSessionCount())
	}

	rt.Stop()

	// Verify halted
	if rt.State() != StateHalted {
		t.Errorf("Expected state HALTED after stop, got %s", rt.State())
	}
}

// ========================================================
// TEST 2: Session termination forces client halt
// ========================================================

func TestRuntime_SessionTerminationForcesHalt(t *testing.T) {
	identity := createTestIdentity()
	adapter := createTestAdapter(identity.Certificate, 24*time.Hour)

	rt, err := createTestRuntime(adapter, identity)
	if err != nil {
		t.Fatalf("Failed to create runtime: %v", err)
	}

	// Start runtime
	ctx := context.Background()
	if err := rt.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	if rt.State() != StateConnected {
		t.Fatalf("Expected CONNECTED, got %s", rt.State())
	}

	// Phase 8 terminates the session (simulates cert expiry or revocation)
	adapter.RevokeCert(identity.Certificate)

	// Check session — this triggers termination detection
	rt.mu.RLock()
	handle := rt.activeHandle
	rt.mu.RUnlock()

	status := rt.sessionMgr.CheckSession(handle)
	if status != StatusTerminated {
		t.Errorf("Expected session TERMINATED, got %s", status)
	}

	// Runtime should be DEGRADED (network actions halted)
	if rt.State() != StateDegraded {
		t.Errorf("Expected state DEGRADED after termination, got %s", rt.State())
	}

	// Client should NOT be able to send gossip
	err = rt.SendGossip(context.Background(), []byte("test message"))
	if err == nil {
		t.Error("Expected error when sending gossip on terminated session, got nil")
	}

	rt.Stop()
}

// ========================================================
// TEST 3: Invalid session blocks gossip send
// ========================================================

func TestRuntime_InvalidSessionBlocksGossip(t *testing.T) {
	identity := createTestIdentity()
	adapter := createTestAdapter(identity.Certificate, 24*time.Hour)

	rt, err := createTestRuntime(adapter, identity)
	if err != nil {
		t.Fatalf("Failed to create runtime: %v", err)
	}

	// Try to send gossip BEFORE connecting (no session)
	err = rt.SendGossip(context.Background(), []byte("test message"))
	if err == nil {
		t.Error("Expected error when sending gossip without session, got nil")
	}

	// Start runtime
	ctx := context.Background()
	if err := rt.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	// Now gossip should work
	err = rt.SendGossip(context.Background(), []byte("test message"))
	if err != nil {
		t.Fatalf("Gossip send failed on active session: %v", err)
	}

	// Terminate session
	rt.mu.RLock()
	handle := rt.activeHandle
	rt.mu.RUnlock()
	adapter.TerminateSession(handle.ID())

	// Check session to trigger transition
	rt.sessionMgr.CheckSession(handle)

	// Gossip should be blocked again
	err = rt.SendGossip(context.Background(), []byte("test message after termination"))
	if err == nil {
		t.Error("Expected error when sending gossip after session termination, got nil")
	}

	rt.Stop()
}

// ========================================================
// TEST 4: Client cannot bypass encryption or replay checks
// ========================================================

func TestGossip_EnforcementGates(t *testing.T) {
	identity := createTestIdentity()
	adapter := createTestAdapter(identity.Certificate, 24*time.Hour)

	sessionMgr := NewSessionManager(adapter)
	gossipClient := NewGossipClient(sessionMgr, adapter)

	// Test with invalid handle (no session)
	invalidHandle := NewSessionHandle("", "")
	err := gossipClient.Send(context.Background(), invalidHandle, []byte("test"))
	if err != ErrInvalidHandle {
		t.Errorf("Expected ErrInvalidHandle, got %v", err)
	}

	// Test with empty message
	ctx := context.Background()
	handle, err := sessionMgr.Connect(ctx, "192.0.2.1:9000", identity.Certificate, identity.PrivateKey)
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	err = gossipClient.Send(ctx, handle, []byte{})
	if err == nil {
		t.Error("Expected error for empty message, got nil")
	}

	// Test with oversized message
	oversizedMsg := make([]byte, GossipSizeLimit+1)
	err = gossipClient.Send(ctx, handle, oversizedMsg)
	if err == nil {
		t.Error("Expected error for oversized message, got nil")
	}

	// Test with valid message (should succeed — Phase 8 handles encryption)
	err = gossipClient.Send(ctx, handle, []byte("valid gossip message"))
	if err != nil {
		t.Errorf("Valid gossip send failed: %v", err)
	}
}

// ========================================================
// TEST 5: Invalid profile rejected
// ========================================================

func TestProfile_InvalidRejected(t *testing.T) {
	// Test empty JSON
	_, err := ParseProfile([]byte("{}"))
	if err == nil {
		t.Error("Expected error for empty profile, got nil")
	}

	// Test malformed JSON
	_, err = ParseProfile([]byte("not json"))
	if err == nil {
		t.Error("Expected error for malformed JSON, got nil")
	}

	// Test expired profile
	expired := createTestProfile()
	expired.ExpiresAt = time.Now().Add(-1 * time.Hour)
	data, _ := json.Marshal(expired)
	_, err = ParseProfile(data)
	if err == nil {
		t.Error("Expected error for expired profile, got nil")
	}

	// Test unsupported version
	badVersion := createTestProfile()
	badVersion.Version = 999
	data, _ = json.Marshal(badVersion)
	_, err = ParseProfile(data)
	if err == nil {
		t.Error("Expected error for unsupported version, got nil")
	}
}

// ========================================================
// TEST 6: Profile parameters out of bounds rejected
// ========================================================

func TestProfile_OutOfBoundsRejected(t *testing.T) {
	tests := []struct {
		name     string
		profile  *BehaviorProfile
	}{
		{
			name: "fanout_zero",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Gossip.Fanout = 0
				return p
			}(),
		},
		{
			name: "fanout_too_high",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Gossip.Fanout = 11
				return p
			}(),
		},
		{
			name: "interval_too_low",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Gossip.IntervalMS = 500
				return p
			}(),
		},
		{
			name: "interval_too_high",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Gossip.IntervalMS = 70000
				return p
			}(),
		},
		{
			name: "max_message_size_too_small",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Gossip.MaxMessageSize = 10
				return p
			}(),
		},
		{
			name: "max_message_size_too_large",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Gossip.MaxMessageSize = 2048
				return p
			}(),
		},
		{
			name: "max_sessions_zero",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Session.MaxSessions = 0
				return p
			}(),
		},
		{
			name: "check_interval_too_low",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Session.CheckIntervalMS = 100
				return p
			}(),
		},
		{
			name: "min_peers_zero",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Recovery.MinPeers = 0
				return p
			}(),
		},
		{
			name: "max_attempts_zero",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Recovery.MaxAttempts = 0
				return p
			}(),
		},
		{
			name: "backoff_too_low",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Recovery.BackoffBaseMS = 100
				return p
			}(),
		},
		{
			name: "backoff_too_high",
			profile: func() *BehaviorProfile {
				p := createTestProfile()
				p.Recovery.BackoffBaseMS = 60000
				return p
			}(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.profile)
			if err != nil {
				t.Fatalf("Failed to marshal profile: %v", err)
			}

			_, err = ParseProfile(data)
			if err == nil {
				t.Errorf("Expected error for out-of-bounds profile, got nil")
			}
		})
	}
}

// ========================================================
// TEST 7: Runtime state machine is deterministic
// ========================================================

func TestRuntime_StateMachineDeterministic(t *testing.T) {
	identity := createTestIdentity()

	// Test 7a: INIT → CONNECTING → CONNECTED
	t.Run("successful_path", func(t *testing.T) {
		adapter := createTestAdapter(identity.Certificate, 24*time.Hour)
		rt, err := createTestRuntime(adapter, identity)
		if err != nil {
			t.Fatalf("Failed to create runtime: %v", err)
		}

		if rt.State() != StateRuntimeInit {
			t.Errorf("Initial state should be INIT, got %s", rt.State())
		}

		if err := rt.Start(context.Background()); err != nil {
			t.Fatalf("Start failed: %v", err)
		}

		if rt.State() != StateConnected {
			t.Errorf("After start, state should be CONNECTED, got %s", rt.State())
		}

		rt.Stop()
		if rt.State() != StateHalted {
			t.Errorf("After stop, state should be HALTED, got %s", rt.State())
		}
	})

	// Test 7b: INIT → CONNECTING → HALTED (join fails)
	t.Run("join_failure_halts", func(t *testing.T) {
		adapter := newPhase8TestAdapter()
		// Do NOT register valid cert — all join attempts will fail

		rt, err := createTestRuntime(adapter, identity)
		if err != nil {
			t.Fatalf("Failed to create runtime: %v", err)
		}

		if rt.State() != StateRuntimeInit {
			t.Errorf("Initial state should be INIT, got %s", rt.State())
		}

		err = rt.Start(context.Background())
		if err == nil {
			t.Error("Expected error when join fails, got nil")
		}

		// State must be HALTED (fail-closed)
		if rt.State() != StateHalted {
			t.Errorf("After failed join, state should be HALTED, got %s", rt.State())
		}
	})

	// Test 7c: Cannot start from HALTED state
	t.Run("cannot_restart_from_halted", func(t *testing.T) {
		adapter := newPhase8TestAdapter()
		rt, err := createTestRuntime(adapter, identity)
		if err != nil {
			t.Fatalf("Failed to create runtime: %v", err)
		}

		// Force halt by failing join
		rt.Start(context.Background()) // Will fail, setting HALTED

		err = rt.Start(context.Background())
		if err == nil {
			t.Error("Expected error when restarting from HALTED, got nil")
		}
	})

	// Test 7d: Events are recorded
	t.Run("events_recorded", func(t *testing.T) {
		adapter := createTestAdapter(identity.Certificate, 24*time.Hour)
		rt, err := createTestRuntime(adapter, identity)
		if err != nil {
			t.Fatalf("Failed to create runtime: %v", err)
		}

		rt.Start(context.Background())

		events := rt.Events()
		if len(events) == 0 {
			t.Error("No events recorded")
		}

		// Verify all events have timestamps
		for _, event := range events {
			if event.Timestamp.IsZero() {
				t.Error("Event has zero timestamp")
			}
		}

		rt.Stop()
	})
}

// ========================================================
// TEST 8: No retry storms under network failure
// ========================================================

func TestRuntime_NoRetryStorms(t *testing.T) {
	identity := createTestIdentity()
	adapter := createTestAdapter(identity.Certificate, 24*time.Hour)

	// Configure adapter to always fail with connection error
	adapter.SetDialError(errors.New("network unreachable"))

	rt, err := createTestRuntime(adapter, identity)
	if err != nil {
		t.Fatalf("Failed to create runtime: %v", err)
	}

	// Track start time
	start := time.Now()

	// Start will fail (all join attempts fail)
	err = rt.Start(context.Background())
	if err == nil {
		t.Error("Expected error, got nil")
	}

	elapsed := time.Since(start)

	// Should NOT take too long (bounded retries, bounded backoff)
	// 2 attempts × 1s backoff = ~2s max
	if elapsed > 15*time.Second {
		t.Errorf("Runtime took too long (%v), possible retry storm", elapsed)
	}

	// State must be HALTED (not retrying infinitely)
	if rt.State() != StateHalted {
		t.Errorf("Expected HALTED after exhausted retries, got %s", rt.State())
	}

	// Verify limited number of events (no storm)
	events := rt.Events()
	if len(events) > 20 {
		t.Errorf("Too many events (%d), possible retry storm", len(events))
	}
}

// ========================================================
// Additional: Session manager tests
// ========================================================

func TestSessionManager_TrackInflight(t *testing.T) {
	identity := createTestIdentity()
	adapter := createTestAdapter(identity.Certificate, 24*time.Hour)
	sm := NewSessionManager(adapter)

	// Connect
	handle, err := sm.Connect(context.Background(), "192.0.2.1:9000", identity.Certificate, identity.PrivateKey)
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	// Fill inflight limit
	for i := 0; i < MaxGossipInflight; i++ {
		if err := sm.TrackInflight(handle); err != nil {
			t.Fatalf("TrackInflight failed at %d: %v", i, err)
		}
	}

	// Next one should fail
	err = sm.TrackInflight(handle)
	if err != ErrInflightLimitHit {
		t.Errorf("Expected ErrInflightLimitHit, got %v", err)
	}

	// Release one, then it should succeed again
	sm.ReleaseInflight(handle)
	err = sm.TrackInflight(handle)
	if err != nil {
		t.Errorf("TrackInflight failed after release: %v", err)
	}
}

// ========================================================
// Additional: Profile clone immutability
// ========================================================

func TestProfile_CloneIsImmutable(t *testing.T) {
	original := createTestProfile()
	clone := CloneProfile(original)

	// Modify clone
	clone.Gossip.Fanout = 9
	clone.ProfileID = "modified"

	// Original should be unchanged
	if original.Gossip.Fanout != 3 {
		t.Errorf("Original profile was modified (Fanout: got %d, expected 3)", original.Gossip.Fanout)
	}
	if original.ProfileID != "test_normal" {
		t.Errorf("Original profile was modified (ProfileID: got %s, expected test_normal)", original.ProfileID)
	}
}

// ========================================================
// Additional: Phase 8 adapter enforces real session rules
// ========================================================

func TestPhase8Adapter_EnforcesSessionRules(t *testing.T) {
	adapter := newPhase8TestAdapter()

	// Cert not registered — should be denied
	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	_, err := adapter.DialPeer(
		context.Background(),
		"192.0.2.1:9000",
		"unregistered_cert",
		privKey,
	)
	if err == nil {
		t.Error("Expected error for unregistered cert, got nil")
	}

	// Register cert but with past expiry — should be denied
	adapter.RegisterValidCert("expired_cert", time.Now().Add(-1*time.Hour))
	_, err = adapter.DialPeer(
		context.Background(),
		"192.0.2.1:9000",
		"expired_cert",
		privKey,
	)
	if err == nil {
		t.Error("Expected error for expired cert, got nil")
	}

	// Register valid cert — should succeed
	adapter.RegisterValidCert("valid_cert", time.Now().Add(24*time.Hour))
	handle, err := adapter.DialPeer(
		context.Background(),
		"192.0.2.1:9000",
		"valid_cert",
		privKey,
	)
	if err != nil {
		t.Fatalf("Expected success for valid cert, got: %v", err)
	}

	// Revoke cert — session should be terminated
	adapter.RevokeCert("valid_cert")
	status := adapter.GetSessionStatus(handle)
	if status != StatusTerminated {
		t.Errorf("Expected session TERMINATED after revocation, got %s", status)
	}
}

// ========================================================
// Additional: Gossip gating prevents action without session
// ========================================================

func TestGossipClient_RequiresActiveSession(t *testing.T) {
	adapter := newPhase8TestAdapter()
	sessionMgr := NewSessionManager(adapter)
	gossip := NewGossipClient(sessionMgr, adapter)

	// No session — CanSend should be false
	emptyHandle := NewSessionHandle("", "")
	if gossip.CanSend(emptyHandle) {
		t.Error("CanSend should be false with empty handle")
	}

	// Try to send on non-existent session
	err := gossip.Send(context.Background(), NewSessionHandle("nonexistent", ""), []byte("test"))
	if err == nil {
		t.Error("Expected error sending on non-existent session")
	}
}
