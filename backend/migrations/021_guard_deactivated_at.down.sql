-- Only the deactivation times are lost.
DROP TRIGGER IF EXISTS guard_deactivated_at ON guards;
DROP FUNCTION IF EXISTS guard_deactivated_at();
ALTER TABLE guards DROP COLUMN IF EXISTS deactivated_at;
