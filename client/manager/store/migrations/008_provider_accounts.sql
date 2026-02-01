-- Migration 008: Provider Accounts
--
-- CRITICAL SECURITY NOTE:
-- This table stores provider account metadata ONLY.
-- Provider credentials (tokens, API keys) are stored in macOS Keychain via
-- the secure store mechanism and NEVER written to this database.

CREATE TABLE IF NOT EXISTS provider_accounts (
    id TEXT PRIMARY KEY,
    provider_type TEXT NOT NULL,  -- 'digitalocean', 'aws', 'gcp', etc.
    name TEXT NOT NULL,            -- operator-defined friendly name
    status TEXT NOT NULL DEFAULT 'ACTIVE',  -- 'ACTIVE', 'INVALID', 'DISABLED'
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_verified_at TIMESTAMP,
    UNIQUE(provider_type, name)
);

CREATE INDEX IF NOT EXISTS idx_provider_accounts_type ON provider_accounts(provider_type);
CREATE INDEX IF NOT EXISTS idx_provider_accounts_status ON provider_accounts(status);

-- Update nodes table to reference provider accounts by ID instead of freeform text
-- (This is additive - old 'provider' column remains for backward compatibility)
ALTER TABLE nodes ADD COLUMN provider_account_id TEXT REFERENCES provider_accounts(id);

-- Update provision_templates to reference provider accounts
ALTER TABLE provision_templates ADD COLUMN provider_account_id TEXT REFERENCES provider_accounts(id);
