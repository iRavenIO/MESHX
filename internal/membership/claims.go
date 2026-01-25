package membership

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

var (
	ErrClaimExpired      = errors.New("claim expired")
	ErrClaimInvalid      = errors.New("claim invalid")
	ErrInsufficientProof = errors.New("insufficient proof")
)

// ClaimType defines the type of claim
type ClaimType string

const (
	ClaimTypeEndpoint     ClaimType = "endpoint"
	ClaimTypeCapacity     ClaimType = "capacity"
	ClaimTypeNeighborHint ClaimType = "neighbor_hint"
	ClaimTypeMetric       ClaimType = "metric"
)

// Claim represents a signed claim made by a node
type Claim struct {
	Proto       uint32        `json:"proto"`
	Type        ClaimType     `json:"type"`
	Issuer      crypto.NodeID `json:"issuer"`
	Timestamp   time.Time     `json:"timestamp"`
	TTL         time.Duration `json:"ttl"`
	Body        []byte        `json:"body"`
	Signature   []byte        `json:"signature"`
}

// EndpointClaim contains endpoint information
type EndpointClaim struct {
	Address  string `json:"address"`
	Port     uint16 `json:"port"`
	Protocol string `json:"protocol"`
}

// CapacityClaim contains node capacity information
type CapacityClaim struct {
	MaxFlows     int     `json:"max_flows"`
	CurrentFlows int     `json:"current_flows"`
	Bandwidth    float64 `json:"bandwidth_mbps"`
	CPU          float64 `json:"cpu_percent"`
	Memory       float64 `json:"memory_percent"`
}

// NeighborHintClaim contains neighbor suggestions
type NeighborHintClaim struct {
	Neighbors []crypto.NodeID `json:"neighbors"`
	RegionTag string          `json:"region_tag,omitempty"`
}

// MetricClaim contains node metrics
type MetricClaim struct {
	Metrics map[string]float64 `json:"metrics"`
}

// StoredClaim represents a claim with corroboration info
type StoredClaim struct {
	Claim       *Claim
	Witnesses   map[crypto.NodeID]time.Time
	FirstSeen   time.Time
	LastUpdated time.Time
}

// ClaimStore stores and validates claims
type ClaimStore struct {
	mu sync.RWMutex

	claims      map[string]*StoredClaim // key: issuer:type
	adminState  *controlplane.AdminState
	minWitnesses int
	logger      *zap.Logger
}

// NewClaimStore creates a new claim store
func NewClaimStore(adminState *controlplane.AdminState, minWitnesses int, logger *zap.Logger) *ClaimStore {
	return &ClaimStore{
		claims:       make(map[string]*StoredClaim),
		adminState:   adminState,
		minWitnesses: minWitnesses,
		logger:       logger,
	}
}

// SignClaim signs a claim with an identity key
func SignClaim(claim *Claim, key *crypto.IdentityKey) error {
	// Canonical encoding for signing
	canonical, err := encodeClaimForSigning(claim)
	if err != nil {
		return err
	}

	signature, err := crypto.SignWithIdentity(key, canonical)
	if err != nil {
		return err
	}

	claim.Signature = signature
	return nil
}

// encodeClaimForSigning creates canonical encoding for signing
func encodeClaimForSigning(claim *Claim) ([]byte, error) {
	// Create a copy without signature
	claimForSigning := &Claim{
		Proto:     claim.Proto,
		Type:      claim.Type,
		Issuer:    claim.Issuer,
		Timestamp: claim.Timestamp,
		TTL:       claim.TTL,
		Body:      claim.Body,
	}

	return json.Marshal(claimForSigning)
}

// ValidateClaim validates a claim
func (cs *ClaimStore) ValidateClaim(claim *Claim) error {
	// Check expiration
	if time.Since(claim.Timestamp) > claim.TTL {
		return ErrClaimExpired
	}

	// Verify issuer is authorized
	authState, err := cs.adminState.IsAuthorized(claim.Issuer)
	if err != nil {
		return err
	}

	if authState != controlplane.AuthStateAuthorized {
		return errors.New("issuer not authorized")
	}

	// Get issuer's identity public key
	node, err := cs.adminState.GetNode(claim.Issuer)
	if err != nil {
		return err
	}

	// Verify signature
	canonical, err := encodeClaimForSigning(claim)
	if err != nil {
		return err
	}

	if !crypto.Verify(node.IdentityPub, canonical, claim.Signature) {
		return ErrClaimInvalid
	}

	cs.logger.Debug("claim validated",
		zap.String("issuer", claim.Issuer.String()),
		zap.String("type", string(claim.Type)),
	)

	return nil
}

// StoreClaim stores a validated claim
func (cs *ClaimStore) StoreClaim(claim *Claim, witness crypto.NodeID) error {
	if err := cs.ValidateClaim(claim); err != nil {
		return err
	}

	cs.mu.Lock()
	defer cs.mu.Unlock()

	key := cs.claimKey(claim.Issuer, claim.Type)
	stored, exists := cs.claims[key]

	if !exists {
		stored = &StoredClaim{
			Claim:       claim,
			Witnesses:   make(map[crypto.NodeID]time.Time),
			FirstSeen:   time.Now(),
			LastUpdated: time.Now(),
		}
		cs.claims[key] = stored
	} else {
		// Update if newer
		if claim.Timestamp.After(stored.Claim.Timestamp) {
			stored.Claim = claim
			stored.LastUpdated = time.Now()
		}
	}

	// Add witness
	stored.Witnesses[witness] = time.Now()

	cs.logger.Debug("claim stored",
		zap.String("issuer", claim.Issuer.String()),
		zap.String("type", string(claim.Type)),
		zap.Int("witnesses", len(stored.Witnesses)),
	)

	return nil
}

// GetClaim retrieves a claim if it has sufficient corroboration
func (cs *ClaimStore) GetClaim(issuer crypto.NodeID, claimType ClaimType) (*Claim, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	key := cs.claimKey(issuer, claimType)
	stored, exists := cs.claims[key]
	if !exists {
		return nil, errors.New("claim not found")
	}

	// Check TTL
	if time.Since(stored.Claim.Timestamp) > stored.Claim.TTL {
		return nil, ErrClaimExpired
	}

	// Check corroboration
	if len(stored.Witnesses) < cs.minWitnesses {
		return nil, ErrInsufficientProof
	}

	return stored.Claim, nil
}

// Corroborate checks if a claim has sufficient corroboration
func (cs *ClaimStore) Corroborate(issuer crypto.NodeID, claimType ClaimType) bool {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	key := cs.claimKey(issuer, claimType)
	stored, exists := cs.claims[key]
	if !exists {
		return false
	}

	// Check TTL
	if time.Since(stored.Claim.Timestamp) > stored.Claim.TTL {
		return false
	}

	return len(stored.Witnesses) >= cs.minWitnesses
}

// GetWitnessCount returns the number of witnesses for a claim
func (cs *ClaimStore) GetWitnessCount(issuer crypto.NodeID, claimType ClaimType) int {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	key := cs.claimKey(issuer, claimType)
	stored, exists := cs.claims[key]
	if !exists {
		return 0
	}

	return len(stored.Witnesses)
}

// CleanupExpired removes expired claims
func (cs *ClaimStore) CleanupExpired() {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	now := time.Now()
	removed := 0

	for key, stored := range cs.claims {
		if now.Sub(stored.Claim.Timestamp) > stored.Claim.TTL {
			delete(cs.claims, key)
			removed++
		}
	}

	if removed > 0 {
		cs.logger.Info("cleaned up expired claims",
			zap.Int("removed", removed),
		)
	}
}

// GetAllClaims returns all valid claims
func (cs *ClaimStore) GetAllClaims() []*Claim {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	claims := make([]*Claim, 0)
	now := time.Now()

	for _, stored := range cs.claims {
		if now.Sub(stored.Claim.Timestamp) <= stored.Claim.TTL {
			claims = append(claims, stored.Claim)
		}
	}

	return claims
}

// claimKey generates a unique key for a claim
func (cs *ClaimStore) claimKey(issuer crypto.NodeID, claimType ClaimType) string {
	return issuer.String() + ":" + string(claimType)
}

// DecodeEndpointClaim decodes an endpoint claim body
func DecodeEndpointClaim(body []byte) (*EndpointClaim, error) {
	var claim EndpointClaim
	if err := json.Unmarshal(body, &claim); err != nil {
		return nil, err
	}
	return &claim, nil
}

// DecodeCapacityClaim decodes a capacity claim body
func DecodeCapacityClaim(body []byte) (*CapacityClaim, error) {
	var claim CapacityClaim
	if err := json.Unmarshal(body, &claim); err != nil {
		return nil, err
	}
	return &claim, nil
}

// DecodeNeighborHintClaim decodes a neighbor hint claim body
func DecodeNeighborHintClaim(body []byte) (*NeighborHintClaim, error) {
	var claim NeighborHintClaim
	if err := json.Unmarshal(body, &claim); err != nil {
		return nil, err
	}
	return &claim, nil
}

// DecodeMetricClaim decodes a metric claim body
func DecodeMetricClaim(body []byte) (*MetricClaim, error) {
	var claim MetricClaim
	if err := json.Unmarshal(body, &claim); err != nil {
		return nil, err
	}
	return &claim, nil
}

// NewEndpointClaim creates a new endpoint claim
func NewEndpointClaim(issuer crypto.NodeID, endpoint *EndpointClaim, ttl time.Duration) (*Claim, error) {
	body, err := json.Marshal(endpoint)
	if err != nil {
		return nil, err
	}

	return &Claim{
		Proto:     1,
		Type:      ClaimTypeEndpoint,
		Issuer:    issuer,
		Timestamp: time.Now(),
		TTL:       ttl,
		Body:      body,
	}, nil
}

// NewCapacityClaim creates a new capacity claim
func NewCapacityClaim(issuer crypto.NodeID, capacity *CapacityClaim, ttl time.Duration) (*Claim, error) {
	body, err := json.Marshal(capacity)
	if err != nil {
		return nil, err
	}

	return &Claim{
		Proto:     1,
		Type:      ClaimTypeCapacity,
		Issuer:    issuer,
		Timestamp: time.Now(),
		TTL:       ttl,
		Body:      body,
	}, nil
}
