-- rollback: lossy
-- loses: guards.deactivated_at (only the deactivation timestamps); guards.active still carries the deactivated state
DROP TRIGGER IF EXISTS guard_deactivated_at ON guards;
DROP FUNCTION IF EXISTS guard_deactivated_at();
ALTER TABLE guards DROP COLUMN IF EXISTS deactivated_at;
