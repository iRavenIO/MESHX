-- 004_provider_ssh_key.sql
-- Add SSH key path to provider accounts for remote installation

-- Add ssh_key_path column to provider_accounts
ALTER TABLE provider_accounts ADD COLUMN ssh_key_path TEXT;

-- Add default SSH user column (default root for cloud providers)
ALTER TABLE provider_accounts ADD COLUMN ssh_user TEXT DEFAULT 'root';

-- Update settings to include git token for repo cloning
INSERT OR IGNORE INTO settings (key, value) VALUES
    ('install_git_token', '""'),
    ('install_git_repo', '"https://github.com/iRavenIO/MESHX"');
