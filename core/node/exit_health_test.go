package node

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// TestExitHealth_BasicSelection validates basic exit selection without policy
func TestExitHealth_BasicSelection(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	// Register exits
	exit1 := gossip.NodeID{1}
	exit2 := gossip.NodeID{2}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "DE")
	tracker.RegisterExit(exit2, ExitTypeResidential, "NL")

	// No policy: should select based on EWMA only
	bestID := tracker.GetBestExit(false, nil)
	require.NotNil(t, bestID, "Should return an exit")

	// Both have EWMA=1.0 initially, residential has no bonus without prioritizeResidential
	// Datacenter has -0.1 penalty, so residential should win
	assert.Equal(t, exit2, *bestID, "Should select residential (no datacenter penalty)")
}

// TestExitHealth_ResidentialPrioritization validates residential prioritization flag
func TestExitHealth_ResidentialPrioritization(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exit1 := gossip.NodeID{1}
	exit2 := gossip.NodeID{2}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "DE")
	tracker.RegisterExit(exit2, ExitTypeResidential, "NL")

	// With prioritizeResidential=true
	bestID := tracker.GetBestExit(true, nil)
	require.NotNil(t, bestID)
	assert.Equal(t, exit2, *bestID, "Should strongly prefer residential when flag set")
}

// TestExitHealth_PreferredRegion validates preferred region boosting
func TestExitHealth_PreferredRegion(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exit1 := gossip.NodeID{1}
	exit2 := gossip.NodeID{2}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "DE")
	tracker.RegisterExit(exit2, ExitTypeDatacenter, "US")

	// Policy prefers DE
	policy := &controlplane.AdminPolicy{
		Version:              1,
		IssuedAt:             time.Now().Add(-1 * time.Hour),
		ExpiresAt:            time.Now().Add(24 * time.Hour),
		PreferredExitRegions: []string{"DE", "NL"},
	}

	bestID := tracker.GetBestExit(false, policy)
	require.NotNil(t, bestID)
	assert.Equal(t, exit1, *bestID, "Should prefer DE exit (preferred region)")
}

// TestExitHealth_AvoidedRegion validates avoided region penalization
func TestExitHealth_AvoidedRegion(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exit1 := gossip.NodeID{1}
	exit2 := gossip.NodeID{2}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "RU")
	tracker.RegisterExit(exit2, ExitTypeDatacenter, "DE")

	// Policy avoids RU
	policy := &controlplane.AdminPolicy{
		Version:          1,
		IssuedAt:         time.Now().Add(-1 * time.Hour),
		ExpiresAt:        time.Now().Add(24 * time.Hour),
		AvoidExitRegions: []string{"RU", "CN"},
	}

	bestID := tracker.GetBestExit(false, policy)
	require.NotNil(t, bestID)
	assert.Equal(t, exit2, *bestID, "Should avoid RU exit")
}

// TestExitHealth_InternalExitPenalty validates internal exit handling
func TestExitHealth_InternalExitPenalty(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exitInternal := gossip.NodeID{1}
	exitExternal := gossip.NodeID{2}
	tracker.RegisterExit(exitInternal, ExitTypeDatacenter, "IR")
	tracker.RegisterExit(exitExternal, ExitTypeDatacenter, "DE")

	// Policy disallows internal exits
	policy := &controlplane.AdminPolicy{
		Version:            1,
		IssuedAt:           time.Now().Add(-1 * time.Hour),
		ExpiresAt:          time.Now().Add(24 * time.Hour),
		AllowInternalExits: false, // Penalize IR exits
	}

	bestID := tracker.GetBestExit(false, policy)
	require.NotNil(t, bestID)
	assert.Equal(t, exitExternal, *bestID, "Should avoid internal (IR) exit when policy disallows")
}

// TestExitHealth_InternalExitAllowed validates internal exits when policy allows
func TestExitHealth_InternalExitAllowed(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exitInternal := gossip.NodeID{1}
	exitExternal := gossip.NodeID{2}
	tracker.RegisterExit(exitInternal, ExitTypeDatacenter, "IR")
	tracker.RegisterExit(exitExternal, ExitTypeDatacenter, "DE")

	// Record success on internal exit to boost its EWMA
	tracker.RecordSuccess(exitInternal)
	tracker.RecordSuccess(exitInternal)

	// Policy allows internal exits
	policy := &controlplane.AdminPolicy{
		Version:            1,
		IssuedAt:           time.Now().Add(-1 * time.Hour),
		ExpiresAt:          time.Now().Add(24 * time.Hour),
		AllowInternalExits: true, // No penalty
	}

	bestID := tracker.GetBestExit(false, policy)
	require.NotNil(t, bestID)
	// With no penalty, higher EWMA wins
	assert.Equal(t, exitInternal, *bestID, "Should select internal exit when policy allows and health is better")
}

// TestExitHealth_FailOpen_OnlyAvoidedExits validates fail-open behavior
func TestExitHealth_FailOpen_OnlyAvoidedExits(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	// Only register exits in avoided regions
	exit1 := gossip.NodeID{1}
	exit2 := gossip.NodeID{2}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "RU")
	tracker.RegisterExit(exit2, ExitTypeDatacenter, "CN")

	// Policy avoids both regions
	policy := &controlplane.AdminPolicy{
		Version:          1,
		IssuedAt:         time.Now().Add(-1 * time.Hour),
		ExpiresAt:        time.Now().Add(24 * time.Hour),
		AvoidExitRegions: []string{"RU", "CN"},
	}

	// Should still return an exit (fail-open)
	bestID := tracker.GetBestExit(false, policy)
	require.NotNil(t, bestID, "Should return exit even if all are avoided (fail-open)")
	assert.Contains(t, []gossip.NodeID{exit1, exit2}, *bestID, "Should select one of the avoided exits")
}

// TestExitHealth_HealthOverridesPreferences validates that health trumps preferences
func TestExitHealth_HealthOverridesPreferences(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exitPreferred := gossip.NodeID{1}
	exitNonPreferred := gossip.NodeID{2}
	tracker.RegisterExit(exitPreferred, ExitTypeDatacenter, "DE") // Preferred
	tracker.RegisterExit(exitNonPreferred, ExitTypeDatacenter, "US") // Not preferred

	// Simulate failures on preferred exit (reduce EWMA)
	for i := 0; i < 5; i++ {
		tracker.RecordFailure(exitPreferred)
	}

	// Non-preferred exit remains healthy
	tracker.RecordSuccess(exitNonPreferred)
	tracker.RecordSuccess(exitNonPreferred)

	// Policy prefers DE
	policy := &controlplane.AdminPolicy{
		Version:              1,
		IssuedAt:             time.Now().Add(-1 * time.Hour),
		ExpiresAt:            time.Now().Add(24 * time.Hour),
		PreferredExitRegions: []string{"DE"},
	}

	// Non-preferred but healthy exit should win
	bestID := tracker.GetBestExit(false, policy)
	require.NotNil(t, bestID)
	// Even with +0.5 preference bonus, low EWMA should make US exit win
	// This validates that preferences don't override severe health issues
	assert.Equal(t, exitNonPreferred, *bestID, "Healthy non-preferred exit should beat unhealthy preferred exit")
}

// TestExitHealth_BurnedExitsSkipped validates burned exits are not selected
func TestExitHealth_BurnedExitsSkipped(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exit1 := gossip.NodeID{1}
	exit2 := gossip.NodeID{2}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "DE")
	tracker.RegisterExit(exit2, ExitTypeDatacenter, "NL")

	// Burn exit1 by exceeding max retries
	for i := 0; i < 3; i++ {
		tracker.RecordFailure(exit1)
	}

	// Check exit1 is burned
	health1 := tracker.GetExitHealth(exit1)
	assert.True(t, health1.Burned, "Exit1 should be burned after max retries")

	// GetBestExit should skip burned exit1 and return exit2
	bestID := tracker.GetBestExit(false, nil)
	require.NotNil(t, bestID)
	assert.Equal(t, exit2, *bestID, "Should skip burned exit and select available exit")
}

// TestExitHealth_ExpiredPolicy validates expired policy is ignored
func TestExitHealth_ExpiredPolicy(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exit1 := gossip.NodeID{1}
	exit2 := gossip.NodeID{2}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "DE")
	tracker.RegisterExit(exit2, ExitTypeDatacenter, "US")

	// Expired policy (prefers DE)
	expiredPolicy := &controlplane.AdminPolicy{
		Version:              1,
		IssuedAt:             time.Now().Add(-2 * time.Hour),
		ExpiresAt:            time.Now().Add(-1 * time.Hour), // Expired
		PreferredExitRegions: []string{"DE"},
	}

	// Should not apply expired policy preferences
	// Both exits have same EWMA, both datacenter, so either is valid
	bestID := tracker.GetBestExit(false, expiredPolicy)
	require.NotNil(t, bestID, "Should still return exit even with expired policy")
	// Can't assert which one wins (both equal), just that we get one
}

// TestExitHealth_CombinedPreferences validates multiple preference types together
func TestExitHealth_CombinedPreferences(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exitPreferred := gossip.NodeID{1}
	exitAvoided := gossip.NodeID{2}
	exitInternal := gossip.NodeID{3}
	exitNeutral := gossip.NodeID{4}

	tracker.RegisterExit(exitPreferred, ExitTypeDatacenter, "DE")
	tracker.RegisterExit(exitAvoided, ExitTypeDatacenter, "RU")
	tracker.RegisterExit(exitInternal, ExitTypeDatacenter, "IR")
	tracker.RegisterExit(exitNeutral, ExitTypeDatacenter, "US")

	// Policy with multiple constraints
	policy := &controlplane.AdminPolicy{
		Version:              1,
		IssuedAt:             time.Now().Add(-1 * time.Hour),
		ExpiresAt:            time.Now().Add(24 * time.Hour),
		PreferredExitRegions: []string{"DE", "NL"},
		AvoidExitRegions:     []string{"RU", "CN"},
		AllowInternalExits:   false,
	}

	bestID := tracker.GetBestExit(false, policy)
	require.NotNil(t, bestID)
	assert.Equal(t, exitPreferred, *bestID, "Should select preferred exit (DE) over avoided (RU) and internal (IR)")
}

// TestExitHealth_RecordSuccessResetsBurn validates success resets burn state
func TestExitHealth_RecordSuccessResetsBurn(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exit1 := gossip.NodeID{1}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "DE")

	// Burn the exit
	for i := 0; i < 3; i++ {
		tracker.RecordFailure(exit1)
	}

	health := tracker.GetExitHealth(exit1)
	assert.True(t, health.Burned)
	assert.Equal(t, 3, health.Retries)

	// Wait for burn to expire (simulate)
	time.Sleep(1 * time.Millisecond)
	health.BurnUntil = time.Now().Add(-1 * time.Second) // Force expiry

	// Record success
	tracker.RecordSuccess(exit1)

	health = tracker.GetExitHealth(exit1)
	assert.Equal(t, 0, health.Retries, "Retries should reset on success")
	// EWMA should increase
	assert.Greater(t, health.EWMA, 0.0, "EWMA should be positive after success")
}

// TestExitHealth_GetAllExits validates listing all exits
func TestExitHealth_GetAllExits(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	tracker := NewExitHealthTracker(logger)

	exit1 := gossip.NodeID{1}
	exit2 := gossip.NodeID{2}
	tracker.RegisterExit(exit1, ExitTypeDatacenter, "DE")
	tracker.RegisterExit(exit2, ExitTypeResidential, "NL")

	exits := tracker.GetAllExits()
	assert.Len(t, exits, 2, "Should return all registered exits")

	// Check both exits are present
	var foundExit1, foundExit2 bool
	for _, exit := range exits {
		if exit.NodeID == exit1 {
			foundExit1 = true
			assert.Equal(t, "DE", exit.Region)
			assert.Equal(t, ExitTypeDatacenter, exit.Type)
		}
		if exit.NodeID == exit2 {
			foundExit2 = true
			assert.Equal(t, "NL", exit.Region)
			assert.Equal(t, ExitTypeResidential, exit.Type)
		}
	}
	assert.True(t, foundExit1 && foundExit2, "Both exits should be in results")
}
