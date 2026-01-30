// Package naming provides deterministic node naming with collision avoidance.
package naming

import (
	"fmt"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// Allocator generates unique node names based on provider, account, region, and role.
type Allocator struct {
	nodes *store.NodeStore
}

// NewAllocator creates a new naming allocator.
func NewAllocator(nodes *store.NodeStore) *Allocator {
	return &Allocator{nodes: nodes}
}

// GenerateName creates a deterministic node name with collision avoidance.
// Pattern: meshx-{provider}-{account_slug}-{region}-{role}-{N}
// Where N is the smallest positive integer that makes the name unique.
func (a *Allocator) GenerateName(provider store.ProviderType, accountSlug, region string, role store.NodeRole) (string, error) {
	// Build the prefix without the number
	providerShort := store.ProviderShortName(provider)
	prefix := fmt.Sprintf("meshx-%s-%s-%s-%s", providerShort, accountSlug, region, role)

	// Get the next available number
	n, err := a.nodes.GetNextNumber(prefix)
	if err != nil {
		return "", fmt.Errorf("get next number: %w", err)
	}

	return fmt.Sprintf("%s-%d", prefix, n), nil
}

// GenerateExternalName creates a name for external (non-cloud) nodes.
// Pattern: meshx-ext-{role}-{country}-{N}
func (a *Allocator) GenerateExternalName(role store.NodeRole, country string) (string, error) {
	if country == "" {
		country = "xx" // Unknown country
	}
	prefix := fmt.Sprintf("meshx-ext-%s-%s", role, country)

	n, err := a.nodes.GetNextNumber(prefix)
	if err != nil {
		return "", fmt.Errorf("get next number: %w", err)
	}

	return fmt.Sprintf("%s-%d", prefix, n), nil
}

// PreviewName returns what the name would be without allocating it.
// Useful for showing preview in UI before confirming.
func (a *Allocator) PreviewName(provider store.ProviderType, accountSlug, region string, role store.NodeRole) (string, error) {
	return a.GenerateName(provider, accountSlug, region, role)
}

// PreviewExternalName returns what the external name would be.
func (a *Allocator) PreviewExternalName(role store.NodeRole, country string) (string, error) {
	return a.GenerateExternalName(role, country)
}

// ValidateNameFormat checks if a name follows the expected pattern.
func ValidateNameFormat(name string) bool {
	// Names should start with meshx- and contain at least 3 parts
	if len(name) < 10 {
		return false
	}
	if name[:6] != "meshx-" {
		return false
	}
	return true
}
