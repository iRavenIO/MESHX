-- Migration 008: Gossip & Node Discovery Support
-- Adds seeds/peers to enrollment artifacts and sync tracking tables

-- Add seeds and peers columns to artifacts table for enrollment data
-- Seeds: JSON array of seed endpoints included at enrollment time
-- Peers: JSON array of peer node IDs known at enrollment time
ALTER TABLE artifacts ADD COLUMN seeds TEXT DEFAULT '[]';
ALTER TABLE artifacts ADD COLUMN peers TEXT DEFAULT '[]';

-- Create sync_operations table for tracking network synchronization
CREATE TABLE IF NOT EXISTS sync_operations (
    id TEXT PRIMARY KEY,
    type TEXT NOT NULL CHECK(type IN ('full_sync', 'add_node_broadcast', 'remove_node_broadcast', 'key_rotation')),
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'in_progress', 'completed', 'failed', 'partial')),
    initiated_by TEXT NOT NULL,
    initiated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at TIMESTAMP,
    target_nodes TEXT DEFAULT '[]',  -- JSON array of target node IDs
    successful_nodes TEXT DEFAULT '[]',  -- JSON array of successfully synced node IDs
    failed_nodes TEXT DEFAULT '[]',  -- JSON array of failed node IDs with reasons
    payload TEXT,  -- JSON payload sent during sync (e.g., AddNode artifact)
    error_message TEXT,
    metadata TEXT DEFAULT '{}',  -- Additional JSON metadata
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Index for sync operation lookups
CREATE INDEX IF NOT EXISTS idx_sync_operations_type ON sync_operations(type);
CREATE INDEX IF NOT EXISTS idx_sync_operations_status ON sync_operations(status);
CREATE INDEX IF NOT EXISTS idx_sync_operations_initiated_at ON sync_operations(initiated_at);

-- Add gossip_status tracking to nodes table
-- Tracks whether node has received the latest network state
ALTER TABLE nodes ADD COLUMN gossip_last_sync TIMESTAMP;
ALTER TABLE nodes ADD COLUMN gossip_epoch INTEGER DEFAULT 0;
ALTER TABLE nodes ADD COLUMN gossip_status TEXT DEFAULT 'unknown' CHECK(gossip_status IN ('unknown', 'synced', 'behind', 'unreachable'));
