-- TAQ-66: when a guard was deactivated. A shift that starts after it (plus the
-- site's clock window) no longer counts as one the guard is on. The trigger
-- covers every writer, also an older release after a rollback of the images.
ALTER TABLE guards ADD COLUMN deactivated_at timestamptz;

-- Guards already inactive: their last change is the closest known time.
UPDATE guards SET deactivated_at = updated_at WHERE status <> 'active';

CREATE FUNCTION guard_deactivated_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status = 'active' THEN
    NEW.deactivated_at := NULL;
  ELSIF TG_OP = 'INSERT' THEN
    NEW.deactivated_at := now();
  ELSIF OLD.status = 'active' THEN
    NEW.deactivated_at := now();
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER guard_deactivated_at BEFORE INSERT OR UPDATE OF status ON guards
  FOR EACH ROW EXECUTE FUNCTION guard_deactivated_at();
