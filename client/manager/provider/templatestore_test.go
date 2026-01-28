package provider

import "testing"

func TestTemplateStore_AddAndGet(t *testing.T) {
	ts := NewTemplateStore()
	tmpl := ProvisionTemplate{
		Name:     "relay-fra",
		Role:     RoleRelay,
		Region:   "fra1",
		SizeSlug: "s-2vcpu-4gb",
		ImageID:  100,
	}
	if err := ts.AddTemplate(tmpl); err != nil {
		t.Fatalf("add: %v", err)
	}
	got, ok := ts.GetTemplate("relay-fra")
	if !ok {
		t.Fatal("expected template to exist")
	}
	if got.Name != "relay-fra" || got.Region != "fra1" {
		t.Errorf("unexpected template: %+v", got)
	}
}

func TestTemplateStore_AddTemplate_EmptyName(t *testing.T) {
	ts := NewTemplateStore()
	err := ts.AddTemplate(ProvisionTemplate{Role: RoleRelay})
	if err == nil {
		t.Error("expected error for empty name")
	}
}

func TestTemplateStore_AddTemplate_InvalidRole(t *testing.T) {
	ts := NewTemplateStore()
	err := ts.AddTemplate(ProvisionTemplate{Name: "bad-role", Role: "worker"})
	if err == nil {
		t.Error("expected error for invalid role")
	}
}

func TestTemplateStore_ListTemplates(t *testing.T) {
	ts := NewTemplateStore()

	templates := []ProvisionTemplate{
		{Name: "relay-nyc", Role: RoleRelay, Region: "nyc1", SizeSlug: "s-1vcpu-1gb", ImageID: 1},
		{Name: "exit-fra", Role: RoleExit, Region: "fra1", SizeSlug: "s-4vcpu-8gb", ImageID: 2},
		{Name: "relay-lon", Role: RoleRelay, Region: "lon1", SizeSlug: "s-2vcpu-4gb", ImageID: 3},
	}
	for _, tmpl := range templates {
		if err := ts.AddTemplate(tmpl); err != nil {
			t.Fatalf("add %s: %v", tmpl.Name, err)
		}
	}

	list := ts.ListTemplates()
	if len(list) != 3 {
		t.Errorf("expected 3 templates, got %d", len(list))
	}
}

func TestTemplateStore_GetTemplate_Missing(t *testing.T) {
	ts := NewTemplateStore()
	_, ok := ts.GetTemplate("nonexistent")
	if ok {
		t.Error("expected false for missing template")
	}
}

func TestTemplateStore_RemoveTemplate(t *testing.T) {
	ts := NewTemplateStore()
	_ = ts.AddTemplate(ProvisionTemplate{Name: "to-remove", Role: RoleExit, Region: "sgp1", SizeSlug: "s-1vcpu-1gb", ImageID: 1})

	if err := ts.RemoveTemplate("to-remove"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	_, ok := ts.GetTemplate("to-remove")
	if ok {
		t.Error("template should be gone after removal")
	}
}

func TestTemplateStore_RemoveTemplate_Missing(t *testing.T) {
	ts := NewTemplateStore()
	err := ts.RemoveTemplate("ghost")
	if err == nil {
		t.Error("expected error removing nonexistent template")
	}
}

func TestTemplateStore_Replace(t *testing.T) {
	ts := NewTemplateStore()
	_ = ts.AddTemplate(ProvisionTemplate{Name: "evolving", Role: RoleRelay, Region: "nyc1", SizeSlug: "s-1vcpu-1gb", ImageID: 10})
	_ = ts.AddTemplate(ProvisionTemplate{Name: "evolving", Role: RoleExit, Region: "fra1", SizeSlug: "s-4vcpu-8gb", ImageID: 20})

	got, _ := ts.GetTemplate("evolving")
	if got.Role != RoleExit || got.Region != "fra1" {
		t.Errorf("expected updated template, got %+v", got)
	}
}

func TestTemplateStore_CreatedAt_Set(t *testing.T) {
	ts := NewTemplateStore()
	_ = ts.AddTemplate(ProvisionTemplate{Name: "timed", Role: RoleRelay, Region: "nyc1", SizeSlug: "s-1vcpu-1gb", ImageID: 1})

	got, _ := ts.GetTemplate("timed")
	if got.CreatedAt.IsZero() {
		t.Error("expected CreatedAt to be set automatically")
	}
}
