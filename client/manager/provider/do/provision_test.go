package do

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/provider"
)

func TestDefaultFirewallSpec(t *testing.T) {
	spec := DefaultFirewallSpec("relay-01")

	if spec.Name != "meshx-relay-01" {
		t.Errorf("expected name meshx-relay-01, got %q", spec.Name)
	}
	if len(spec.InboundRules) != 1 {
		t.Fatalf("expected 1 inbound rule, got %d", len(spec.InboundRules))
	}
	if spec.InboundRules[0].Protocol != "tcp" || spec.InboundRules[0].Ports != "22" {
		t.Errorf("expected SSH inbound rule, got %+v", spec.InboundRules[0])
	}
	if len(spec.OutboundRules) != 3 {
		t.Errorf("expected 3 outbound rules (tcp, udp, icmp), got %d", len(spec.OutboundRules))
	}
}

func TestProvision_Success(t *testing.T) {
	var dropletCreated, fwCreated, fwAttached bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/droplets" && r.Method == "POST":
			dropletCreated = true
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(doDropletResp{
				Droplet: doDroplet{
					ID:       77,
					Name:     "meshx-relay-test",
					Status:   "new",
					Region:   doRegion{Slug: "fra1"},
					SizeSlug: "s-2vcpu-4gb",
					Image:    doImage{ID: 100},
					Tags:     []string{"meshx-managed", "relay"},
					Networks: doNetwork{V4: []struct {
						IPAddress string `json:"ip_address"`
						Type      string `json:"type"`
					}{
						{IPAddress: "104.18.1.1", Type: "public"},
					}},
				},
			})

		case r.URL.Path == "/firewalls" && r.Method == "POST":
			fwCreated = true
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(doFirewallResp{
				Firewall: doFirewall{
					ID:   "fw-prov-001",
					Name: "meshx-meshx-relay-test",
				},
			})

		case r.URL.Path == "/firewalls/fw-prov-001/droplets" && r.Method == "POST":
			fwAttached = true
			w.WriteHeader(204)

		default:
			http.NotFound(w, r)
		}
	})

	srv := httptest.NewServer(handler)
	defer srv.Close()

	a := NewAdapter(func(_ context.Context) (string, error) {
		return "test-token", nil
	}, srv.Client())
	a.WithBaseURL(srv.URL)

	spec := provider.DropletSpec{
		Name:     "meshx-relay-test",
		Region:   "fra1",
		SizeSlug: "s-2vcpu-4gb",
		ImageID:  100,
		Tags:     []string{"relay"},
	}
	fwSpec := DefaultFirewallSpec("meshx-relay-test")

	result, err := a.Provision(context.Background(), spec, &fwSpec)
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}

	if !dropletCreated {
		t.Error("droplet was not created")
	}
	if !fwCreated {
		t.Error("firewall was not created")
	}
	if !fwAttached {
		t.Error("firewall was not attached")
	}

	if result.DropletID != 77 {
		t.Errorf("got DropletID %d, want 77", result.DropletID)
	}
	if result.IPAddress != "104.18.1.1" {
		t.Errorf("got IP %q, want 104.18.1.1", result.IPAddress)
	}
	if result.FirewallID != "fw-prov-001" {
		t.Errorf("got FirewallID %q, want fw-prov-001", result.FirewallID)
	}
	if result.CreatedAt.IsZero() {
		t.Error("expected CreatedAt to be set")
	}
}

func TestProvision_NoFirewall(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/droplets" && r.Method == "POST" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(doDropletResp{
				Droplet: doDroplet{
					ID:     88,
					Name:   "no-fw-node",
					Status: "new",
					Region: doRegion{Slug: "nyc1"},
					Image:  doImage{ID: 100},
				},
			})
			return
		}
		http.NotFound(w, r)
	})

	srv := httptest.NewServer(handler)
	defer srv.Close()

	a := NewAdapter(func(_ context.Context) (string, error) {
		return "test-token", nil
	}, srv.Client())
	a.WithBaseURL(srv.URL)

	spec := provider.DropletSpec{
		Name:     "no-fw-node",
		Region:   "nyc1",
		SizeSlug: "s-1vcpu-1gb",
		ImageID:  50,
	}

	result, err := a.Provision(context.Background(), spec, nil)
	if err != nil {
		t.Fatalf("Provision without firewall: %v", err)
	}
	if result.DropletID != 88 {
		t.Errorf("got DropletID %d, want 88", result.DropletID)
	}
	if result.FirewallID != "" {
		t.Errorf("expected empty FirewallID, got %q", result.FirewallID)
	}
}

func TestProvision_DropletCreateFails(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(doAPIError{ID: "server_error", Message: "internal failure"})
	})

	srv := httptest.NewServer(handler)
	defer srv.Close()

	a := NewAdapter(func(_ context.Context) (string, error) {
		return "test-token", nil
	}, srv.Client())
	a.WithBaseURL(srv.URL)

	spec := provider.DropletSpec{
		Name:     "fail-node",
		Region:   "fra1",
		SizeSlug: "s-1vcpu-1gb",
		ImageID:  10,
	}

	_, err := a.Provision(context.Background(), spec, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestProvisionWithDefaults(t *testing.T) {
	var dropletCreated, fwCreated, fwAttached bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/droplets" && r.Method == "POST":
			dropletCreated = true
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(doDropletResp{
				Droplet: doDroplet{
					ID:     99,
					Name:   "default-prov-node",
					Status: "new",
					Region: doRegion{Slug: "fra1"},
					Image:  doImage{ID: 100},
					Networks: doNetwork{V4: []struct {
						IPAddress string `json:"ip_address"`
						Type      string `json:"type"`
					}{
						{IPAddress: "164.90.1.1", Type: "public"},
					}},
				},
			})

		case r.URL.Path == "/firewalls" && r.Method == "POST":
			fwCreated = true
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(doFirewallResp{
				Firewall: doFirewall{ID: "fw-def-001", Name: "meshx-default-prov-node"},
			})

		case r.URL.Path == "/firewalls/fw-def-001/droplets" && r.Method == "POST":
			fwAttached = true
			w.WriteHeader(204)

		default:
			http.NotFound(w, r)
		}
	})

	srv := httptest.NewServer(handler)
	defer srv.Close()

	a := NewAdapter(func(_ context.Context) (string, error) {
		return "test-token", nil
	}, srv.Client())
	a.WithBaseURL(srv.URL)

	tmpl := provider.ProvisionTemplate{
		Name:     "exit-fra",
		Role:     provider.RoleExit,
		Region:   "fra1",
		SizeSlug: "s-4vcpu-8gb",
		ImageID:  200,
		Tags:     []string{"exit"},
	}

	result, err := a.ProvisionWithDefaults(context.Background(), tmpl, "default-prov-node", "#cloud-config\ntest: true\n")
	if err != nil {
		t.Fatalf("ProvisionWithDefaults: %v", err)
	}

	if !dropletCreated || !fwCreated || !fwAttached {
		t.Errorf("not all steps completed: droplet=%v, fw=%v, attach=%v", dropletCreated, fwCreated, fwAttached)
	}
	if result.DropletID != 99 {
		t.Errorf("got DropletID %d, want 99", result.DropletID)
	}
	if result.IPAddress != "164.90.1.1" {
		t.Errorf("got IP %q, want 164.90.1.1", result.IPAddress)
	}
}
