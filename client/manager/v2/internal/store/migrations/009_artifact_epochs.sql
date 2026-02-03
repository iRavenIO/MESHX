-- Migration 009: Artifact epoch tracking for admin-signed artifacts
-- Used by Manager to ensure monotonically increasing epochs when creating artifacts

CREATE TABLE IF NOT EXISTS artifact_epochs (
    id INTEGER PRIMARY KEY CHECK (id = 1),  -- Single row table
    current_epoch INTEGER NOT NULL DEFAULT 0,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Initialize with epoch 0
INSERT OR IGNORE INTO artifact_epochs (id, current_epoch) VALUES (1, 0);
