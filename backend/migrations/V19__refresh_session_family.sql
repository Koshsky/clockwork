-- Preserve family-wide logout after expired predecessors are removed.
ALTER TABLE refresh_sessions ADD COLUMN family_id BIGINT;
WITH RECURSIVE families(id, family_id) AS (
    SELECT id, id FROM refresh_sessions WHERE replaced_by IS NULL
    UNION ALL
    SELECT s.id, f.family_id FROM refresh_sessions s JOIN families f ON s.replaced_by = f.id
)
UPDATE refresh_sessions s SET family_id = f.family_id FROM families f WHERE s.id = f.id;
-- Existing malformed cycles have no root. Treat each inaccessible node as an
-- independent family instead of blocking the upgrade of an otherwise valid DB.
UPDATE refresh_sessions SET family_id = id WHERE family_id IS NULL;
ALTER TABLE refresh_sessions ALTER COLUMN family_id SET NOT NULL;
CREATE INDEX refresh_sessions_family_idx ON refresh_sessions (user_id, family_id);

CREATE FUNCTION set_refresh_session_family() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.replaced_by IS NOT NULL THEN
        SELECT family_id INTO NEW.family_id FROM refresh_sessions WHERE id = NEW.replaced_by;
    ELSE
        NEW.family_id := NEW.id;
    END IF;
    NEW.family_id := COALESCE(NEW.family_id, NEW.id);
    RETURN NEW;
END;
$$;
CREATE TRIGGER trg_refresh_session_family
BEFORE INSERT ON refresh_sessions FOR EACH ROW EXECUTE FUNCTION set_refresh_session_family();
