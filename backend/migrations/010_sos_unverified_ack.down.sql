-- rollback: lossy
-- loses: sos_alerts.unverified_ack_by/unverified_ack_at (tablet acknowledgements that were not PIN-verified)
-- notes: the alerts those columns belong to are unacknowledged either way
ALTER TABLE sos_alerts
    DROP COLUMN IF EXISTS unverified_ack_by,
    DROP COLUMN IF EXISTS unverified_ack_at;
