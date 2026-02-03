package membership

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

const (
	BootstrapTimeout = 30 * time.Second
	MinSeeds         = 3
)

var (
	ErrInsufficientSeeds = errors.New("insufficient diverse seeds")
	ErrBootstrapFailed   = errors.New("bootstrap failed")
)

// SeedEndpoint represents a bootstrap seed node
type SeedEndpoint struct {
	Address    string
	RegionTag  string // For diversity (e.g., "us-west", "eu-central")
	ASNTag     string // For diversity (e.g., "AS13335")
	PublicKey  ed25519.PublicKey
}

// ContactHint provides information about a peer
type ContactHint struct {
	NodeID    crypto.NodeID     `json:"node_id"`
	Address   string            `json:"address"`
	Role      string            `json:"role"`
	PublicKey ed25519.PublicKey `json:"public_key"`
}

// BootstrapSnapshotReq requests a bootstrap snapshot
type BootstrapSnapshotReq struct {
	WantMaxUpdates uint64 `json:"want_max_updates"`
	MinEpoch       uint64 `json:"min_epoch"`
	WantLatestSUH  bool   `json:"want_latest_suh"`
}

// BootstrapSnapshotResp contains bootstrap data
type BootstrapSnapshotResp struct {
	LatestSUH    *controlplane.AdminBatch   `json:"latest_suh"`
	Updates      []*controlplane.AdminUpdate `json:"updates"`
	ContactHints []*ContactHint              `json:"contact_hints"`
}

// BootstrapConfig configures bootstrap behavior
type BootstrapConfig struct {
	Seeds         []*SeedEndpoint
	OwnAddNode    *controlplane.AdminUpdate
	AdminPubKey   ed25519.PublicKey
	MinDiversity  int
	Logger        *zap.Logger
}

// BootstrapResult contains the bootstrap outcome
type BootstrapResult struct {
	AdminState   *controlplane.AdminState
	ContactHints []*ContactHint
	SeedUsed     *SeedEndpoint
}

// Bootstrap performs initial network bootstrap
func Bootstrap(config *BootstrapConfig) (*BootstrapResult, error) {
	if len(config.Seeds) < MinSeeds {
		return nil, fmt.Errorf("%w: have %d, need %d", ErrInsufficientSeeds, len(config.Seeds), MinSeeds)
	}

	// Select diverse seeds
	diverseSeeds, err := selectDiverseSeeds(config.Seeds, config.MinDiversity)
	if err != nil {
		return nil, err
	}

	config.Logger.Info("selected diverse seeds",
		zap.Int("count", len(diverseSeeds)),
	)

	// Try each seed until one succeeds
	var lastErr error
	for _, seed := range diverseSeeds {
		config.Logger.Info("attempting bootstrap from seed",
			zap.String("address", seed.Address),
			zap.String("region", seed.RegionTag),
		)

		result, err := bootstrapFromSeed(seed, config)
		if err != nil {
			config.Logger.Warn("seed bootstrap failed",
				zap.String("address", seed.Address),
				zap.Error(err),
			)
			lastErr = err
			continue
		}

		config.Logger.Info("bootstrap successful",
			zap.String("seed", seed.Address),
			zap.Uint64("max_epoch", result.AdminState.MaxEpochSeen),
		)

		return result, nil
	}

	if lastErr != nil {
		return nil, fmt.Errorf("%w: %v", ErrBootstrapFailed, lastErr)
	}

	return nil, ErrBootstrapFailed
}

// selectDiverseSeeds selects seeds with diverse regions and ASNs
func selectDiverseSeeds(seeds []*SeedEndpoint, minDiversity int) ([]*SeedEndpoint, error) {
	if minDiversity <= 0 {
		minDiversity = MinSeeds
	}

	// Track regions and ASNs seen
	regions := make(map[string]bool)
	asns := make(map[string]bool)
	selected := make([]*SeedEndpoint, 0)

	// First pass: select seeds with unique regions
	for _, seed := range seeds {
		if !regions[seed.RegionTag] && !asns[seed.ASNTag] {
			selected = append(selected, seed)
			regions[seed.RegionTag] = true
			asns[seed.ASNTag] = true

			if len(selected) >= minDiversity {
				return selected, nil
			}
		}
	}

	// Second pass: relax ASN constraint
	for _, seed := range seeds {
		if !regions[seed.RegionTag] {
			selected = append(selected, seed)
			regions[seed.RegionTag] = true

			if len(selected) >= minDiversity {
				return selected, nil
			}
		}
	}

	// Third pass: take any remaining seeds
	for _, seed := range seeds {
		alreadySelected := false
		for _, s := range selected {
			if s.Address == seed.Address {
				alreadySelected = true
				break
			}
		}

		if !alreadySelected {
			selected = append(selected, seed)

			if len(selected) >= minDiversity {
				return selected, nil
			}
		}
	}

	if len(selected) < minDiversity {
		return nil, fmt.Errorf("%w: selected %d, need %d", ErrInsufficientSeeds, len(selected), minDiversity)
	}

	return selected, nil
}

// bootstrapFromSeed bootstraps from a single seed
func bootstrapFromSeed(seed *SeedEndpoint, config *BootstrapConfig) (*BootstrapResult, error) {
	// In a real implementation, would establish QUIC connection
	// For now, simulate the exchange

	// Create request
	req := &BootstrapSnapshotReq{
		WantMaxUpdates: 1000,
		MinEpoch:       0,
		WantLatestSUH:  true,
	}

	// Simulate network request
	resp, err := requestBootstrapSnapshot(seed.Address, req)
	if err != nil {
		return nil, err
	}

	// Wrap admin public key
	adminPubKey, err := adminkey.NewAdminPublicKey(config.AdminPubKey, adminkey.KeyAlgorithmEd25519)
	if err != nil {
		return nil, fmt.Errorf("failed to wrap admin public key: %w", err)
	}

	// Verify SUH signature
	if resp.LatestSUH != nil {
		if err := controlplane.VerifyBatch(resp.LatestSUH, adminPubKey); err != nil {
			return nil, fmt.Errorf("invalid SUH signature: %w", err)
		}
	}

	// Create admin state
	adminState, err := controlplane.NewAdminState(adminPubKey, 1000)
	if err != nil {
		return nil, fmt.Errorf("failed to create admin state: %w", err)
	}

	// Apply updates
	for _, update := range resp.Updates {
		// Verify signature
		if err := controlplane.VerifyUpdate(update, adminPubKey); err != nil {
			config.Logger.Warn("invalid update signature",
				zap.Uint64("epoch", update.Epoch),
				zap.Error(err),
			)
			continue
		}

		// Apply update
		if err := adminState.ApplyUpdate(update); err != nil {
			config.Logger.Warn("failed to apply update",
				zap.Uint64("epoch", update.Epoch),
				zap.Error(err),
			)
			continue
		}
	}

	// Apply own AddNode if provided
	if config.OwnAddNode != nil {
		if err := adminState.ApplyUpdate(config.OwnAddNode); err != nil {
			return nil, fmt.Errorf("failed to apply own AddNode: %w", err)
		}
	}

	return &BootstrapResult{
		AdminState:   adminState,
		ContactHints: resp.ContactHints,
		SeedUsed:     seed,
	}, nil
}

// requestBootstrapSnapshot makes a bootstrap request (simulated)
func requestBootstrapSnapshot(address string, req *BootstrapSnapshotReq) (*BootstrapSnapshotResp, error) {
	// In a real implementation, would make QUIC/HTTP request
	// For now, return empty response to allow testing

	// Validate address format
	_, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("invalid seed address: %w", err)
	}

	// Simulate network delay
	time.Sleep(10 * time.Millisecond)

	// Return empty snapshot
	return &BootstrapSnapshotResp{
		Updates:      make([]*controlplane.AdminUpdate, 0),
		ContactHints: make([]*ContactHint, 0),
	}, nil
}

// ServeBootstrapRequest handles a bootstrap request (server side)
func ServeBootstrapRequest(
	req *BootstrapSnapshotReq,
	adminState *controlplane.AdminState,
	neighborManager *NeighborManager,
) (*BootstrapSnapshotResp, error) {
	resp := &BootstrapSnapshotResp{
		Updates:      make([]*controlplane.AdminUpdate, 0),
		ContactHints: make([]*ContactHint, 0),
	}

	// Get latest SUH if requested
	if req.WantLatestSUH {
		resp.LatestSUH = adminState.GetLatestSUH()
	}

	// Get updates since minEpoch
	maxEpoch := adminState.GetMaxEpoch()
	if req.WantMaxUpdates > 0 && req.MinEpoch+req.WantMaxUpdates < maxEpoch {
		maxEpoch = req.MinEpoch + req.WantMaxUpdates
	}
	updates := adminState.GetUpdateRange(req.MinEpoch, maxEpoch)
	resp.Updates = append(resp.Updates, updates...)

	// Get contact hints from healthy neighbors
	neighbors := neighborManager.GetHealthyNeighbors()
	for _, neighbor := range neighbors {
		hint := &ContactHint{
			NodeID:  neighbor.NodeID,
			Address: neighbor.Session.GetRemoteAddr(),
			Role:    string(neighbor.Role),
		}
		resp.ContactHints = append(resp.ContactHints, hint)

		if len(resp.ContactHints) >= 10 {
			break
		}
	}

	return resp, nil
}

// MarshalJSON for BootstrapSnapshotResp
func (b *BootstrapSnapshotResp) MarshalJSON() ([]byte, error) {
	type Alias BootstrapSnapshotResp
	return json.Marshal(&struct {
		*Alias
	}{
		Alias: (*Alias)(b),
	})
}

// UnmarshalJSON for BootstrapSnapshotResp
func (b *BootstrapSnapshotResp) UnmarshalJSON(data []byte) error {
	type Alias BootstrapSnapshotResp
	aux := &struct {
		*Alias
	}{
		Alias: (*Alias)(b),
	}
	return json.Unmarshal(data, aux)
}
