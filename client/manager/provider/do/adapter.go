package do

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/iRavenIO/MESHX/client/manager/provider"
)

const defaultBaseURL = "https://api.digitalocean.com/v2"

// Adapter implements DigitalOcean API operations using
// provider-neutral types. All errors have tokens redacted.
type Adapter struct {
	client    *http.Client
	baseURL   string
	tokenFunc func(ctx context.Context) (string, error)
}

// NewAdapter constructs an Adapter. tokenFunc retrieves the bearer token;
// if client is nil, http.DefaultClient is used.
func NewAdapter(tokenFunc func(ctx context.Context) (string, error), client *http.Client) *Adapter {
	if client == nil {
		client = http.DefaultClient
	}
	return &Adapter{
		client:    client,
		baseURL:   defaultBaseURL,
		tokenFunc: tokenFunc,
	}
}

// WithBaseURL overrides the API base URL (used for testing).
func (a *Adapter) WithBaseURL(url string) {
	a.baseURL = strings.TrimRight(url, "/")
}

// ─── internal DO response types ────────────────────────────────────────────

type doRegion struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Avail bool   `json:"available"`
}

type doRegionsResp struct {
	Regions []doRegion `json:"regions"`
}

type doSize struct {
	Slug    string  `json:"slug"`
	Memory  float64 `json:"memory"` // MB in DO API
	Vcpus   int     `json:"vcpus"`
	Disk    int     `json:"disk"`
	Avail   bool    `json:"available"`
	Price   float64 `json:"price_monthly"`
}

type doSizesResp struct {
	Sizes []doSize `json:"sizes"`
}

type doImage struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Distribution string `json:"distribution"`
	MinDiskGB    int    `json:"min_disk_gb"`
	Type         string `json:"type"`
	Status       string `json:"status"`
}

type doImagesResp struct {
	Images []doImage `json:"images"`
}

type doNetwork struct {
	V4 []struct {
		IPAddress string `json:"ip_address"`
		Type      string `json:"type"`
	} `json:"v4"`
}

type doDroplet struct {
	ID       int        `json:"id"`
	Name     string     `json:"name"`
	Status   string     `json:"status"`
	Region   doRegion   `json:"region"`
	Size     doSize     `json:"size"`
	SizeSlug string     `json:"size_slug"`
	Image    doImage    `json:"image"`
	Networks doNetwork  `json:"networks"`
	Tags     []string   `json:"tags"`
}

type doDropletResp struct {
	Droplet doDroplet `json:"droplet"`
}

type doDropletCreateReq struct {
	Name     string   `json:"name"`
	Region   string   `json:"region"`
	Size     string   `json:"size"`
	Image    int      `json:"image"`
	Tags     []string `json:"tags"`
	UserData string   `json:"user_data,omitempty"`
}

type doFirewallRule struct {
	Protocol     string   `json:"protocol"`
	Ports        string   `json:"ports,omitempty"`
	Sources      *doFWSrc `json:"sources,omitempty"`
	Destinations *doFWSrc `json:"destinations,omitempty"`
}

type doFWSrc struct {
	Addresses []string `json:"addresses,omitempty"`
}

type doFirewall struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	InboundRules  []doFirewallRule `json:"inbound_rules"`
	OutboundRules []doFirewallRule `json:"outbound_rules"`
	DropletIDs    []int            `json:"droplet_ids"`
}

type doFirewallResp struct {
	Firewall doFirewall `json:"firewall"`
}

type doFirewallCreateReq struct {
	Name          string           `json:"name"`
	InboundRules  []doFirewallRule `json:"inbound_rules"`
	OutboundRules []doFirewallRule `json:"outbound_rules"`
}

type doFirewallAttachReq struct {
	DropletIDs []int `json:"droplet_ids"`
}

type doAPIError struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

// ─── HTTP helper ───────────────────────────────────────────────────────────

func (a *Adapter) doRequest(ctx context.Context, method, path string, body interface{}) ([]byte, error) {
	token, err := a.tokenFunc(ctx)
	if err != nil {
		return nil, err
	}

	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, redactToken(fmt.Errorf("marshal request: %w", err), token)
		}
		reqBody = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, reqBody)
	if err != nil {
		return nil, redactToken(fmt.Errorf("create request: %w", err), token)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, redactToken(fmt.Errorf("HTTP %s %s: %w", method, path, err), token)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, redactToken(fmt.Errorf("read response: %w", err), token)
	}

	if resp.StatusCode >= 400 {
		var apiErr doAPIError
		if json.Unmarshal(respBody, &apiErr) == nil && apiErr.Message != "" {
			return nil, redactToken(&provider.StatusError{
				StatusCode: resp.StatusCode,
				Message:    apiErr.Message,
			}, token)
		}
		return nil, redactToken(&provider.StatusError{
			StatusCode: resp.StatusCode,
			Message:    string(respBody),
		}, token)
	}

	return respBody, nil
}

// ─── Region / Size / Image ─────────────────────────────────────────────────

// ListRegions returns all available regions from DigitalOcean.
func (a *Adapter) ListRegions(ctx context.Context) ([]provider.Region, error) {
	data, err := a.doRequest(ctx, "GET", "/regions?per_page=100", nil)
	if err != nil {
		return nil, fmt.Errorf("list regions: %w", err)
	}
	var resp doRegionsResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode regions: %w", err)
	}
	out := make([]provider.Region, 0, len(resp.Regions))
	for _, r := range resp.Regions {
		// Only include available regions
		if !r.Avail {
			continue
		}
		out = append(out, provider.Region{
			Slug:      r.Slug,
			Name:      r.Name,
			Available: r.Avail,
		})
	}
	return out, nil
}

// ListSizes returns all available VM sizes.
func (a *Adapter) ListSizes(ctx context.Context) ([]provider.Size, error) {
	data, err := a.doRequest(ctx, "GET", "/sizes?per_page=200", nil)
	if err != nil {
		return nil, fmt.Errorf("list sizes: %w", err)
	}
	var resp doSizesResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode sizes: %w", err)
	}
	out := make([]provider.Size, 0, len(resp.Sizes))
	for _, s := range resp.Sizes {
		// Only include available sizes
		if !s.Avail {
			continue
		}
		out = append(out, provider.Size{
			Slug:        s.Slug,
			VCPUs:       s.Vcpus,
			MemoryGB:    s.Memory / 1024, // DO reports MB
			DiskGB:      s.Disk,
			CostMonthly: s.Price,
			Available:   s.Avail,
		})
	}
	return out, nil
}

// ListImages returns distribution images (Ubuntu, Debian, CentOS, etc).
// Filters to only show available distribution images, not user snapshots.
func (a *Adapter) ListImages(ctx context.Context) ([]provider.Image, error) {
	// Use type=distribution to only get OS images, not user snapshots
	// Use per_page=200 to get more results (default is 20)
	data, err := a.doRequest(ctx, "GET", "/images?type=distribution&per_page=200", nil)
	if err != nil {
		return nil, fmt.Errorf("list images: %w", err)
	}
	var resp doImagesResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode images: %w", err)
	}
	out := make([]provider.Image, 0, len(resp.Images))
	for _, img := range resp.Images {
		// Only include available images
		if img.Status != "available" {
			continue
		}
		out = append(out, provider.Image{
			ID:           img.ID,
			Name:         img.Name,
			Distribution: img.Distribution,
			MinDiskGB:    img.MinDiskGB,
			Type:         img.Type,
			Status:       img.Status,
		})
	}
	return out, nil
}

// ─── Droplet CRUD ──────────────────────────────────────────────────────────

// CreateDroplet provisions a new droplet. The meshx-managed tag is
// automatically added to the tag list.
func (a *Adapter) CreateDroplet(ctx context.Context, spec provider.DropletSpec) (provider.Droplet, error) {
	reqBody := doDropletCreateReq{
		Name:     spec.Name,
		Region:   spec.Region,
		Size:     spec.SizeSlug,
		Image:    spec.ImageID,
		Tags:     ensureMeshxTags(spec.Tags),
		UserData: spec.UserData,
	}
	data, err := a.doRequest(ctx, "POST", "/droplets", reqBody)
	if err != nil {
		return provider.Droplet{}, fmt.Errorf("create droplet: %w", err)
	}
	var resp doDropletResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return provider.Droplet{}, fmt.Errorf("decode droplet: %w", err)
	}
	return doDropletToProvider(resp.Droplet), nil
}

// GetDroplet fetches a droplet by ID.
func (a *Adapter) GetDroplet(ctx context.Context, id int) (provider.Droplet, error) {
	data, err := a.doRequest(ctx, "GET", fmt.Sprintf("/droplets/%d", id), nil)
	if err != nil {
		return provider.Droplet{}, fmt.Errorf("get droplet %d: %w", id, err)
	}
	var resp doDropletResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return provider.Droplet{}, fmt.Errorf("decode droplet: %w", err)
	}
	return doDropletToProvider(resp.Droplet), nil
}

// DeleteDroplet destroys a droplet by ID.
func (a *Adapter) DeleteDroplet(ctx context.Context, id int) error {
	_, err := a.doRequest(ctx, "DELETE", fmt.Sprintf("/droplets/%d", id), nil)
	if err != nil {
		return fmt.Errorf("delete droplet %d: %w", id, err)
	}
	return nil
}

// ─── Firewall ──────────────────────────────────────────────────────────────

// CreateFirewall creates a new firewall.
func (a *Adapter) CreateFirewall(ctx context.Context, spec provider.FirewallSpec) (provider.Firewall, error) {
	reqBody := doFirewallCreateReq{
		Name:          spec.Name,
		InboundRules:  toDoRules(spec.InboundRules),
		OutboundRules: toDoRules(spec.OutboundRules),
	}
	data, err := a.doRequest(ctx, "POST", "/firewalls", reqBody)
	if err != nil {
		return provider.Firewall{}, fmt.Errorf("create firewall: %w", err)
	}
	var resp doFirewallResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return provider.Firewall{}, fmt.Errorf("decode firewall: %w", err)
	}
	return doFirewallToProvider(resp.Firewall), nil
}

// AttachFirewall adds droplets to an existing firewall.
func (a *Adapter) AttachFirewall(ctx context.Context, firewallID string, dropletIDs []int) error {
	reqBody := doFirewallAttachReq{DropletIDs: dropletIDs}
	_, err := a.doRequest(ctx, "POST", fmt.Sprintf("/firewalls/%s/droplets", firewallID), reqBody)
	if err != nil {
		return fmt.Errorf("attach firewall %s: %w", firewallID, err)
	}
	return nil
}

// ─── conversion helpers ────────────────────────────────────────────────────

func doDropletToProvider(d doDroplet) provider.Droplet {
	nets := make([]provider.NetworkV4, 0, len(d.Networks.V4))
	for _, n := range d.Networks.V4 {
		nets = append(nets, provider.NetworkV4{
			IPAddress: n.IPAddress,
			Type:      n.Type,
		})
	}
	// Handle size_slug - use Size.Slug as fallback if SizeSlug is empty
	sizeSlug := d.SizeSlug
	if sizeSlug == "" {
		sizeSlug = d.Size.Slug
	}
	return provider.Droplet{
		ID:         d.ID,
		Name:       d.Name,
		Status:     d.Status,
		Region:     d.Region.Slug,
		SizeSlug:   sizeSlug,
		ImageID:    d.Image.ID,
		NetworksV4: nets,
		Tags:       d.Tags,
	}
}

func doFirewallToProvider(f doFirewall) provider.Firewall {
	return provider.Firewall{
		ID:            f.ID,
		Name:          f.Name,
		InboundRules:  fromDoRules(f.InboundRules),
		OutboundRules: fromDoRules(f.OutboundRules),
		DropletIDs:    f.DropletIDs,
	}
}

func toDoRules(rules []provider.FirewallRule) []doFirewallRule {
	out := make([]doFirewallRule, 0, len(rules))
	for _, r := range rules {
		dr := doFirewallRule{
			Protocol: r.Protocol,
			Ports:    r.Ports,
		}
		if len(r.Sources) > 0 {
			dr.Sources = &doFWSrc{Addresses: r.Sources}
		}
		if len(r.Destinations) > 0 {
			dr.Destinations = &doFWSrc{Addresses: r.Destinations}
		}
		out = append(out, dr)
	}
	return out
}

func fromDoRules(rules []doFirewallRule) []provider.FirewallRule {
	out := make([]provider.FirewallRule, 0, len(rules))
	for _, r := range rules {
		pr := provider.FirewallRule{
			Protocol: r.Protocol,
			Ports:    r.Ports,
		}
		if r.Sources != nil {
			pr.Sources = r.Sources.Addresses
		}
		if r.Destinations != nil {
			pr.Destinations = r.Destinations.Addresses
		}
		out = append(out, pr)
	}
	return out
}

// ensureMeshxTags returns a copy of tags with "meshx-managed" added
// if not already present. The original slice is never modified.
func ensureMeshxTags(tags []string) []string {
	for _, t := range tags {
		if t == "meshx-managed" {
			// Already present — return a copy for safety.
			cp := make([]string, len(tags))
			copy(cp, tags)
			return cp
		}
	}
	cp := make([]string, len(tags), len(tags)+1)
	copy(cp, tags)
	cp = append(cp, "meshx-managed")
	return cp
}

// ValidatePermissions performs a lightweight check that the configured
// token has the minimum required scopes by calling list endpoints.
func (a *Adapter) ValidatePermissions(ctx context.Context) error {
	endpoints := []string{"/regions", "/sizes", "/images"}
	for _, ep := range endpoints {
		if _, err := a.doRequest(ctx, "GET", ep, nil); err != nil {
			return fmt.Errorf("validate permissions (%s): %w", ep, err)
		}
	}
	return nil
}

// ─── Droplet List ─────────────────────────────────────────────────────────

// doDropletsResp is the response for listing droplets.
type doDropletsResp struct {
	Droplets []doDropletFull `json:"droplets"`
}

// doDropletFull has the full droplet structure from the list API.
type doDropletFull struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	CreatedAt string    `json:"created_at"`
	Region    doRegFull `json:"region"`
	Size      struct {
		Slug string `json:"slug"`
	} `json:"size"`
	Image struct {
		ID           int    `json:"id"`
		Name         string `json:"name"`
		Distribution string `json:"distribution"`
	} `json:"image"`
	Networks doNetwork `json:"networks"`
	Tags     []string  `json:"tags"`
}

// doRegFull is the region object in a droplet response.
type doRegFull struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// ListDroplets returns all droplets (optionally filtered by tag).
func (a *Adapter) ListDroplets(ctx context.Context, tag string) ([]provider.Droplet, error) {
	path := "/droplets?per_page=200"
	if tag != "" {
		path += "&tag_name=" + tag
	}

	data, err := a.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("list droplets: %w", err)
	}
	var resp doDropletsResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode droplets: %w", err)
	}
	out := make([]provider.Droplet, 0, len(resp.Droplets))
	for _, d := range resp.Droplets {
		nets := make([]provider.NetworkV4, 0, len(d.Networks.V4))
		for _, n := range d.Networks.V4 {
			nets = append(nets, provider.NetworkV4{
				IPAddress: n.IPAddress,
				Type:      n.Type,
			})
		}
		out = append(out, provider.Droplet{
			ID:         d.ID,
			Name:       d.Name,
			Status:     d.Status,
			Region:     d.Region.Slug,
			SizeSlug:   d.Size.Slug,
			ImageID:    d.Image.ID,
			NetworksV4: nets,
			Tags:       d.Tags,
		})
	}
	return out, nil
}

// ListMeshxDroplets returns only droplets tagged with "meshx-managed".
func (a *Adapter) ListMeshxDroplets(ctx context.Context) ([]provider.Droplet, error) {
	return a.ListDroplets(ctx, "meshx-managed")
}

