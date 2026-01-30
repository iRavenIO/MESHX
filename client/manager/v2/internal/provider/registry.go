// Package provider provides cloud provider implementations.
package provider

import (
	"context"
	"fmt"
	"sync"
)

// Registry manages provider instances.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]Provider // keyed by account ID
}

// NewRegistry creates a new provider registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[string]Provider),
	}
}

// Register adds a provider to the registry.
func (r *Registry) Register(accountID string, p Provider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[accountID] = p
}

// Unregister removes a provider from the registry.
func (r *Registry) Unregister(accountID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.providers, accountID)
}

// Get retrieves a provider by account ID.
func (r *Registry) Get(accountID string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[accountID]
	return p, ok
}

// List returns all registered providers.
func (r *Registry) List() map[string]Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make(map[string]Provider, len(r.providers))
	for k, v := range r.providers {
		result[k] = v
	}
	return result
}

// CreateProvider creates a new provider instance based on provider type and token.
func CreateProvider(providerType, token string) (Provider, error) {
	switch providerType {
	case "digitalocean":
		return NewDigitalOcean(token), nil
	case "hetzner":
		return NewHetzner(token), nil
	case "aws":
		return NewAWS(token, "", "us-east-1"), nil // Token contains access:secret format
	default:
		return nil, fmt.Errorf("unsupported provider type: %s", providerType)
	}
}

// ValidateToken validates a provider token.
func ValidateToken(ctx context.Context, providerType, token string) error {
	p, err := CreateProvider(providerType, token)
	if err != nil {
		return err
	}
	return p.Validate(ctx)
}
