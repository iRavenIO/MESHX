-- 003_extended_status_state_machine.sql
-- Extends node status to support full provisioning lifecycle:
-- NOT_ENROLLED → PROVISIONED → INSTALLED → ARTIFACT_CREATED →
-- DISTRIBUTED → INGESTED/STAGED → ACTIVATED → CONNECTED

-- SQLite doesn't support ALTER CHECK, so we drop and recreate
-- First, backup the data
CREATE TABLE nodes_backup AS SELECT * FROM nodes;

-- Drop the old table
DROP TABLE nodes;

-- Recreate with extended status constraints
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
        'not_enrolled',       -- Initial state - node record created
        'provisioned',        -- Cloud server created, waiting for software installation
        'installed',          -- MESHX software installed, waiting for enrollment artifact
        'artifact_created',   -- Enrollment artifact created by manager
        'distributed',        -- Artifact distributed to node
        'ingested',           -- Node has ingested artifact and generated keypair
        'staged',             -- Node staged and ready for activation review
        'activated',          -- Node fully activated and authorized
        'connected',          -- Node online and connected to mesh
        'revoked',            -- Node has been revoked (terminal)
        'replacement_pending' -- Node is being replaced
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
INSERT INTO nodes (id, name, role, platform, region, country, provider, provider_id, provider_account_id, group_id, status, ip_address, public_key, replaced_by, replaces, last_seen_at, created_at, updated_at)
SELECT id, name, role, platform, region, country, provider, provider_id, provider_account_id, group_id, status, ip_address, public_key, replaced_by, replaces, last_seen_at, created_at, updated_at
FROM nodes_backup;

-- Drop backup
DROP TABLE nodes_backup;

-- Recreate trigger
DROP TRIGGER IF EXISTS update_nodes_timestamp;
CREATE TRIGGER update_nodes_timestamp AFTER UPDATE ON nodes
BEGIN
    UPDATE nodes SET updated_at = CURRENT_TIMESTAMP WHERE id = NEW.id;
END;

-- Recreate indexes
CREATE INDEX IF NOT EXISTS idx_nodes_provider_account_id ON nodes(provider_account_id);
CREATE INDEX IF NOT EXISTS idx_nodes_replaced_by ON nodes(replaced_by);
CREATE INDEX IF NOT EXISTS idx_nodes_replaces ON nodes(replaces);
CREATE INDEX IF NOT EXISTS idx_nodes_status ON nodes(status);
CREATE INDEX IF NOT EXISTS idx_nodes_provider ON nodes(provider);
