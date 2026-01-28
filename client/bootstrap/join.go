package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/client/keystore"
)

// DialFunc dials a seed endpoint using the runtime's Phase 8 transport.
// It performs identity handshake and waits for SessionGuard admission.
// Returns nil on successful join, error otherwise.
type DialFunc func(ctx context.Context, endpoint string, certificate string, privateKey []byte) error

// Budget constants — not configurable at runtime.
const (
	maxSeedsPerCycle  = 3
	maxTotalAttempts  = 6
)

// perAttemptTimeout is the per-dial deadline. Package-level var so tests can override.
var perAttemptTimeout = 10 * time.Second

// backoffSchedule defines wait durations between rounds.
// Package-level var so tests can override for speed.
var backoffSchedule = []time.Duration{2 * time.Second, 4 * time.Second}

// Sentinel errors.
var (
	ErrNoDialer      = errors.New("no dialer configured")
	ErrJoinExhausted = errors.New("all seed connection attempts exhausted")
)

// ConnectToSeeds attempts to connect to seed endpoints within a bounded budget.
//
// Budget: max 3 seeds per round, max 6 total attempts across all rounds.
// Per-attempt timeout: 10s. Backoff between rounds: [2s, 4s].
// Fail-closed: any handshake or guard failure stops that attempt.
func ConnectToSeeds(
	seeds []string,
	identity *keystore.DecryptedIdentity,
	dialer DialFunc,
) error {
	if dialer == nil {
		return ErrNoDialer
	}
	if len(seeds) == 0 {
		return errors.New("no seeds provided")
	}
	if identity == nil {
		return errors.New("no identity provided")
	}

	totalAttempts := 0
	round := 0

	for totalAttempts < maxTotalAttempts {
		// Backoff between rounds (not before first round)
		if round > 0 {
			idx := round - 1
			if idx >= len(backoffSchedule) {
				idx = len(backoffSchedule) - 1
			}
			time.Sleep(backoffSchedule[idx])
		}

		// Select seeds for this round (up to maxSeedsPerCycle)
		start := (round * maxSeedsPerCycle) % len(seeds)
		for i := 0; i < maxSeedsPerCycle && totalAttempts < maxTotalAttempts; i++ {
			idx := (start + i) % len(seeds)
			seed := seeds[idx]
			totalAttempts++

			err := connectToSeed(seed, identity, dialer)
			if err == nil {
				return nil
			}

			category := classifyDialError(err)
			fmt.Printf("seed %d/%d [%s] %s: %v\n", totalAttempts, maxTotalAttempts, category, seed, err)
		}

		round++
	}

	return ErrJoinExhausted
}

// connectToSeed attempts a single connection to a seed endpoint.
func connectToSeed(seed string, identity *keystore.DecryptedIdentity, dialer DialFunc) error {
	ctx, cancel := context.WithTimeout(context.Background(), perAttemptTimeout)
	defer cancel()

	return dialer(ctx, seed, identity.Certificate, []byte(identity.PrivateKey))
}

// classifyDialError returns a category string for logging.
// Categories are intentionally opaque — no topology or internal state is leaked.
func classifyDialError(err error) string {
	if err == nil {
		return "OK"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "TIMEOUT"
	}
	if errors.Is(err, context.Canceled) {
		return "CANCELED"
	}
	return "FAILED"
}
