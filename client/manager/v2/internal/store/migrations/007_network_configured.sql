-- Migration 007: Add network configuration tracking to nodes
-- Tracks whether IP forwarding and NAT rules have been configured on relay/exit nodes

-- Add network_configured column to nodes table
-- Default: false (network configuration not yet applied)
ALTER TABLE nodes ADD COLUMN network_configured BOOLEAN NOT NULL DEFAULT FALSE;

-- Add network_configured_at timestamp to track when network was last configured
ALTER TABLE nodes ADD COLUMN network_configured_at TIMESTAMP;
