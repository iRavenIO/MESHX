package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const doAPIBase = "https://api.digitalocean.com/v2"

// DigitalOceanProvider implements Provider for DigitalOcean.
type DigitalOceanProvider struct {
	token  string
	client *http.Client
}

// NewDigitalOcean creates a new DigitalOcean provider.
func NewDigitalOcean(token string) *DigitalOceanProvider {
	return &DigitalOceanProvider{
		token: token,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (p *DigitalOceanProvider) Name() string {
	return "digitalocean"
}

func (p *DigitalOceanProvider) doRequest(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, doAPIBase+path, body)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Content-Type", "application/json")

	return p.client.Do(req)
}

// Validate checks if the API token is valid.
func (p *DigitalOceanProvider) Validate(ctx context.Context) error {
	resp, err := p.doRequest(ctx, "GET", "/account", nil)
	if err != nil {
		return NewProviderError("digitalocean", "request_failed", "failed to validate token", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 401 {
		return NewProviderError("digitalocean", "unauthorized", "invalid API token", nil)
	}
	if resp.StatusCode != 200 {
		return NewProviderError("digitalocean", "api_error", fmt.Sprintf("unexpected status: %d", resp.StatusCode), nil)
	}

	return nil
}

// ListRegions returns available DigitalOcean regions.
func (p *DigitalOceanProvider) ListRegions(ctx context.Context) ([]Region, error) {
	resp, err := p.doRequest(ctx, "GET", "/regions", nil)
	if err != nil {
		return nil, NewProviderError("digitalocean", "request_failed", "failed to list regions", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Regions []struct {
			Slug      string   `json:"slug"`
			Name      string   `json:"name"`
			Available bool     `json:"available"`
			Features  []string `json:"features"`
		} `json:"regions"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("digitalocean", "decode_error", "failed to decode response", err)
	}

	regions := make([]Region, len(result.Regions))
	for i, r := range result.Regions {
		regions[i] = Region{
			Slug:      r.Slug,
			Name:      r.Name,
			Available: r.Available,
			Features:  r.Features,
		}
	}

	return regions, nil
}

// ListSizes returns available DigitalOcean droplet sizes.
func (p *DigitalOceanProvider) ListSizes(ctx context.Context, region string) ([]Size, error) {
	resp, err := p.doRequest(ctx, "GET", "/sizes", nil)
	if err != nil {
		return nil, NewProviderError("digitalocean", "request_failed", "failed to list sizes", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Sizes []struct {
			Slug         string   `json:"slug"`
			Memory       int      `json:"memory"`
			VCPUs        int      `json:"vcpus"`
			Disk         int      `json:"disk"`
			Transfer     float64  `json:"transfer"`
			PriceMonthly float64  `json:"price_monthly"`
			PriceHourly  float64  `json:"price_hourly"`
			Regions      []string `json:"regions"`
			Available    bool     `json:"available"`
			Description  string   `json:"description"`
		} `json:"sizes"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("digitalocean", "decode_error", "failed to decode response", err)
	}

	var sizes []Size
	for _, s := range result.Sizes {
		// Filter by region if specified
		if region != "" {
			found := false
			for _, r := range s.Regions {
				if r == region {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}

		sizes = append(sizes, Size{
			Slug:         s.Slug,
			Name:         s.Description,
			CPUs:         s.VCPUs,
			MemoryMB:     s.Memory,
			DiskGB:       s.Disk,
			TransferTB:   s.Transfer,
			PriceHourly:  s.PriceHourly,
			PriceMonthly: s.PriceMonthly,
			Available:    s.Available,
		})
	}

	return sizes, nil
}

// ListImages returns available DigitalOcean images.
func (p *DigitalOceanProvider) ListImages(ctx context.Context) ([]Image, error) {
	resp, err := p.doRequest(ctx, "GET", "/images?type=distribution", nil)
	if err != nil {
		return nil, NewProviderError("digitalocean", "request_failed", "failed to list images", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Images []struct {
			ID           int       `json:"id"`
			Name         string    `json:"name"`
			Slug         string    `json:"slug"`
			Distribution string    `json:"distribution"`
			Type         string    `json:"type"`
			MinDiskSize  int       `json:"min_disk_size"`
			CreatedAt    time.Time `json:"created_at"`
		} `json:"images"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("digitalocean", "decode_error", "failed to decode response", err)
	}

	var images []Image
	for _, img := range result.Images {
		if img.Slug == "" {
			continue // Skip images without slug
		}
		images = append(images, Image{
			Slug:         img.Slug,
			Name:         img.Name,
			Distribution: img.Distribution,
			Type:         img.Type,
			MinDiskGB:    img.MinDiskSize,
			CreatedAt:    img.CreatedAt,
		})
	}

	return images, nil
}

// ListSSHKeys returns available SSH keys.
func (p *DigitalOceanProvider) ListSSHKeys(ctx context.Context) ([]SSHKey, error) {
	resp, err := p.doRequest(ctx, "GET", "/account/keys", nil)
	if err != nil {
		return nil, NewProviderError("digitalocean", "request_failed", "failed to list SSH keys", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		SSHKeys []struct {
			ID          int    `json:"id"`
			Name        string `json:"name"`
			Fingerprint string `json:"fingerprint"`
			PublicKey   string `json:"public_key"`
		} `json:"ssh_keys"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("digitalocean", "decode_error", "failed to decode response", err)
	}

	keys := make([]SSHKey, len(result.SSHKeys))
	for i, k := range result.SSHKeys {
		keys[i] = SSHKey{
			ID:          fmt.Sprintf("%d", k.ID),
			Name:        k.Name,
			Fingerprint: k.Fingerprint,
			PublicKey:   k.PublicKey,
		}
	}

	return keys, nil
}

// CreateSSHKey creates a new SSH key on DigitalOcean.
func (p *DigitalOceanProvider) CreateSSHKey(ctx context.Context, name, publicKey string) (*SSHKey, error) {
	payload := map[string]string{
		"name":       name,
		"public_key": publicKey,
	}

	body, _ := json.Marshal(payload)
	resp, err := p.doRequest(ctx, "POST", "/account/keys", strings.NewReader(string(body)))
	if err != nil {
		return nil, NewProviderError("digitalocean", "request_failed", "failed to create SSH key", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 201 {
		body, _ := io.ReadAll(resp.Body)
		return nil, NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d, body: %s", resp.StatusCode, string(body)), nil)
	}

	var result struct {
		SSHKey struct {
			ID          int    `json:"id"`
			Name        string `json:"name"`
			Fingerprint string `json:"fingerprint"`
			PublicKey   string `json:"public_key"`
		} `json:"ssh_key"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("digitalocean", "decode_error", "failed to decode response", err)
	}

	return &SSHKey{
		ID:          fmt.Sprintf("%d", result.SSHKey.ID),
		Name:        result.SSHKey.Name,
		Fingerprint: result.SSHKey.Fingerprint,
		PublicKey:   result.SSHKey.PublicKey,
	}, nil
}

// CreateServer creates a new DigitalOcean droplet.
func (p *DigitalOceanProvider) CreateServer(ctx context.Context, spec ServerSpec) (*Server, error) {
	// Convert SSH key IDs to integers
	var sshKeyIDs []int
	for _, id := range spec.SSHKeyIDs {
		var intID int
		fmt.Sscanf(id, "%d", &intID)
		if intID > 0 {
			sshKeyIDs = append(sshKeyIDs, intID)
		}
	}

	payload := map[string]interface{}{
		"name":       spec.Name,
		"region":     spec.Region,
		"size":       spec.Size,
		"image":      spec.Image,
		"ssh_keys":   sshKeyIDs,
		"user_data":  spec.UserData,
		"tags":       spec.Tags,
		"ipv6":       spec.IPv6,
		"backups":    spec.Backups,
		"monitoring": spec.Monitoring,
	}

	body, _ := json.Marshal(payload)
	resp, err := p.doRequest(ctx, "POST", "/droplets", strings.NewReader(string(body)))
	if err != nil {
		return nil, NewProviderError("digitalocean", "request_failed", "failed to create droplet", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 202 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d, body: %s", resp.StatusCode, string(bodyBytes)), nil)
	}

	var result struct {
		Droplet doDroplet `json:"droplet"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("digitalocean", "decode_error", "failed to decode response", err)
	}

	return p.dropletToServer(&result.Droplet), nil
}

// GetServer returns a droplet by ID.
func (p *DigitalOceanProvider) GetServer(ctx context.Context, id string) (*Server, error) {
	resp, err := p.doRequest(ctx, "GET", "/droplets/"+id, nil)
	if err != nil {
		return nil, NewProviderError("digitalocean", "request_failed", "failed to get droplet", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 404 {
		return nil, nil
	}
	if resp.StatusCode != 200 {
		return nil, NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Droplet doDroplet `json:"droplet"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("digitalocean", "decode_error", "failed to decode response", err)
	}

	return p.dropletToServer(&result.Droplet), nil
}

// WaitForActive waits for a droplet to be active and have an IP address.
func (p *DigitalOceanProvider) WaitForActive(ctx context.Context, id string, timeout time.Duration) (*Server, error) {
	deadline := time.Now().Add(timeout)
	pollInterval := 3 * time.Second

	for {
		if time.Now().After(deadline) {
			return nil, NewProviderError("digitalocean", "timeout", "timed out waiting for droplet to become active", nil)
		}

		server, err := p.GetServer(ctx, id)
		if err != nil {
			return nil, err
		}
		if server == nil {
			return nil, NewProviderError("digitalocean", "not_found", "droplet not found", nil)
		}

		// Check if active and has IP
		if server.Status == ServerStatusActive && server.IPv4 != "" {
			return server, nil
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pollInterval):
			// Continue polling
		}
	}
}

// ListServers returns all droplets.
func (p *DigitalOceanProvider) ListServers(ctx context.Context) ([]Server, error) {
	resp, err := p.doRequest(ctx, "GET", "/droplets?per_page=200", nil)
	if err != nil {
		return nil, NewProviderError("digitalocean", "request_failed", "failed to list droplets", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Droplets []doDroplet `json:"droplets"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("digitalocean", "decode_error", "failed to decode response", err)
	}

	servers := make([]Server, len(result.Droplets))
	for i := range result.Droplets {
		servers[i] = *p.dropletToServer(&result.Droplets[i])
	}

	return servers, nil
}

// DeleteServer deletes a droplet.
func (p *DigitalOceanProvider) DeleteServer(ctx context.Context, id string) error {
	resp, err := p.doRequest(ctx, "DELETE", "/droplets/"+id, nil)
	if err != nil {
		return NewProviderError("digitalocean", "request_failed", "failed to delete droplet", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 204 && resp.StatusCode != 404 {
		return NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	return nil
}

// PowerOn powers on a droplet.
func (p *DigitalOceanProvider) PowerOn(ctx context.Context, id string) error {
	return p.dropletAction(ctx, id, "power_on")
}

// PowerOff powers off a droplet.
func (p *DigitalOceanProvider) PowerOff(ctx context.Context, id string) error {
	return p.dropletAction(ctx, id, "power_off")
}

// Reboot reboots a droplet.
func (p *DigitalOceanProvider) Reboot(ctx context.Context, id string) error {
	return p.dropletAction(ctx, id, "reboot")
}

func (p *DigitalOceanProvider) dropletAction(ctx context.Context, id, action string) error {
	body := fmt.Sprintf(`{"type":"%s"}`, action)
	resp, err := p.doRequest(ctx, "POST", "/droplets/"+id+"/actions", strings.NewReader(body))
	if err != nil {
		return NewProviderError("digitalocean", "request_failed", "failed to perform action", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 201 {
		return NewProviderError("digitalocean", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	return nil
}

// doDroplet represents a DigitalOcean droplet in API responses.
type doDroplet struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Memory    int       `json:"memory"`
	VCPUs     int       `json:"vcpus"`
	Disk      int       `json:"disk"`
	Region    doRegion  `json:"region"`
	Image     doImage   `json:"image"`
	Size      doSize    `json:"size"`
	Tags      []string  `json:"tags"`
	Networks  doNetwork `json:"networks"`
	CreatedAt time.Time `json:"created_at"`
}

type doRegion struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type doImage struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Slug         string `json:"slug"`
	Distribution string `json:"distribution"`
}

type doSize struct {
	Slug string `json:"slug"`
}

type doNetwork struct {
	V4 []struct {
		IPAddress string `json:"ip_address"`
		Type      string `json:"type"`
	} `json:"v4"`
	V6 []struct {
		IPAddress string `json:"ip_address"`
		Type      string `json:"type"`
	} `json:"v6"`
}

func (p *DigitalOceanProvider) dropletToServer(d *doDroplet) *Server {
	s := &Server{
		ID:         fmt.Sprintf("%d", d.ID),
		ProviderID: fmt.Sprintf("%d", d.ID),
		Name:       d.Name,
		Status:     ServerStatus(d.Status),
		Region:     d.Region.Slug,
		Size:       d.Size.Slug,
		Image:      d.Image.Slug,
		CPUs:       d.VCPUs,
		MemoryMB:   d.Memory,
		DiskGB:     d.Disk,
		Tags:       d.Tags,
		CreatedAt:  d.CreatedAt,
	}

	// Extract IPs
	for _, v4 := range d.Networks.V4 {
		if v4.Type == "public" {
			s.IPv4 = v4.IPAddress
		} else if v4.Type == "private" {
			s.PrivateIP = v4.IPAddress
		}
	}
	for _, v6 := range d.Networks.V6 {
		if v6.Type == "public" {
			s.IPv6 = v6.IPAddress
		}
	}

	return s
}
