-- 002_enrollment_and_naming.sql
-- Adds support for client role, provider slugs, and replacement workflow

-- Add 'client' role to nodes (SQLite doesn't support ALTER CHECK, so we drop and recreate)
-- First, backup the data
CREATE TABLE nodes_backup AS SELECT * FROM nodes;

-- Drop the old table
DROP TABLE nodes;

-- Recreate with updated constraints
CREATE TABLE nodes (
    id TEXT PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('exit', 'relay', 'admin', 'client')),
    platform TEXT NOT NULL CHECK (platform IN ('linux', 'darwin', 'windows', 'android', 'ios', 'server')),
    region TEXT,
    country TEXT, -- ISO 3166-1 alpha-2 code
    provider TEXT,
    provider_id TEXT,
    provider_account_id TEXT REFERENCES provider_accounts(id) ON DELETE SET NULL,
    group_id TEXT REFERENCES node_groups(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'not_enrolled' CHECK (status IN (
        'not_enrolled',
        'artifact_created',
        'ingested',
        'activated',
        'revoked',
        'replacement_pending'
    )),
    ip_address TEXT,
    public_key TEXT,
    replaced_by TEXT, -- ID of replacement node (if replaced)
    replaces TEXT,    -- ID of node this replaces
    last_seen_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Restore data
INSERT INTO nodes (id, name, role, platform, region, provider, provider_id, group_id, status, ip_address, public_key, last_seen_at, created_at, updated_at)
SELECT id, name, role, platform, region, provider, provider_id, group_id, status, ip_address, public_key, last_seen_at, created_at, updated_at
FROM nodes_backup;

-- Drop backup
DROP TABLE nodes_backup;

-- Recreate trigger
DROP TRIGGER IF EXISTS update_nodes_timestamp;
CREATE TRIGGER update_nodes_timestamp AFTER UPDATE ON nodes
BEGIN
    UPDATE nodes SET updated_at = CURRENT_TIMESTAMP WHERE id = NEW.id;
END;

-- Add slug to provider_accounts for deterministic naming
ALTER TABLE provider_accounts ADD COLUMN slug TEXT;

-- Update existing accounts with auto-generated slugs
UPDATE provider_accounts SET slug = lower(replace(replace(name, ' ', '-'), '_', '-'));

-- Create index for slug lookups
CREATE INDEX idx_provider_accounts_slug ON provider_accounts(slug);

-- Add provider_account_id index on nodes
CREATE INDEX idx_nodes_provider_account_id ON nodes(provider_account_id);
CREATE INDEX idx_nodes_replaced_by ON nodes(replaced_by);
CREATE INDEX idx_nodes_replaces ON nodes(replaces);

-- Extend artifacts table with metadata for enrollment artifacts
ALTER TABLE artifacts ADD COLUMN metadata TEXT; -- JSON metadata for enrollment details
