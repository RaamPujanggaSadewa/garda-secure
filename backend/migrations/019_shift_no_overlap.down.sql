-- rollback: clean
-- loses: nothing (drops only the shifts_no_overlap trigger and function)
-- notes: the one-shot clean-up of overlapping roster rows done by 019 up is not undone, and roster_cleanup stays: it is the only record of it
DROP TRIGGER IF EXISTS shifts_no_overlap ON shifts;
DROP FUNCTION IF EXISTS shifts_no_overlap();
