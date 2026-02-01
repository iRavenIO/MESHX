-- Migration 007: Node Registry, Provision Templates, and Artifacts

CREATE TABLE IF NOT EXISTS nodes (
    name TEXT PRIMARY KEY,
    intended_role TEXT NOT NULL,
    platform TEXT NOT NULL,
    region TEXT,
    provider TEXT,
    provider_id TEXT,
    notes TEXT,
    status TEXT NOT NULL DEFAULT 'NOT_ENROLLED',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    enrollment_issued_at TIMESTAMP,
    activated_at TIMESTAMP,
    cert_expires_at TIMESTAMP
);

CREATE TABLE IF NOT EXISTS provision_templates (
    name TEXT PRIMARY KEY,
    role TEXT NOT NULL,
    region TEXT NOT NULL,
    size_slug TEXT NOT NULL,
    image_id INTEGER NOT NULL,
    tags TEXT,
    firewall_rules TEXT,
    cloud_init_policy TEXT,
    waiting_for_activation INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS artifacts (
    id TEXT PRIMARY KEY,
    type TEXT NOT NULL,
    target_node TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    signed_by TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'CREATED',
    file_path TEXT NOT NULL,
    intent_hash TEXT NOT NULL,
    expires_at TIMESTAMP,
    FOREIGN KEY(target_node) REFERENCES nodes(name) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_artifacts_target ON artifacts(target_node);
CREATE INDEX IF NOT EXISTS idx_artifacts_status ON artifacts(status);
CREATE INDEX IF NOT EXISTS idx_artifacts_type ON artifacts(type);
CREATE INDEX IF NOT EXISTS idx_nodes_status ON nodes(status);
CREATE INDEX IF NOT EXISTS idx_nodes_role ON nodes(intended_role);
