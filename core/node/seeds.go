package node

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
)

// ParseSeedNodes parses seed node strings into SeedDescriptor structs
// Format: nodeID@endpoint?region=us-west&role=relay&asn=AS12345
// Example: "abc123...@seed1.meshx.network:4433?region=us-east&role=relay"
func ParseSeedNodes(seeds []string) ([]bootstrap.SeedDescriptor, error) {
	descriptors := make([]bootstrap.SeedDescriptor, 0, len(seeds))

	for _, seedStr := range seeds {
		desc, err := parseSeed(seedStr)
		if err != nil {
			return nil, fmt.Errorf("invalid seed %q: %w", seedStr, err)
		}
		descriptors = append(descriptors, desc)
	}

	return descriptors, nil
}

// parseSeed parses a single seed node string
func parseSeed(s string) (bootstrap.SeedDescriptor, error) {
	// Split by @ to separate nodeID from endpoint+params
	parts := strings.SplitN(s, "@", 2)
	if len(parts) != 2 {
		return bootstrap.SeedDescriptor{}, fmt.Errorf("missing '@' separator")
	}

	nodeIDStr := parts[0]
	endpointAndParams := parts[1]

	// Parse node ID (hex string)
	nodeIDBytes, err := hex.DecodeString(nodeIDStr)
	if err != nil {
		return bootstrap.SeedDescriptor{}, fmt.Errorf("invalid node ID hex: %w", err)
	}
	if len(nodeIDBytes) != 32 {
		return bootstrap.SeedDescriptor{}, fmt.Errorf("node ID must be 32 bytes, got %d", len(nodeIDBytes))
	}

	var nodeID gossip.NodeID
	copy(nodeID[:], nodeIDBytes)

	// Split endpoint and query params
	endpointParts := strings.SplitN(endpointAndParams, "?", 2)
	endpoint := endpointParts[0]

	// Build descriptor
	desc := bootstrap.SeedDescriptor{
		NodeID:    nodeID,
		Endpoints: []string{fmt.Sprintf("quic://%s", endpoint)},
	}

	// Parse query parameters if present
	if len(endpointParts) > 1 {
		params, err := url.ParseQuery(endpointParts[1])
		if err != nil {
			return bootstrap.SeedDescriptor{}, fmt.Errorf("invalid query params: %w", err)
		}

		if region := params.Get("region"); region != "" {
			desc.Region = region
		}
		if role := params.Get("role"); role != "" {
			desc.Role = role
		}
		if asn := params.Get("asn"); asn != "" {
			desc.ASN = asn
		}
	}

	// Validate
	if endpoint == "" {
		return bootstrap.SeedDescriptor{}, fmt.Errorf("endpoint cannot be empty")
	}

	return desc, nil
}
