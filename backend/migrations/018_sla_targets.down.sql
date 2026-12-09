-- rollback: lossy
-- loses: sla_targets (the scorecard targets an admin entered)
-- notes: no field record depends on them
DROP TABLE IF EXISTS sla_targets;
