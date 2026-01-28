package provider

import (
	"fmt"
	"sync"
	"time"
)

// TemplateStore manages provision templates in memory.
// Thread-safe for concurrent access from HTTP handlers.
type TemplateStore struct {
	mu        sync.RWMutex
	templates map[string]ProvisionTemplate
}

// NewTemplateStore returns an empty TemplateStore.
func NewTemplateStore() *TemplateStore {
	return &TemplateStore{templates: make(map[string]ProvisionTemplate)}
}

// AddTemplate adds or replaces a provision template.
func (ts *TemplateStore) AddTemplate(tmpl ProvisionTemplate) error {
	if tmpl.Name == "" {
		return fmt.Errorf("template name must not be empty")
	}
	if tmpl.Role != RoleRelay && tmpl.Role != RoleExit {
		return fmt.Errorf("invalid role %q: must be relay or exit", tmpl.Role)
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if tmpl.CreatedAt.IsZero() {
		tmpl.CreatedAt = time.Now().UTC()
	}
	ts.templates[tmpl.Name] = tmpl
	return nil
}

// GetTemplate retrieves a template by name.
func (ts *TemplateStore) GetTemplate(name string) (ProvisionTemplate, bool) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	tmpl, ok := ts.templates[name]
	return tmpl, ok
}

// ListTemplates returns all templates sorted by name.
func (ts *TemplateStore) ListTemplates() []ProvisionTemplate {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	out := make([]ProvisionTemplate, 0, len(ts.templates))
	for _, t := range ts.templates {
		out = append(out, t)
	}
	return out
}

// RemoveTemplate deletes a template by name.
func (ts *TemplateStore) RemoveTemplate(name string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if _, ok := ts.templates[name]; !ok {
		return fmt.Errorf("template %q not found", name)
	}
	delete(ts.templates, name)
	return nil
}
