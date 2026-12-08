-- Only the rule is dropped. The clean-up of old roster rows is not undone, and
-- roster_cleanup stays: it is the only record of it.
DROP TRIGGER IF EXISTS shifts_no_overlap ON shifts;
DROP FUNCTION IF EXISTS shifts_no_overlap();
