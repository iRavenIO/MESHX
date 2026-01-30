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

const hetznerAPIBase = "https://api.hetzner.cloud/v1"

// HetznerProvider implements Provider for Hetzner Cloud.
type HetznerProvider struct {
	token  string
	client *http.Client
}

// NewHetzner creates a new Hetzner provider.
func NewHetzner(token string) *HetznerProvider {
	return &HetznerProvider{
		token: token,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (p *HetznerProvider) Name() string {
	return "hetzner"
}

func (p *HetznerProvider) doRequest(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, hetznerAPIBase+path, body)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Content-Type", "application/json")

	return p.client.Do(req)
}

func (p *HetznerProvider) Validate(ctx context.Context) error {
	resp, err := p.doRequest(ctx, "GET", "/servers", nil)
	if err != nil {
		return NewProviderError("hetzner", "request_failed", "failed to validate token", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 401 {
		return NewProviderError("hetzner", "unauthorized", "invalid API token", nil)
	}
	if resp.StatusCode != 200 {
		return NewProviderError("hetzner", "api_error", fmt.Sprintf("unexpected status: %d", resp.StatusCode), nil)
	}

	return nil
}

func (p *HetznerProvider) ListRegions(ctx context.Context) ([]Region, error) {
	resp, err := p.doRequest(ctx, "GET", "/locations", nil)
	if err != nil {
		return nil, NewProviderError("hetzner", "request_failed", "failed to list locations", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Locations []struct {
			ID          int    `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Country     string `json:"country"`
			City        string `json:"city"`
		} `json:"locations"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("hetzner", "decode_error", "failed to decode response", err)
	}

	regions := make([]Region, len(result.Locations))
	for i, loc := range result.Locations {
		regions[i] = Region{
			Slug:      loc.Name,
			Name:      fmt.Sprintf("%s (%s)", loc.City, loc.Description),
			Country:   loc.Country,
			Available: true,
		}
	}

	return regions, nil
}

func (p *HetznerProvider) ListSizes(ctx context.Context, region string) ([]Size, error) {
	resp, err := p.doRequest(ctx, "GET", "/server_types", nil)
	if err != nil {
		return nil, NewProviderError("hetzner", "request_failed", "failed to list server types", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		ServerTypes []struct {
			ID          int     `json:"id"`
			Name        string  `json:"name"`
			Description string  `json:"description"`
			Cores       int     `json:"cores"`
			Memory      float64 `json:"memory"`
			Disk        int     `json:"disk"`
			Prices      []struct {
				Location     string `json:"location"`
				PriceHourly  struct{ Gross string } `json:"price_hourly"`
				PriceMonthly struct{ Gross string } `json:"price_monthly"`
			} `json:"prices"`
		} `json:"server_types"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("hetzner", "decode_error", "failed to decode response", err)
	}

	var sizes []Size
	for _, st := range result.ServerTypes {
		var priceHourly, priceMonthly float64
		for _, price := range st.Prices {
			if region == "" || price.Location == region {
				fmt.Sscanf(price.PriceHourly.Gross, "%f", &priceHourly)
				fmt.Sscanf(price.PriceMonthly.Gross, "%f", &priceMonthly)
				break
			}
		}

		sizes = append(sizes, Size{
			Slug:         st.Name,
			Name:         st.Description,
			CPUs:         st.Cores,
			MemoryMB:     int(st.Memory * 1024),
			DiskGB:       st.Disk,
			PriceHourly:  priceHourly,
			PriceMonthly: priceMonthly,
			Available:    true,
		})
	}

	return sizes, nil
}

func (p *HetznerProvider) ListImages(ctx context.Context) ([]Image, error) {
	resp, err := p.doRequest(ctx, "GET", "/images?type=system", nil)
	if err != nil {
		return nil, NewProviderError("hetzner", "request_failed", "failed to list images", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Images []struct {
			ID          int       `json:"id"`
			Name        string    `json:"name"`
			Description string    `json:"description"`
			Type        string    `json:"type"`
			OSFlavor    string    `json:"os_flavor"`
			OSVersion   string    `json:"os_version"`
			CreatedAt   time.Time `json:"created"`
		} `json:"images"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("hetzner", "decode_error", "failed to decode response", err)
	}

	var images []Image
	for _, img := range result.Images {
		images = append(images, Image{
			Slug:         img.Name,
			Name:         img.Description,
			Distribution: img.OSFlavor,
			Version:      img.OSVersion,
			Type:         img.Type,
			CreatedAt:    img.CreatedAt,
		})
	}

	return images, nil
}

func (p *HetznerProvider) ListSSHKeys(ctx context.Context) ([]SSHKey, error) {
	resp, err := p.doRequest(ctx, "GET", "/ssh_keys", nil)
	if err != nil {
		return nil, NewProviderError("hetzner", "request_failed", "failed to list SSH keys", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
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
		return nil, NewProviderError("hetzner", "decode_error", "failed to decode response", err)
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

// CreateSSHKey creates a new SSH key on Hetzner.
func (p *HetznerProvider) CreateSSHKey(ctx context.Context, name, publicKey string) (*SSHKey, error) {
	payload := map[string]string{
		"name":       name,
		"public_key": publicKey,
	}

	body, _ := json.Marshal(payload)
	resp, err := p.doRequest(ctx, "POST", "/ssh_keys", strings.NewReader(string(body)))
	if err != nil {
		return nil, NewProviderError("hetzner", "request_failed", "failed to create SSH key", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 201 {
		body, _ := io.ReadAll(resp.Body)
		return nil, NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d, body: %s", resp.StatusCode, string(body)), nil)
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
		return nil, NewProviderError("hetzner", "decode_error", "failed to decode response", err)
	}

	return &SSHKey{
		ID:          fmt.Sprintf("%d", result.SSHKey.ID),
		Name:        result.SSHKey.Name,
		Fingerprint: result.SSHKey.Fingerprint,
		PublicKey:   result.SSHKey.PublicKey,
	}, nil
}

func (p *HetznerProvider) CreateServer(ctx context.Context, spec ServerSpec) (*Server, error) {
	var sshKeyIDs []int
	for _, id := range spec.SSHKeyIDs {
		var intID int
		fmt.Sscanf(id, "%d", &intID)
		if intID > 0 {
			sshKeyIDs = append(sshKeyIDs, intID)
		}
	}

	payload := map[string]interface{}{
		"name":        spec.Name,
		"server_type": spec.Size,
		"location":    spec.Region,
		"image":       spec.Image,
		"ssh_keys":    sshKeyIDs,
		"user_data":   spec.UserData,
		"labels":      map[string]string{},
	}

	body, _ := json.Marshal(payload)
	resp, err := p.doRequest(ctx, "POST", "/servers", strings.NewReader(string(body)))
	if err != nil {
		return nil, NewProviderError("hetzner", "request_failed", "failed to create server", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 201 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d, body: %s", resp.StatusCode, string(bodyBytes)), nil)
	}

	var result struct {
		Server hzServer `json:"server"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("hetzner", "decode_error", "failed to decode response", err)
	}

	return p.hzServerToServer(&result.Server), nil
}

func (p *HetznerProvider) GetServer(ctx context.Context, id string) (*Server, error) {
	resp, err := p.doRequest(ctx, "GET", "/servers/"+id, nil)
	if err != nil {
		return nil, NewProviderError("hetzner", "request_failed", "failed to get server", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 404 {
		return nil, nil
	}
	if resp.StatusCode != 200 {
		return nil, NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Server hzServer `json:"server"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("hetzner", "decode_error", "failed to decode response", err)
	}

	return p.hzServerToServer(&result.Server), nil
}

func (p *HetznerProvider) ListServers(ctx context.Context) ([]Server, error) {
	resp, err := p.doRequest(ctx, "GET", "/servers?per_page=50", nil)
	if err != nil {
		return nil, NewProviderError("hetzner", "request_failed", "failed to list servers", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	var result struct {
		Servers []hzServer `json:"servers"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, NewProviderError("hetzner", "decode_error", "failed to decode response", err)
	}

	servers := make([]Server, len(result.Servers))
	for i := range result.Servers {
		servers[i] = *p.hzServerToServer(&result.Servers[i])
	}

	return servers, nil
}

func (p *HetznerProvider) DeleteServer(ctx context.Context, id string) error {
	resp, err := p.doRequest(ctx, "DELETE", "/servers/"+id, nil)
	if err != nil {
		return NewProviderError("hetzner", "request_failed", "failed to delete server", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 && resp.StatusCode != 404 {
		return NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	return nil
}

func (p *HetznerProvider) PowerOn(ctx context.Context, id string) error {
	return p.serverAction(ctx, id, "poweron")
}

func (p *HetznerProvider) PowerOff(ctx context.Context, id string) error {
	return p.serverAction(ctx, id, "poweroff")
}

func (p *HetznerProvider) Reboot(ctx context.Context, id string) error {
	return p.serverAction(ctx, id, "reboot")
}

// WaitForActive waits for a server to be active and have an IP address.
func (p *HetznerProvider) WaitForActive(ctx context.Context, id string, timeout time.Duration) (*Server, error) {
	deadline := time.Now().Add(timeout)
	pollInterval := 3 * time.Second

	for {
		if time.Now().After(deadline) {
			return nil, NewProviderError("hetzner", "timeout", "timed out waiting for server to become active", nil)
		}

		server, err := p.GetServer(ctx, id)
		if err != nil {
			return nil, err
		}
		if server == nil {
			return nil, NewProviderError("hetzner", "not_found", "server not found", nil)
		}

		// Check if running and has IP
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

func (p *HetznerProvider) serverAction(ctx context.Context, id, action string) error {
	resp, err := p.doRequest(ctx, "POST", "/servers/"+id+"/actions/"+action, nil)
	if err != nil {
		return NewProviderError("hetzner", "request_failed", "failed to perform action", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 201 {
		return NewProviderError("hetzner", "api_error", fmt.Sprintf("status: %d", resp.StatusCode), nil)
	}

	return nil
}

type hzServer struct {
	ID         int       `json:"id"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	ServerType struct {
		Name   string `json:"name"`
		Cores  int    `json:"cores"`
		Memory int    `json:"memory"`
		Disk   int    `json:"disk"`
	} `json:"server_type"`
	Datacenter struct {
		Name     string `json:"name"`
		Location struct {
			Name string `json:"name"`
		} `json:"location"`
	} `json:"datacenter"`
	Image struct {
		Name string `json:"name"`
	} `json:"image"`
	PublicNet struct {
		IPv4 struct{ IP string } `json:"ipv4"`
		IPv6 struct{ IP string } `json:"ipv6"`
	} `json:"public_net"`
	PrivateNet []struct {
		IP string `json:"ip"`
	} `json:"private_net"`
	Created time.Time `json:"created"`
}

func (p *HetznerProvider) hzServerToServer(s *hzServer) *Server {
	srv := &Server{
		ID:         fmt.Sprintf("%d", s.ID),
		ProviderID: fmt.Sprintf("%d", s.ID),
		Name:       s.Name,
		Status:     ServerStatus(s.Status),
		Region:     s.Datacenter.Location.Name,
		Size:       s.ServerType.Name,
		Image:      s.Image.Name,
		IPv4:       s.PublicNet.IPv4.IP,
		IPv6:       s.PublicNet.IPv6.IP,
		CPUs:       s.ServerType.Cores,
		MemoryMB:   s.ServerType.Memory * 1024,
		DiskGB:     s.ServerType.Disk,
		CreatedAt:  s.Created,
	}

	if len(s.PrivateNet) > 0 {
		srv.PrivateIP = s.PrivateNet[0].IP
	}

	return srv
}
