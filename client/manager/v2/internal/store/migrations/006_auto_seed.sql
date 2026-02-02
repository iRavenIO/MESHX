-- Migration 006: Add auto_seed flag to nodes
-- Enables automatic inclusion of relay/exit nodes as seeds in client enrollment bundles

-- Add auto_seed column to nodes table
-- Default: true for relay nodes, false for others
ALTER TABLE nodes ADD COLUMN auto_seed BOOLEAN NOT NULL DEFAULT FALSE;

-- Set auto_seed = true for existing relay nodes that have IP addresses
-- These are typically seed nodes that should be included in client bundles
UPDATE nodes SET auto_seed = TRUE
WHERE role = 'relay'
  AND ip_address IS NOT NULL
  AND ip_address != ''
  AND (status = 'activated' OR status = 'connected');

-- Also set for exit nodes with IP addresses
UPDATE nodes SET auto_seed = TRUE
WHERE role = 'exit'
  AND ip_address IS NOT NULL
  AND ip_address != ''
  AND (status = 'activated' OR status = 'connected');
