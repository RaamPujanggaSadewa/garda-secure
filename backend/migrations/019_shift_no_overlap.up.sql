-- TAQ-30: a guard never has two shifts at the same time, over all sites.
-- A trigger, not an exclusion constraint: old data may already overlap and
-- must not stop the upgrade. Times are timestamptz, so sites in different
-- time zones and night shifts compare correctly; [start, end) may touch.

CREATE FUNCTION shifts_no_overlap() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- One writer per guard until commit; the check below then sees the rows of
    -- whoever held the lock before.
    PERFORM pg_advisory_xact_lock(hashtextextended('shift:' || NEW.guard_id::text, 0));
    IF EXISTS (
        SELECT 1 FROM shifts s
        WHERE s.guard_id = NEW.guard_id AND s.id <> NEW.id
          AND s.start_time < NEW.end_time AND s.end_time > NEW.start_time
          -- The generator re-inserting an occurrence is left to its ON CONFLICT.
          AND NOT (TG_OP = 'INSERT' AND NEW.template_id IS NOT NULL
                   AND s.template_id IS NOT DISTINCT FROM NEW.template_id AND s.start_time = NEW.start_time)
    ) THEN
        RAISE EXCEPTION 'guard already has a shift at that time'
            USING ERRCODE = 'exclusion_violation', CONSTRAINT = 'shifts_no_overlap';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER shifts_no_overlap BEFORE INSERT OR UPDATE OF guard_id, start_time, end_time ON shifts
    FOR EACH ROW EXECUTE FUNCTION shifts_no_overlap();

-- Leftovers of guards moved to another site before the move cleaned up: they
-- would block the roster at the new site and flag the guard absent every day.
-- Past shifts, shifts with attendance and guards without a site stay. What is
-- removed or switched off is kept here (runbook: how to put it back). The rows
-- are jsonb, so this is not another table that "uses" a site (TAQ-25).
CREATE TABLE IF NOT EXISTS roster_cleanup (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind       text        NOT NULL,  -- shift | template
    data       jsonb       NOT NULL,
    removed_at timestamptz NOT NULL DEFAULT now()
);

WITH off AS (
    UPDATE shift_templates t SET active = false, updated_at = now()
    FROM guards g
    WHERE g.id = t.guard_id AND t.active AND g.site_id <> t.site_id
    RETURNING t.*
)
INSERT INTO roster_cleanup (kind, data) SELECT 'template', to_jsonb(off) FROM off;

WITH gone AS (
    DELETE FROM shifts s USING guards g
    WHERE g.id = s.guard_id AND g.site_id <> s.site_id AND s.start_time > now()
      AND NOT EXISTS (SELECT 1 FROM attendance_records a WHERE a.shift_id = s.id)
    RETURNING s.*
)
INSERT INTO roster_cleanup (kind, data) SELECT 'shift', to_jsonb(gone) FROM gone;

DO $$
DECLARE n bigint;
BEGIN
    SELECT count(*) INTO n FROM roster_cleanup;
    IF n > 0 THEN
        RAISE WARNING 'migration 019 removed or switched off % roster rows of moved guards, see table roster_cleanup', n;
    END IF;
END $$;
