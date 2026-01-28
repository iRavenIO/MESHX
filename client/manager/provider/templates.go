package provider

import "time"

// ProvisionRole identifies the node role for provisioning.
type ProvisionRole string

const (
	RoleRelay ProvisionRole = "relay"
	RoleExit  ProvisionRole = "exit"
)

// ProvisionTemplate describes a reusable node provisioning configuration.
// Templates are defined by the operator and used to generate DropletSpecs
// and cloud-init userdata consistently.
type ProvisionTemplate struct {
	Name        string        `json:"name"`
	Role        ProvisionRole `json:"role"`
	Region      string        `json:"region"`
	SizeSlug    string        `json:"size_slug"`
	ImageID     int           `json:"image_id"`
	Tags        []string      `json:"tags"`
	Description string        `json:"description,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
}

// ProvisionRequest is a request to provision a new node from a template.
type ProvisionRequest struct {
	TemplateName string `json:"template_name"`
	NodeName     string `json:"node_name"`
	Operator     string `json:"operator"`
}

// ProvisionPreview contains the dry-run output for a provision request.
type ProvisionPreview struct {
	TemplateName string        `json:"template_name"`
	NodeName     string        `json:"node_name"`
	Role         ProvisionRole `json:"role"`
	Region       string        `json:"region"`
	SizeSlug     string        `json:"size_slug"`
	ImageID      int           `json:"image_id"`
	Tags         []string      `json:"tags"`
	UserData     string        `json:"user_data"`
	Warnings     []string      `json:"warnings,omitempty"`
	ReadyToApply bool          `json:"ready_to_apply"`
}
