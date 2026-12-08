-- Only the rule is dropped; the clean-up of old roster rows is not undone.
DROP TRIGGER IF EXISTS shifts_no_overlap ON shifts;
DROP FUNCTION IF EXISTS shifts_no_overlap();
