-- rollback: lossy
-- loses: attendance_overrides, site_floorplans; incidents.gps_lat/gps_lng; devices.health/health_at; patrol_sessions.route_snapshot; incidents_effective view
-- notes: restoring the strict channel CHECKs fails if rules use channels other than email/whatsapp; delete those rules first. Floor plan objects in the photos bucket are not removed
DROP INDEX IF EXISTS idx_notification_log_created;
DROP INDEX IF EXISTS idx_visitor_created;
DROP INDEX IF EXISTS idx_scans_retention;
DROP INDEX IF EXISTS idx_attendance_retention;

DROP TABLE IF EXISTS site_floorplans;
ALTER TABLE patrol_sessions DROP COLUMN IF EXISTS route_snapshot;
DROP VIEW IF EXISTS incidents_effective;
ALTER TABLE devices   DROP COLUMN IF EXISTS health_at, DROP COLUMN IF EXISTS health;
ALTER TABLE incidents DROP COLUMN IF EXISTS gps_lng, DROP COLUMN IF EXISTS gps_lat;
DROP TABLE IF EXISTS attendance_overrides;
DROP INDEX IF EXISTS idx_sos_unacknowledged;

ALTER TABLE ops_alert_rules    DROP CONSTRAINT IF EXISTS chk_ops_alert_rules_channel_name;
ALTER TABLE notification_rules DROP CONSTRAINT IF EXISTS chk_notification_rules_channel_name;
ALTER TABLE ops_alert_rules
    ADD CONSTRAINT ops_alert_rules_channel_check CHECK (channel IN ('email', 'whatsapp'));
ALTER TABLE notification_rules
    ADD CONSTRAINT notification_rules_channel_check CHECK (channel IN ('email', 'whatsapp'));
