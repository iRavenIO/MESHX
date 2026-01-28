// Package provider defines provider-neutral cloud infrastructure types.
//
// All cloud provider adapters (DigitalOcean, AWS, GCP, etc.) translate
// their native API responses into these types. This allows the manager
// to operate across providers without provider-specific dependencies
// in workflow or activation logic.
package provider

import "time"

// Region represents a cloud provider region.
type Region struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Available  bool   `json:"available"`
	Datacenter string `json:"datacenter,omitempty"`
}

// Size represents a VM size option.
type Size struct {
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	VCPUs       int     `json:"vcpus"`
	MemoryGB    float64 `json:"memory_gb"`
	DiskGB      int     `json:"disk_gb"`
	CostMonthly float64 `json:"cost_monthly"`
	Available   bool    `json:"available"`
}

// Image represents an OS image available for VM creation.
type Image struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Distribution string `json:"distribution"`
	MinDiskGB    int    `json:"min_disk_gb"`
	Type         string `json:"type"`   // "snapshot", "distribution"
	Status       string `json:"status"` // "available"
}

// NetworkV4 represents an IPv4 network interface on a VM.
type NetworkV4 struct {
	IPAddress string `json:"ip_address"`
	Type      string `json:"type"` // "public", "private"
}

// Droplet represents a cloud VM instance.
type Droplet struct {
	ID         int         `json:"id"`
	Name       string      `json:"name"`
	Status     string      `json:"status"` // "new", "active", "off", "archive"
	Region     string      `json:"region"`
	SizeSlug   string      `json:"size_slug"`
	ImageID    int         `json:"image_id"`
	NetworksV4 []NetworkV4 `json:"networks_v4"`
	Tags       []string    `json:"tags"`
	CreatedAt  time.Time   `json:"created_at"`
}

// DropletSpec describes a new VM to create.
type DropletSpec struct {
	Name     string   `json:"name"`
	Region   string   `json:"region"`
	SizeSlug string   `json:"size"`
	ImageID  int      `json:"image"`
	Tags     []string `json:"tags"`
	UserData string   `json:"user_data,omitempty"`
}

// FirewallRule represents a single inbound or outbound firewall rule.
type FirewallRule struct {
	Protocol     string   `json:"protocol"`     // "tcp", "udp", "icmp"
	Ports        string   `json:"ports"`        // "80", "80:90", or "" for icmp
	Sources      []string `json:"sources"`      // CIDR like "0.0.0.0/0"
	Destinations []string `json:"destinations"` // CIDR like "0.0.0.0/0"
}

// Firewall represents a cloud firewall.
type Firewall struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	InboundRules  []FirewallRule `json:"inbound_rules"`
	OutboundRules []FirewallRule `json:"outbound_rules"`
	DropletIDs    []int          `json:"droplet_ids"`
	CreatedAt     time.Time      `json:"created_at"`
}

// FirewallSpec describes a new firewall to create.
type FirewallSpec struct {
	Name          string         `json:"name"`
	InboundRules  []FirewallRule `json:"inbound_rules"`
	OutboundRules []FirewallRule `json:"outbound_rules"`
}
