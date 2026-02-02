-- 005_admin_integration.sql
-- Admin integration schema for MESHX Manager v2.
-- Adds support for admin artifacts, crisis operations, and hash-chained audit logs.

-- Admin keys registry (tracks admin public keys from YubiKey)
CREATE TABLE admin_keys (
    key_id TEXT PRIMARY KEY,
    public_key BLOB NOT NULL,
    algorithm TEXT NOT NULL DEFAULT 'Ed25519',
    slot TEXT,  -- YubiKey slot (9a, 9c, etc.)
    fingerprint TEXT UNIQUE NOT NULL,
    is_primary INTEGER DEFAULT 0,
    notes TEXT,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMP,
    revoked_reason TEXT
);

CREATE INDEX idx_admin_keys_fingerprint ON admin_keys(fingerprint);
CREATE INDEX idx_admin_keys_primary ON admin_keys(is_primary) WHERE is_primary = 1;

-- Admin artifacts (AddNode, RevokeNode, UpdatePolicy, etc.)
-- These are cryptographically signed artifacts for network governance.
CREATE TABLE admin_artifacts (
    id TEXT PRIMARY KEY,
    artifact_type TEXT NOT NULL CHECK (artifact_type IN (
        'add_node',
        'revoke_node',
        'update_node_policy',
        'update_global_policy',
        'seed_list',
        'admin_key_rotation'
    )),
    epoch INTEGER NOT NULL,
    timestamp TIMESTAMP NOT NULL,
    payload BLOB NOT NULL,  -- JSON-encoded artifact payload
    signature BLOB NOT NULL,
    signer_key_id TEXT NOT NULL REFERENCES admin_keys(key_id),
    node_id TEXT,  -- NULL for non-node artifacts
    status TEXT DEFAULT 'active' CHECK (status IN ('active', 'superseded', 'revoked')),
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,

    UNIQUE(artifact_type, epoch)  -- Enforce epoch uniqueness per type
);

CREATE INDEX idx_admin_artifacts_type ON admin_artifacts(artifact_type);
CREATE INDEX idx_admin_artifacts_epoch ON admin_artifacts(epoch);
CREATE INDEX idx_admin_artifacts_node_id ON admin_artifacts(node_id) WHERE node_id IS NOT NULL;
CREATE INDEX idx_admin_artifacts_status ON admin_artifacts(status);

-- Epoch tracking table (prevents epoch reuse)
CREATE TABLE epoch_counters (
    artifact_type TEXT PRIMARY KEY,
    current_epoch INTEGER NOT NULL DEFAULT 0,
    last_updated TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Initialize epoch counters for each artifact type
INSERT INTO epoch_counters (artifact_type, current_epoch) VALUES
    ('add_node', 0),
    ('revoke_node', 0),
    ('update_node_policy', 0),
    ('update_global_policy', 0),
    ('seed_list', 0),
    ('admin_key_rotation', 0);

-- Test plans for crisis operations
CREATE TABLE test_plans (
    id TEXT PRIMARY KEY,
    targets_json TEXT NOT NULL,  -- JSON: {roles: [], regions: [], node_ids: []}
    tests_json TEXT NOT NULL,  -- JSON array of test IDs
    duration_seconds INTEGER NOT NULL,
    rationale TEXT NOT NULL,
    mode TEXT DEFAULT 'normal' CHECK (mode IN ('normal', 'emergency')),
    status TEXT DEFAULT 'active' CHECK (status IN ('active', 'expired', 'completed', 'cancelled')),
    signer_key_id TEXT NOT NULL REFERENCES admin_keys(key_id),
    signature BLOB NOT NULL,
    expected_reporters INTEGER DEFAULT 0,
    actual_reporters INTEGER DEFAULT 0,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_test_plans_status ON test_plans(status);
CREATE INDEX idx_test_plans_expires_at ON test_plans(expires_at);

-- Test reports from nodes
CREATE TABLE test_reports (
    id TEXT PRIMARY KEY,
    plan_id TEXT NOT NULL REFERENCES test_plans(id) ON DELETE CASCADE,
    node_id TEXT NOT NULL,
    test_id TEXT NOT NULL,
    result_json TEXT NOT NULL,  -- JSON test results
    node_signature BLOB NOT NULL,  -- Signed by node's identity key
    verified INTEGER DEFAULT 0,  -- Whether signature was verified
    verification_error TEXT,
    received_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,

    UNIQUE(plan_id, node_id, test_id)  -- One report per test per node per plan
);

CREATE INDEX idx_test_reports_plan_id ON test_reports(plan_id);
CREATE INDEX idx_test_reports_node_id ON test_reports(node_id);
CREATE INDEX idx_test_reports_verified ON test_reports(verified);

-- Applied configurations (crisis response)
CREATE TABLE applied_configs (
    id TEXT PRIMARY KEY,
    from_testplan TEXT REFERENCES test_plans(id),  -- Optional provenance
    targets_json TEXT NOT NULL,  -- JSON: {roles: [], regions: [], node_ids: []}
    actions_json TEXT NOT NULL,  -- JSON array of {action, value} objects
    duration_seconds INTEGER NOT NULL,
    rationale TEXT NOT NULL,
    status TEXT DEFAULT 'pending' CHECK (status IN (
        'pending',
        'distributing',
        'active',
        'expired',
        'revoked',
        'rolled_back'
    )),
    signer_key_id TEXT NOT NULL REFERENCES admin_keys(key_id),
    signature BLOB NOT NULL,
    expected_nodes INTEGER DEFAULT 0,
    applied_nodes INTEGER DEFAULT 0,
    rollback_of TEXT REFERENCES applied_configs(id),  -- If this is a rollback
    rolled_back_by TEXT REFERENCES applied_configs(id),  -- If this was rolled back
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_applied_configs_status ON applied_configs(status);
CREATE INDEX idx_applied_configs_expires_at ON applied_configs(expires_at);
CREATE INDEX idx_applied_configs_testplan ON applied_configs(from_testplan);

-- Config application status per node
CREATE TABLE config_applications (
    id TEXT PRIMARY KEY,
    config_id TEXT NOT NULL REFERENCES applied_configs(id) ON DELETE CASCADE,
    node_id TEXT NOT NULL,
    status TEXT DEFAULT 'pending' CHECK (status IN ('pending', 'applied', 'failed', 'rolled_back')),
    applied_at TIMESTAMP,
    error TEXT,
    node_ack_signature BLOB,  -- Node's acknowledgment signature

    UNIQUE(config_id, node_id)
);

CREATE INDEX idx_config_applications_config_id ON config_applications(config_id);
CREATE INDEX idx_config_applications_node_id ON config_applications(node_id);
CREATE INDEX idx_config_applications_status ON config_applications(status);

-- Hash-chained audit log for admin operations
-- This extends the existing audit_log with cryptographic chaining
CREATE TABLE admin_audit_log (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    artifact_id TEXT,  -- Reference to admin_artifacts.id if applicable
    artifact_type TEXT NOT NULL,
    action TEXT NOT NULL,
    admin_key_id TEXT NOT NULL,
    description TEXT NOT NULL,
    metadata_json TEXT,  -- Additional context as JSON
    previous_hash TEXT NOT NULL,  -- Hash of previous entry (genesis = all zeros)
    entry_hash TEXT NOT NULL  -- SHA-256 of (sequence || timestamp || ... || previous_hash)
);

CREATE INDEX idx_admin_audit_log_timestamp ON admin_audit_log(timestamp);
CREATE INDEX idx_admin_audit_log_artifact_id ON admin_audit_log(artifact_id);
CREATE INDEX idx_admin_audit_log_admin_key_id ON admin_audit_log(admin_key_id);

-- Bootstrap bundles for network initialization
CREATE TABLE bootstrap_bundles (
    id TEXT PRIMARY KEY,
    network_id TEXT NOT NULL,
    admin_public_key BLOB NOT NULL,
    admin_key_id TEXT NOT NULL REFERENCES admin_keys(key_id),
    seed_nodes_json TEXT NOT NULL,  -- JSON array of seed node descriptors
    version INTEGER NOT NULL DEFAULT 1,
    signature BLOB NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_bootstrap_bundles_network_id ON bootstrap_bundles(network_id);

-- Node port assignments (for random port support)
ALTER TABLE nodes ADD COLUMN port INTEGER DEFAULT 4433;
ALTER TABLE nodes ADD COLUMN admin_artifact_id TEXT REFERENCES admin_artifacts(id);

-- Trigger to update test_plans.actual_reporters when reports are inserted
CREATE TRIGGER update_test_plan_reporters AFTER INSERT ON test_reports
BEGIN
    UPDATE test_plans
    SET actual_reporters = (
        SELECT COUNT(DISTINCT node_id) FROM test_reports WHERE plan_id = NEW.plan_id
    )
    WHERE id = NEW.plan_id;
END;

-- Trigger to update applied_configs.applied_nodes when configs are applied
CREATE TRIGGER update_config_applied_nodes AFTER UPDATE OF status ON config_applications
WHEN NEW.status = 'applied'
BEGIN
    UPDATE applied_configs
    SET applied_nodes = (
        SELECT COUNT(*) FROM config_applications
        WHERE config_id = NEW.config_id AND status = 'applied'
    )
    WHERE id = NEW.config_id;
END;

-- Trigger to expire test plans
CREATE TRIGGER auto_expire_test_plans AFTER UPDATE ON test_plans
WHEN NEW.expires_at < CURRENT_TIMESTAMP AND NEW.status = 'active'
BEGIN
    UPDATE test_plans SET status = 'expired' WHERE id = NEW.id;
END;

-- Trigger to expire applied configs
CREATE TRIGGER auto_expire_applied_configs AFTER UPDATE ON applied_configs
WHEN NEW.expires_at < CURRENT_TIMESTAMP AND NEW.status = 'active'
BEGIN
    UPDATE applied_configs SET status = 'expired' WHERE id = NEW.id;
END;
