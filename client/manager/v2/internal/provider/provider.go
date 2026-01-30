// Package provider defines interfaces and types for cloud provider integrations.
package provider

import (
	"context"
	"time"
)

// Provider is the interface that all cloud providers must implement.
type Provider interface {
	// Name returns the provider name (e.g., "digitalocean", "aws").
	Name() string

	// Validate checks if the credentials are valid.
	Validate(ctx context.Context) error

	// ListRegions returns available regions.
	ListRegions(ctx context.Context) ([]Region, error)

	// ListSizes returns available server sizes for a region.
	ListSizes(ctx context.Context, region string) ([]Size, error)

	// ListImages returns available OS images.
	ListImages(ctx context.Context) ([]Image, error)

	// ListSSHKeys returns available SSH keys.
	ListSSHKeys(ctx context.Context) ([]SSHKey, error)

	// CreateSSHKey creates a new SSH key on the provider.
	CreateSSHKey(ctx context.Context, name, publicKey string) (*SSHKey, error)

	// CreateServer creates a new server.
	CreateServer(ctx context.Context, spec ServerSpec) (*Server, error)

	// GetServer returns server details by ID.
	GetServer(ctx context.Context, id string) (*Server, error)

	// ListServers returns all servers.
	ListServers(ctx context.Context) ([]Server, error)

	// DeleteServer deletes a server by ID.
	DeleteServer(ctx context.Context, id string) error

	// PowerOn powers on a server.
	PowerOn(ctx context.Context, id string) error

	// PowerOff powers off a server.
	PowerOff(ctx context.Context, id string) error

	// Reboot reboots a server.
	Reboot(ctx context.Context, id string) error

	// WaitForActive waits for a server to be active and have an IP address.
	// Returns the updated server with IP information.
	WaitForActive(ctx context.Context, id string, timeout time.Duration) (*Server, error)
}

// Region represents a geographic region/datacenter.
type Region struct {
	Slug      string   `json:"slug"`
	Name      string   `json:"name"`
	Country   string   `json:"country,omitempty"`
	Available bool     `json:"available"`
	Features  []string `json:"features,omitempty"`
}

// Size represents a server size/type.
type Size struct {
	Slug         string  `json:"slug"`
	Name         string  `json:"name"`
	CPUs         int     `json:"cpus"`
	MemoryMB     int     `json:"memory_mb"`
	DiskGB       int     `json:"disk_gb"`
	TransferTB   float64 `json:"transfer_tb,omitempty"`
	PriceHourly  float64 `json:"price_hourly"`
	PriceMonthly float64 `json:"price_monthly"`
	Available    bool    `json:"available"`
}

// Image represents an OS image.
type Image struct {
	Slug         string    `json:"slug"`
	Name         string    `json:"name"`
	Distribution string    `json:"distribution,omitempty"`
	Version      string    `json:"version,omitempty"`
	Type         string    `json:"type"` // "base", "snapshot", "custom"
	MinDiskGB    int       `json:"min_disk_gb,omitempty"`
	CreatedAt    time.Time `json:"created_at,omitempty"`
}

// SSHKey represents an SSH public key.
type SSHKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"public_key,omitempty"`
}

// ServerSpec specifies a server to be created.
type ServerSpec struct {
	Name       string   `json:"name"`
	Region     string   `json:"region"`
	Size       string   `json:"size"`
	Image      string   `json:"image"`
	SSHKeyIDs  []string `json:"ssh_key_ids,omitempty"`
	UserData   string   `json:"user_data,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	VPCNetwork string   `json:"vpc_network,omitempty"`
	IPv6       bool     `json:"ipv6,omitempty"`
	Backups    bool     `json:"backups,omitempty"`
	Monitoring bool     `json:"monitoring,omitempty"`
}

// ServerStatus represents the status of a server.
type ServerStatus string

const (
	ServerStatusNew      ServerStatus = "new"
	ServerStatusActive   ServerStatus = "active"
	ServerStatusOff      ServerStatus = "off"
	ServerStatusArchived ServerStatus = "archived"
	ServerStatusError    ServerStatus = "error"
)

// Server represents a cloud server instance.
type Server struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Status     ServerStatus `json:"status"`
	Region     string       `json:"region"`
	Size       string       `json:"size"`
	Image      string       `json:"image"`
	IPv4       string       `json:"ipv4,omitempty"`
	IPv6       string       `json:"ipv6,omitempty"`
	PrivateIP  string       `json:"private_ip,omitempty"`
	CPUs       int          `json:"cpus"`
	MemoryMB   int          `json:"memory_mb"`
	DiskGB     int          `json:"disk_gb"`
	Tags       []string     `json:"tags,omitempty"`
	CreatedAt  time.Time    `json:"created_at"`
	ProviderID string       `json:"provider_id,omitempty"` // Original ID from provider
}

// ProviderError represents an error from a provider.
type ProviderError struct {
	Provider string
	Code     string
	Message  string
	Err      error
}

func (e *ProviderError) Error() string {
	if e.Err != nil {
		return e.Provider + ": " + e.Message + ": " + e.Err.Error()
	}
	return e.Provider + ": " + e.Message
}

func (e *ProviderError) Unwrap() error {
	return e.Err
}

// NewProviderError creates a new ProviderError.
func NewProviderError(provider, code, message string, err error) *ProviderError {
	return &ProviderError{
		Provider: provider,
		Code:     code,
		Message:  message,
		Err:      err,
	}
}
