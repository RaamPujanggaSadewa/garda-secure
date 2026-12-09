-- rollback: lossy
-- loses: sites.active (every deactivated site becomes active again)
DROP INDEX IF EXISTS idx_sites_active;
ALTER TABLE sites DROP COLUMN IF EXISTS active;
