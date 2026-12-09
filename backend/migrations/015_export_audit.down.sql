-- rollback: lossy
-- loses: export_audit (every chain export recorded for TAQ-58)
DROP TABLE IF EXISTS export_audit;
DROP FUNCTION IF EXISTS export_audit_append_only();
