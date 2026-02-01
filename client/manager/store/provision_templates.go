package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// ProvisionTemplate represents a reusable provisioning configuration.
type ProvisionTemplate struct {
	Name                 string
	Role                 NodeRole
	Region               string
	SizeSlug             string
	ImageID              int
	Tags                 []string
	FirewallRules        FirewallRuleset
	CloudInitPolicy      string
	WaitingForActivation bool
	CreatedAt            time.Time
}

// FirewallRuleset defines inbound/outbound rules.
type FirewallRuleset struct {
	InboundRules  []FirewallRule `json:"inbound_rules"`
	OutboundRules []FirewallRule `json:"outbound_rules"`
}

// FirewallRule defines a single firewall rule.
type FirewallRule struct {
	Protocol  string   `json:"protocol"`
	Ports     string   `json:"ports"`
	Sources   []string `json:"sources"`
	Targets   []string `json:"targets,omitempty"`
}

// ProvisionTemplateStore manages provisioning templates.
type ProvisionTemplateStore struct {
	db *sql.DB
}

// NewProvisionTemplateStore creates a new template store.
func NewProvisionTemplateStore(db *sql.DB) *ProvisionTemplateStore {
	return &ProvisionTemplateStore{db: db}
}

// Create adds a new provisioning template.
func (pts *ProvisionTemplateStore) Create(tmpl ProvisionTemplate) error {
	tagsJSON, err := json.Marshal(tmpl.Tags)
	if err != nil {
		return fmt.Errorf("marshal tags: %w", err)
	}

	rulesJSON, err := json.Marshal(tmpl.FirewallRules)
	if err != nil {
		return fmt.Errorf("marshal firewall rules: %w", err)
	}

	// ENFORCE: waiting_for_activation MUST be true
	if !tmpl.WaitingForActivation {
		return fmt.Errorf("INVARIANT VIOLATION: waiting_for_activation must be true")
	}

	_, err = pts.db.Exec(`
		INSERT INTO provision_templates (
			name, role, region, size_slug, image_id, tags, firewall_rules,
			cloud_init_policy, waiting_for_activation, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		tmpl.Name, tmpl.Role, tmpl.Region, tmpl.SizeSlug, tmpl.ImageID,
		string(tagsJSON), string(rulesJSON), tmpl.CloudInitPolicy, 1, time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("create template: %w", err)
	}
	return nil
}

// TemplateUpdates represents fields that can be updated.
type TemplateUpdates struct {
	Region          *string
	SizeSlug        *string
	ImageID         *int
	Tags            *[]string
	FirewallRules   *FirewallRuleset
	CloudInitPolicy *string
}

// Update modifies an existing template.
func (pts *ProvisionTemplateStore) Update(name string, updates TemplateUpdates) error {
	query := "UPDATE provision_templates SET "
	args := []interface{}{}
	first := true

	if updates.Region != nil {
		if !first {
			query += ", "
		}
		query += "region = ?"
		args = append(args, *updates.Region)
		first = false
	}
	if updates.SizeSlug != nil {
		if !first {
			query += ", "
		}
		query += "size_slug = ?"
		args = append(args, *updates.SizeSlug)
		first = false
	}
	if updates.ImageID != nil {
		if !first {
			query += ", "
		}
		query += "image_id = ?"
		args = append(args, *updates.ImageID)
		first = false
	}
	if updates.Tags != nil {
		if !first {
			query += ", "
		}
		tagsJSON, _ := json.Marshal(*updates.Tags)
		query += "tags = ?"
		args = append(args, string(tagsJSON))
		first = false
	}
	if updates.FirewallRules != nil {
		if !first {
			query += ", "
		}
		rulesJSON, _ := json.Marshal(*updates.FirewallRules)
		query += "firewall_rules = ?"
		args = append(args, string(rulesJSON))
		first = false
	}
	if updates.CloudInitPolicy != nil {
		if !first {
			query += ", "
		}
		query += "cloud_init_policy = ?"
		args = append(args, *updates.CloudInitPolicy)
		first = false
	}

	if first {
		return nil // No updates
	}

	query += " WHERE name = ?"
	args = append(args, name)

	_, err := pts.db.Exec(query, args...)
	if err != nil {
		return fmt.Errorf("update template: %w", err)
	}
	return nil
}

// Delete removes a template.
func (pts *ProvisionTemplateStore) Delete(name string) error {
	_, err := pts.db.Exec("DELETE FROM provision_templates WHERE name = ?", name)
	if err != nil {
		return fmt.Errorf("delete template: %w", err)
	}
	return nil
}

// Get retrieves a single template by name.
func (pts *ProvisionTemplateStore) Get(name string) (*ProvisionTemplate, error) {
	var tmpl ProvisionTemplate
	var tagsJSON, rulesJSON string
	var waitingInt int

	err := pts.db.QueryRow(`
		SELECT name, role, region, size_slug, image_id, tags, firewall_rules,
		       cloud_init_policy, waiting_for_activation, created_at
		FROM provision_templates WHERE name = ?
	`, name).Scan(
		&tmpl.Name, &tmpl.Role, &tmpl.Region, &tmpl.SizeSlug, &tmpl.ImageID,
		&tagsJSON, &rulesJSON, &tmpl.CloudInitPolicy, &waitingInt, &tmpl.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("template %q not found", name)
	}
	if err != nil {
		return nil, fmt.Errorf("get template: %w", err)
	}

	if err := json.Unmarshal([]byte(tagsJSON), &tmpl.Tags); err != nil {
		return nil, fmt.Errorf("unmarshal tags: %w", err)
	}
	if err := json.Unmarshal([]byte(rulesJSON), &tmpl.FirewallRules); err != nil {
		return nil, fmt.Errorf("unmarshal firewall rules: %w", err)
	}

	tmpl.WaitingForActivation = waitingInt == 1

	return &tmpl, nil
}

// List returns all templates.
func (pts *ProvisionTemplateStore) List() ([]ProvisionTemplate, error) {
	rows, err := pts.db.Query(`
		SELECT name, role, region, size_slug, image_id, tags, firewall_rules,
		       cloud_init_policy, waiting_for_activation, created_at
		FROM provision_templates ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	defer rows.Close()

	var templates []ProvisionTemplate
	for rows.Next() {
		var tmpl ProvisionTemplate
		var tagsJSON, rulesJSON string
		var waitingInt int

		err := rows.Scan(
			&tmpl.Name, &tmpl.Role, &tmpl.Region, &tmpl.SizeSlug, &tmpl.ImageID,
			&tagsJSON, &rulesJSON, &tmpl.CloudInitPolicy, &waitingInt, &tmpl.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan template: %w", err)
		}

		json.Unmarshal([]byte(tagsJSON), &tmpl.Tags)
		json.Unmarshal([]byte(rulesJSON), &tmpl.FirewallRules)
		tmpl.WaitingForActivation = waitingInt == 1

		templates = append(templates, tmpl)
	}

	return templates, nil
}
