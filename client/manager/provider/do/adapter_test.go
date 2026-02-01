package do

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/provider"
)

// ─── test helpers ──────────────────────────────────────────────────────────

func testAdapter(t *testing.T, handler http.Handler) *Adapter {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	a := NewAdapter(func(_ context.Context) (string, error) {
		return "test-token", nil
	}, srv.Client())
	a.WithBaseURL(srv.URL)
	return a
}

func mustJSON(v interface{}) []byte {
	data, _ := json.Marshal(v)
	return data
}

// ─── ListRegions ───────────────────────────────────────────────────────────

func TestListRegions_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/regions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doRegionsResp{
			Regions: []doRegion{
				{Slug: "nyc1", Name: "New York 1", Avail: true},
				{Slug: "fra1", Name: "Frankfurt 1", Avail: true},
			},
		})
	})

	a := testAdapter(t, handler)
	regions, err := a.ListRegions(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(regions) != 2 {
		t.Fatalf("got %d regions, want 2", len(regions))
	}
	if regions[0].Slug != "nyc1" || regions[1].Slug != "fra1" {
		t.Errorf("unexpected slugs: %v", regions)
	}
	if !regions[0].Available {
		t.Error("expected nyc1 to be available")
	}
}

func TestListRegions_Unauthorized(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(doAPIError{ID: "unauthorized", Message: "token invalid"})
	})

	a := testAdapter(t, handler)
	_, err := a.ListRegions(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, provider.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got: %v", err)
	}
}

func TestListRegions_RateLimit(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		json.NewEncoder(w).Encode(doAPIError{ID: "rate_limit", Message: "too many requests"})
	})

	a := testAdapter(t, handler)
	_, err := a.ListRegions(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, provider.ErrRateLimit) {
		t.Errorf("expected ErrRateLimit, got: %v", err)
	}
}

// ─── ListSizes ─────────────────────────────────────────────────────────────

func TestListSizes_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sizes" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doSizesResp{
			Sizes: []doSize{
				{Slug: "s-1vcpu-1gb", Memory: 1024, Vcpus: 1, Disk: 25, Avail: true, Price: 6.0},
				{Slug: "s-2vcpu-4gb", Memory: 4096, Vcpus: 2, Disk: 50, Avail: true, Price: 24.0},
			},
		})
	})

	a := testAdapter(t, handler)
	sizes, err := a.ListSizes(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sizes) != 2 {
		t.Fatalf("got %d sizes, want 2", len(sizes))
	}
	// 1024 MB → 1 GB
	if sizes[0].MemoryGB != 1.0 {
		t.Errorf("s-1vcpu-1gb: got MemoryGB=%v, want 1.0", sizes[0].MemoryGB)
	}
	// 4096 MB → 4 GB
	if sizes[1].MemoryGB != 4.0 {
		t.Errorf("s-2vcpu-4gb: got MemoryGB=%v, want 4.0", sizes[1].MemoryGB)
	}
	if sizes[0].CostMonthly != 6.0 {
		t.Errorf("cost: got %v, want 6.0", sizes[0].CostMonthly)
	}
}

// ─── ListImages ────────────────────────────────────────────────────────────

func TestListImages_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doImagesResp{
			Images: []doImage{
				{ID: 100, Name: "Ubuntu 22.04", Distribution: "Ubuntu", MinDiskGB: 20, Type: "distribution", Status: "available"},
			},
		})
	})

	a := testAdapter(t, handler)
	images, err := a.ListImages(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(images) != 1 {
		t.Fatalf("got %d images, want 1", len(images))
	}
	if images[0].ID != 100 || images[0].Name != "Ubuntu 22.04" {
		t.Errorf("unexpected image: %+v", images[0])
	}
	if images[0].Status != "available" {
		t.Errorf("expected status available, got %q", images[0].Status)
	}
}

// ─── CreateDroplet ─────────────────────────────────────────────────────────

func TestCreateDroplet_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/droplets" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(202)
		json.NewEncoder(w).Encode(doDropletResp{
			Droplet: doDroplet{
				ID:       42,
				Name:     "meshx-relay-01",
				Status:   "new",
				Region:   doRegion{Slug: "fra1"},
				SizeSlug: "s-2vcpu-4gb",
				Image:    doImage{ID: 100},
				Tags:     []string{"meshx-managed", "relay"},
				Networks: doNetwork{V4: []struct {
					IPAddress string `json:"ip_address"`
					Type      string `json:"type"`
				}{
					{IPAddress: "164.90.0.1", Type: "public"},
				}},
			},
		})
	})

	a := testAdapter(t, handler)
	d, err := a.CreateDroplet(context.Background(), provider.DropletSpec{
		Name:     "meshx-relay-01",
		Region:   "fra1",
		SizeSlug: "s-2vcpu-4gb",
		ImageID:  100,
		Tags:     []string{"relay"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.ID != 42 {
		t.Errorf("got ID %d, want 42", d.ID)
	}
	if d.Status != "new" {
		t.Errorf("got status %q, want %q", d.Status, "new")
	}
	if len(d.NetworksV4) != 1 || d.NetworksV4[0].IPAddress != "164.90.0.1" {
		t.Errorf("unexpected networks: %+v", d.NetworksV4)
	}
}

func TestCreateDroplet_EnsuresMeshxTag(t *testing.T) {
	var receivedTags []string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req doDropletCreateReq
		json.NewDecoder(r.Body).Decode(&req)
		receivedTags = req.Tags

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(202)
		json.NewEncoder(w).Encode(doDropletResp{
			Droplet: doDroplet{ID: 1, Name: req.Name, Tags: req.Tags, Image: doImage{ID: 1}},
		})
	})

	a := testAdapter(t, handler)
	_, err := a.CreateDroplet(context.Background(), provider.DropletSpec{
		Name:     "test-node",
		Region:   "nyc1",
		SizeSlug: "s-1vcpu-1gb",
		ImageID:  50,
		Tags:     []string{"exit"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasMeshx := false
	for _, tag := range receivedTags {
		if tag == "meshx-managed" {
			hasMeshx = true
		}
	}
	if !hasMeshx {
		t.Errorf("meshx-managed tag missing from request tags: %v", receivedTags)
	}
}

// ─── GetDroplet ────────────────────────────────────────────────────────────

func TestGetDroplet_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/droplets/99" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doDropletResp{
			Droplet: doDroplet{
				ID:       99,
				Name:     "meshx-exit-01",
				Status:   "active",
				Region:   doRegion{Slug: "fra1"},
				SizeSlug: "s-4vcpu-8gb",
				Image:    doImage{ID: 200},
				Tags:     []string{"meshx-managed", "exit"},
			},
		})
	})

	a := testAdapter(t, handler)
	d, err := a.GetDroplet(context.Background(), 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.ID != 99 || d.Status != "active" {
		t.Errorf("unexpected droplet: %+v", d)
	}
}

func TestGetDroplet_NotFound(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		json.NewEncoder(w).Encode(doAPIError{ID: "not_found", Message: "droplet not found"})
	})

	a := testAdapter(t, handler)
	_, err := a.GetDroplet(context.Background(), 999)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
}

// ─── DeleteDroplet ─────────────────────────────────────────────────────────

func TestDeleteDroplet_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/droplets/55" || r.Method != "DELETE" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(204)
	})

	a := testAdapter(t, handler)
	err := a.DeleteDroplet(context.Background(), 55)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ─── Firewall ──────────────────────────────────────────────────────────────

func TestCreateFirewall_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/firewalls" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(202)
		json.NewEncoder(w).Encode(doFirewallResp{
			Firewall: doFirewall{
				ID:   "fw-abc123",
				Name: "meshx-default",
				InboundRules: []doFirewallRule{
					{Protocol: "tcp", Ports: "22", Sources: &doFWSrc{Addresses: []string{"0.0.0.0/0"}}},
				},
			},
		})
	})

	a := testAdapter(t, handler)
	fw, err := a.CreateFirewall(context.Background(), provider.FirewallSpec{
		Name: "meshx-default",
		InboundRules: []provider.FirewallRule{
			{Protocol: "tcp", Ports: "22", Sources: []string{"0.0.0.0/0"}},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fw.ID != "fw-abc123" {
		t.Errorf("got ID %q, want %q", fw.ID, "fw-abc123")
	}
	if len(fw.InboundRules) != 1 || fw.InboundRules[0].Protocol != "tcp" {
		t.Errorf("unexpected inbound rules: %+v", fw.InboundRules)
	}
}

func TestAttachFirewall_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/firewalls/fw-xyz/droplets" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		var req doFirewallAttachReq
		json.NewDecoder(r.Body).Decode(&req)
		if len(req.DropletIDs) != 2 {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(204)
	})

	a := testAdapter(t, handler)
	err := a.AttachFirewall(context.Background(), "fw-xyz", []int{10, 20})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ─── Token redaction ───────────────────────────────────────────────────────

func TestTokenRedaction_ErrorMessages(t *testing.T) {
	secret := "do_api_secret_key_12345"

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Echo the Authorization header value in the error message
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(doAPIError{
			ID:      "error",
			Message: fmt.Sprintf("internal error near token %s", r.Header.Get("Authorization")),
		})
	})

	srv := httptest.NewServer(handler)
	defer srv.Close()

	a := NewAdapter(func(_ context.Context) (string, error) {
		return secret, nil
	}, srv.Client())
	a.WithBaseURL(srv.URL)

	_, err := a.ListRegions(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("token leaked in error message: %s", err.Error())
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Errorf("expected [REDACTED] in error: %s", err.Error())
	}
}

func TestTokenRedaction_MissingToken(t *testing.T) {
	a := NewAdapter(func(_ context.Context) (string, error) {
		return "", provider.ErrTokenMissing
	}, nil)

	_, err := a.ListRegions(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, provider.ErrTokenMissing) {
		t.Errorf("expected ErrTokenMissing, got: %v", err)
	}
}

// ─── Determinism ───────────────────────────────────────────────────────────

func TestDeterminism_SameInputSameOutput(t *testing.T) {
	// Calling ensureMeshxTags twice with the same input yields equal output.
	input := []string{"relay", "alpha"}
	out1 := ensureMeshxTags(input)
	out2 := ensureMeshxTags(input)

	if len(out1) != len(out2) {
		t.Fatalf("lengths differ: %d vs %d", len(out1), len(out2))
	}
	for i := range out1 {
		if out1[i] != out2[i] {
			t.Errorf("index %d: %q vs %q", i, out1[i], out2[i])
		}
	}

	// Original input must be unmodified.
	if len(input) != 2 {
		t.Errorf("original slice mutated: %v", input)
	}
}

// ─── ValidatePermissions ───────────────────────────────────────────────────

func TestValidatePermissions_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/regions":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(doRegionsResp{})
		case "/sizes":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(doSizesResp{})
		case "/images":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(doImagesResp{})
		default:
			http.NotFound(w, r)
		}
	})

	a := testAdapter(t, handler)
	if err := a.ValidatePermissions(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidatePermissions_Forbidden(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sizes" {
			w.WriteHeader(403)
			json.NewEncoder(w).Encode(doAPIError{ID: "forbidden", Message: "insufficient permissions"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doRegionsResp{})
	})

	a := testAdapter(t, handler)
	err := a.ValidatePermissions(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, provider.ErrForbidden) {
		t.Errorf("expected ErrForbidden, got: %v", err)
	}
}

// ─── ListDroplets ─────────────────────────────────────────────────────────

func TestListDroplets_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/droplets" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doDropletsResp{
			Droplets: []doDropletFull{
				{
					ID:     123,
					Name:   "test-droplet",
					Status: "active",
					Region: doRegFull{Slug: "nyc1", Name: "New York 1"},
					Size:   struct{ Slug string `json:"slug"` }{Slug: "s-1vcpu-1gb"},
					Image: struct {
						ID           int    `json:"id"`
						Name         string `json:"name"`
						Distribution string `json:"distribution"`
					}{ID: 456, Name: "Ubuntu 22.04", Distribution: "Ubuntu"},
					Networks: doNetwork{
						V4: []struct {
							IPAddress string `json:"ip_address"`
							Type      string `json:"type"`
						}{
							{IPAddress: "1.2.3.4", Type: "public"},
						},
					},
					Tags: []string{"meshx-managed"},
				},
			},
		})
	})

	a := testAdapter(t, handler)
	droplets, err := a.ListDroplets(context.Background(), "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(droplets) != 1 {
		t.Fatalf("got %d droplets, want 1", len(droplets))
	}
	if droplets[0].ID != 123 {
		t.Errorf("got ID %d, want 123", droplets[0].ID)
	}
	if droplets[0].Name != "test-droplet" {
		t.Errorf("got name %q, want %q", droplets[0].Name, "test-droplet")
	}
	if droplets[0].Status != "active" {
		t.Errorf("got status %q, want %q", droplets[0].Status, "active")
	}
	if droplets[0].Region != "nyc1" {
		t.Errorf("got region %q, want %q", droplets[0].Region, "nyc1")
	}
	if len(droplets[0].NetworksV4) != 1 || droplets[0].NetworksV4[0].IPAddress != "1.2.3.4" {
		t.Errorf("unexpected networks: %v", droplets[0].NetworksV4)
	}
}

func TestListDroplets_WithTag(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/droplets" {
			http.NotFound(w, r)
			return
		}
		// Verify the tag_name query parameter is set
		if r.URL.Query().Get("tag_name") != "meshx-managed" {
			t.Errorf("expected tag_name=meshx-managed, got %q", r.URL.Query().Get("tag_name"))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doDropletsResp{
			Droplets: []doDropletFull{},
		})
	})

	a := testAdapter(t, handler)
	_, err := a.ListDroplets(context.Background(), "meshx-managed")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestListMeshxDroplets(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/droplets" {
			http.NotFound(w, r)
			return
		}
		// Verify the tag_name query parameter is set to meshx-managed
		if r.URL.Query().Get("tag_name") != "meshx-managed" {
			t.Errorf("expected tag_name=meshx-managed, got %q", r.URL.Query().Get("tag_name"))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doDropletsResp{
			Droplets: []doDropletFull{},
		})
	})

	a := testAdapter(t, handler)
	_, err := a.ListMeshxDroplets(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
