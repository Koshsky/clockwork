-- Validate scheduling constraints against the final transaction state.
CREATE FUNCTION validate_task_dependency_dates() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM task_dependencies d
        JOIN tasks successor ON successor.id = d.task_id
        JOIN tasks predecessor ON predecessor.id = d.depends_on_task_id
        WHERE (CASE WHEN TG_TABLE_NAME = 'tasks' THEN
            d.task_id = NEW.id OR d.depends_on_task_id = NEW.id
            ELSE d.id = NEW.id END)
          AND (CASE WHEN d.type IN ('fs', 'ss') THEN successor.start_date ELSE successor.end_date END)
             < (CASE WHEN d.type IN ('ss', 'sf') THEN predecessor.start_date ELSE predecessor.end_date END)
    ) THEN
        RAISE EXCEPTION 'task dates violate dependency constraints' USING ERRCODE = '23514', CONSTRAINT = 'task_dependency_dates';
    END IF;
    RETURN NEW;
END;
$$;
CREATE CONSTRAINT TRIGGER trg_task_dependency_dates
AFTER INSERT OR UPDATE OF type, task_id, depends_on_task_id ON task_dependencies
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION validate_task_dependency_dates();
CREATE CONSTRAINT TRIGGER trg_task_dates_dependency
AFTER UPDATE OF start_date, end_date ON tasks
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
WHEN (OLD.start_date IS DISTINCT FROM NEW.start_date OR OLD.end_date IS DISTINCT FROM NEW.end_date)
EXECUTE FUNCTION validate_task_dependency_dates();
