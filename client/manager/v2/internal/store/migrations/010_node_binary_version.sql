-- Migration 010: Track binary version on nodes
-- Used by Manager to track which version each node is running

ALTER TABLE nodes ADD COLUMN binary_version TEXT DEFAULT 'unknown';
ALTER TABLE nodes ADD COLUMN binary_updated_at TIMESTAMP;

-- Create index for version queries
CREATE INDEX IF NOT EXISTS idx_nodes_binary_version ON nodes(binary_version);
