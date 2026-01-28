package do

import (
	"context"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/provider"
)

// ProvisionResult captures the outcome of a successful provision operation.
type ProvisionResult struct {
	NodeName   string            `json:"node_name"`
	Role       provider.ProvisionRole `json:"role"`
	Region     string            `json:"region"`
	DropletID  int               `json:"droplet_id"`
	IPAddress  string            `json:"ip_address"`
	FirewallID string            `json:"firewall_id,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
}

// DefaultFirewallSpec returns a minimal secure firewall for meshx nodes:
// inbound SSH (22) from anywhere, outbound all.
// Operators should customize via explicit FirewallSpec overrides.
func DefaultFirewallSpec(nodeName string) provider.FirewallSpec {
	return provider.FirewallSpec{
		Name: fmt.Sprintf("meshx-%s", nodeName),
		InboundRules: []provider.FirewallRule{
			{
				Protocol: "tcp",
				Ports:    "22",
				Sources:  []string{"0.0.0.0/0"},
			},
		},
		OutboundRules: []provider.FirewallRule{
			{
				Protocol:     "tcp",
				Ports:        "0-65535",
				Destinations: []string{"0.0.0.0/0"},
			},
			{
				Protocol:     "udp",
				Ports:        "0-65535",
				Destinations: []string{"0.0.0.0/0"},
			},
			{
				Protocol:     "icmp",
				Ports:        "",
				Destinations: []string{"0.0.0.0/0"},
			},
		},
	}
}

// Provision creates a droplet from the given spec, creates and attaches
// a firewall, and returns the result. This is an explicit operator action —
// the caller (server handler) must have already validated operator identity
// and acknowledgement.
//
// The node is NOT activated. It enters the registry as "not_enrolled".
func (a *Adapter) Provision(ctx context.Context, spec provider.DropletSpec, fwSpec *provider.FirewallSpec) (ProvisionResult, error) {
	// 1. Create droplet (meshx-managed tag auto-added).
	droplet, err := a.CreateDroplet(ctx, spec)
	if err != nil {
		return ProvisionResult{}, fmt.Errorf("provision create droplet: %w", err)
	}

	result := ProvisionResult{
		NodeName:  spec.Name,
		Region:    spec.Region,
		DropletID: droplet.ID,
		CreatedAt: time.Now().UTC(),
	}

	// Extract first public IP if available.
	for _, net := range droplet.NetworksV4 {
		if net.Type == "public" {
			result.IPAddress = net.IPAddress
			break
		}
	}

	// 2. Create and attach firewall if spec provided.
	if fwSpec != nil {
		fw, fwErr := a.CreateFirewall(ctx, *fwSpec)
		if fwErr != nil {
			return result, fmt.Errorf("provision create firewall: %w (droplet %d created)", fwErr, droplet.ID)
		}
		result.FirewallID = fw.ID

		if attachErr := a.AttachFirewall(ctx, fw.ID, []int{droplet.ID}); attachErr != nil {
			return result, fmt.Errorf("provision attach firewall: %w (droplet %d, firewall %s)", attachErr, droplet.ID, fw.ID)
		}
	}

	return result, nil
}

// ProvisionWithDefaults provisions a droplet using the template spec and
// a default firewall. Convenience wrapper for the common case.
func (a *Adapter) ProvisionWithDefaults(ctx context.Context, tmpl provider.ProvisionTemplate, nodeName string, userData string) (ProvisionResult, error) {
	spec := provider.DropletSpec{
		Name:     nodeName,
		Region:   tmpl.Region,
		SizeSlug: tmpl.SizeSlug,
		ImageID:  tmpl.ImageID,
		Tags:     tmpl.Tags,
		UserData: userData,
	}

	fwSpec := DefaultFirewallSpec(nodeName)
	return a.Provision(ctx, spec, &fwSpec)
}
