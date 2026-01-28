package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/keystore"
)

func init() {
	// Override timing vars for test speed.
	backoffSchedule = []time.Duration{1 * time.Millisecond, 1 * time.Millisecond}
	perAttemptTimeout = 100 * time.Millisecond
}

// stubDialer returns a DialFunc that succeeds only for seeds in allowedSeeds.
func stubDialer(allowedSeeds map[string]bool) DialFunc {
	return func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error {
		if allowedSeeds[endpoint] {
			return nil
		}
		return fmt.Errorf("connection refused: %s", endpoint)
	}
}

// timeoutDialer returns a DialFunc that always blocks until context timeout.
func timeoutDialer() DialFunc {
	return func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error {
		<-ctx.Done()
		return ctx.Err()
	}
}

func makeTestIdentity() *keystore.DecryptedIdentity {
	return &keystore.DecryptedIdentity{
		PrivateKey:  make([]byte, 64),
		Certificate: "-----BEGIN CERTIFICATE-----\ntest\n-----END CERTIFICATE-----",
		NodeID:      "test_node_join",
	}
}

func TestConnectToSeeds_FirstSeedSucceeds(t *testing.T) {
	seeds := []string{"192.0.2.1:9000", "192.0.2.2:9000"}
	dialer := stubDialer(map[string]bool{"192.0.2.1:9000": true})
	identity := makeTestIdentity()

	err := ConnectToSeeds(seeds, identity, dialer)
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
}

func TestConnectToSeeds_FirstFailsSecondSucceeds(t *testing.T) {
	seeds := []string{"192.0.2.1:9000", "192.0.2.2:9000"}
	dialer := stubDialer(map[string]bool{"192.0.2.2:9000": true})
	identity := makeTestIdentity()

	err := ConnectToSeeds(seeds, identity, dialer)
	if err != nil {
		t.Fatalf("expected success on second seed, got: %v", err)
	}
}

func TestConnectToSeeds_AllFail(t *testing.T) {
	seeds := []string{"192.0.2.1:9000", "192.0.2.2:9000"}
	dialer := stubDialer(map[string]bool{})
	identity := makeTestIdentity()

	err := ConnectToSeeds(seeds, identity, dialer)
	if err == nil {
		t.Fatal("expected error when all seeds fail, got nil")
	}
	if !errors.Is(err, ErrJoinExhausted) {
		t.Errorf("expected ErrJoinExhausted, got: %v", err)
	}
}

func TestConnectToSeeds_BudgetEnforced(t *testing.T) {
	seeds := []string{"192.0.2.1:9000", "192.0.2.2:9000", "192.0.2.3:9000"}
	attemptCount := 0
	dialer := func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error {
		attemptCount++
		return fmt.Errorf("refused")
	}
	identity := makeTestIdentity()

	ConnectToSeeds(seeds, identity, dialer)

	if attemptCount > maxTotalAttempts {
		t.Errorf("exceeded budget: %d attempts (max %d)", attemptCount, maxTotalAttempts)
	}
	if attemptCount != maxTotalAttempts {
		t.Errorf("expected exactly %d attempts, got %d", maxTotalAttempts, attemptCount)
	}
}

func TestConnectToSeeds_TimeoutEnforced(t *testing.T) {
	seeds := []string{"192.0.2.1:9000"}
	deadlineVerified := false
	dialer := func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error {
		if deadline, ok := ctx.Deadline(); ok {
			deadlineVerified = true
			if time.Until(deadline) > 2*perAttemptTimeout {
				t.Errorf("per-attempt deadline too large: %v", time.Until(deadline))
			}
		} else {
			t.Error("context has no deadline — timeout not enforced")
		}
		<-ctx.Done()
		return ctx.Err()
	}
	identity := makeTestIdentity()

	err := ConnectToSeeds(seeds, identity, dialer)
	if err == nil {
		t.Fatal("expected error from timeout dialer")
	}
	if !deadlineVerified {
		t.Error("deadline was never verified")
	}
}

func TestConnectToSeeds_NoSeeds(t *testing.T) {
	dialer := stubDialer(map[string]bool{})
	identity := makeTestIdentity()

	err := ConnectToSeeds([]string{}, identity, dialer)
	if err == nil {
		t.Fatal("expected error for empty seeds, got nil")
	}
}

func TestConnectToSeeds_NoDialer(t *testing.T) {
	seeds := []string{"192.0.2.1:9000"}
	identity := makeTestIdentity()

	err := ConnectToSeeds(seeds, identity, nil)
	if err == nil {
		t.Fatal("expected error for nil dialer, got nil")
	}
	if !errors.Is(err, ErrNoDialer) {
		t.Errorf("expected ErrNoDialer, got: %v", err)
	}
}

func TestConnectToSeeds_NilIdentity(t *testing.T) {
	seeds := []string{"192.0.2.1:9000"}
	dialer := stubDialer(map[string]bool{"192.0.2.1:9000": true})

	err := ConnectToSeeds(seeds, nil, dialer)
	if err == nil {
		t.Fatal("expected error for nil identity, got nil")
	}
}

func TestConnectToSeeds_GuardDenialCountsAsAttempt(t *testing.T) {
	seeds := []string{"192.0.2.1:9000"}
	attemptCount := 0
	dialer := func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error {
		attemptCount++
		return fmt.Errorf("session guard denied")
	}
	identity := makeTestIdentity()

	err := ConnectToSeeds(seeds, identity, dialer)
	if err == nil {
		t.Fatal("expected error when guard denies all, got nil")
	}
	if attemptCount != maxTotalAttempts {
		t.Errorf("guard denial should count as attempt: got %d, expected %d", attemptCount, maxTotalAttempts)
	}
}
