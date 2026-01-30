-- 001_initial.sql
-- Initial database schema for MESHX Manager v2.0

-- Node groups for organizing nodes into clusters
CREATE TABLE node_groups (
    id TEXT PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    description TEXT,
    color TEXT DEFAULT '#7dd3fc',
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Nodes in the mesh network
CREATE TABLE nodes (
    id TEXT PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('exit', 'relay', 'admin')),
    platform TEXT NOT NULL CHECK (platform IN ('linux', 'darwin', 'windows')),
    region TEXT,
    provider TEXT,
    provider_id TEXT,
    group_id TEXT REFERENCES node_groups(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'not_enrolled' CHECK (status IN (
        'not_enrolled',
        'artifact_created',
        'ingested',
        'activated',
        'revoked'
    )),
    ip_address TEXT,
    public_key TEXT,
    last_seen_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Artifacts (enrollment keys, revocation certificates, etc.)
CREATE TABLE artifacts (
    id TEXT PRIMARY KEY,
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    type TEXT NOT NULL CHECK (type IN ('enrollment', 'revocation', 'rotation')),
    payload BLOB NOT NULL,
    signature BLOB,
    created_by TEXT NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMP,
    consumed_at TIMESTAMP
);

CREATE INDEX idx_artifacts_node_id ON artifacts(node_id);
CREATE INDEX idx_artifacts_type ON artifacts(type);

-- Audit log (append-only)
CREATE TABLE audit_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    actor TEXT NOT NULL,
    action TEXT NOT NULL,
    resource_type TEXT,
    resource_id TEXT,
    detail TEXT,
    outcome TEXT NOT NULL CHECK (outcome IN ('success', 'failure', 'pending')),
    error TEXT,
    ip_address TEXT
);

CREATE INDEX idx_audit_log_timestamp ON audit_log(timestamp);
CREATE INDEX idx_audit_log_actor ON audit_log(actor);
CREATE INDEX idx_audit_log_action ON audit_log(action);

-- Sessions for operator authentication
CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    operator_name TEXT NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMP NOT NULL,
    last_activity_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    ip_address TEXT
);

CREATE INDEX idx_sessions_expires_at ON sessions(expires_at);

-- API tokens for automation
CREATE TABLE api_tokens (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    token_hash TEXT UNIQUE NOT NULL,
    permissions TEXT DEFAULT '[]',
    last_used_at TIMESTAMP,
    expires_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    created_by TEXT NOT NULL
);

-- Provider accounts for cloud integration
CREATE TABLE provider_accounts (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    provider TEXT NOT NULL CHECK (provider IN ('digitalocean', 'aws', 'gcp', 'hetzner')),
    is_default INTEGER DEFAULT 0,
    -- Credentials stored in OS keychain, not here
    keychain_key TEXT NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    last_verified_at TIMESTAMP,
    UNIQUE(name, provider)
);

-- Provisioning templates
CREATE TABLE provision_templates (
    id TEXT PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    description TEXT,
    provider TEXT NOT NULL,
    region TEXT,
    size TEXT,
    image TEXT,
    cloud_init TEXT,
    tags TEXT DEFAULT '[]',
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Settings (key-value store)
CREATE TABLE settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Insert default settings
INSERT INTO settings (key, value) VALUES
    ('theme', '"dark"'),
    ('session_timeout_minutes', '15'),
    ('max_login_attempts', '5'),
    ('lockout_duration_minutes', '5');

-- Triggers for updated_at timestamps
CREATE TRIGGER update_nodes_timestamp AFTER UPDATE ON nodes
BEGIN
    UPDATE nodes SET updated_at = CURRENT_TIMESTAMP WHERE id = NEW.id;
END;

CREATE TRIGGER update_node_groups_timestamp AFTER UPDATE ON node_groups
BEGIN
    UPDATE node_groups SET updated_at = CURRENT_TIMESTAMP WHERE id = NEW.id;
END;

CREATE TRIGGER update_provider_accounts_timestamp AFTER UPDATE ON provider_accounts
BEGIN
    UPDATE provider_accounts SET updated_at = CURRENT_TIMESTAMP WHERE id = NEW.id;
END;

CREATE TRIGGER update_provision_templates_timestamp AFTER UPDATE ON provision_templates
BEGIN
    UPDATE provision_templates SET updated_at = CURRENT_TIMESTAMP WHERE id = NEW.id;
END;
