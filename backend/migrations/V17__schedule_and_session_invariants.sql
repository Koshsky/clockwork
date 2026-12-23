-- Ensure scheduling validations remain effective for concurrent and legacy writers.
CREATE FUNCTION prevent_task_dependency_cycle() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (
        WITH RECURSIVE walk(id) AS (
            SELECT NEW.depends_on_task_id
            UNION
            SELECT d.depends_on_task_id FROM task_dependencies d JOIN walk w ON d.task_id = w.id
            WHERE d.id IS DISTINCT FROM NEW.id
        )
        SELECT 1 FROM walk WHERE id = NEW.task_id
    ) THEN
        RAISE EXCEPTION 'task dependency cycle is not allowed' USING ERRCODE = '23514', CONSTRAINT = 'task_dependencies_acyclic';
    END IF;
    RETURN NEW;
END;
$$;

-- V15 takes the shared writer lock at statement level before reaching this trigger.
CREATE TRIGGER trg_task_dependency_prevent_cycle
BEFORE INSERT OR UPDATE OF task_id, depends_on_task_id ON task_dependencies
FOR EACH ROW EXECUTE FUNCTION prevent_task_dependency_cycle();

-- Removing the last administrator is prohibited even during concurrent writes.
CREATE FUNCTION preserve_last_admin() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.preset = 'admin' THEN
        IF TG_OP = 'UPDATE' THEN
            IF NEW.preset = 'admin' THEN RETURN NEW; END IF;
        END IF;
        IF NOT EXISTS (SELECT 1 FROM users WHERE preset = 'admin' AND id <> OLD.id) THEN
            RAISE EXCEPTION 'cannot remove last administrator' USING ERRCODE = '23514', CONSTRAINT = 'users_last_admin';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER trg_users_preserve_last_admin BEFORE UPDATE OF preset OR DELETE ON users
FOR EACH ROW EXECUTE FUNCTION preserve_last_admin();

-- Expired predecessors may be purged without deleting newer sessions.
ALTER TABLE refresh_sessions DROP CONSTRAINT refresh_sessions_replaced_by_fkey;
ALTER TABLE refresh_sessions ADD CONSTRAINT refresh_sessions_replaced_by_fkey
    FOREIGN KEY (replaced_by) REFERENCES refresh_sessions(id) ON DELETE SET NULL;

-- Clamp child dates even when opposing boundary changes cancel the net shift.
CREATE OR REPLACE FUNCTION fn_projects_shift_process_dates()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
	shift_days INTEGER := 0;
	parent_len INTEGER;
BEGIN
	IF NEW.start_date > OLD.start_date THEN
		shift_days := shift_days + (NEW.start_date - OLD.start_date);
	END IF;

	IF NEW.end_date < OLD.end_date THEN
		shift_days := shift_days + (NEW.end_date - OLD.end_date);
	END IF;

	parent_len := NEW.end_date - NEW.start_date;

	IF NEW.start_date > OLD.start_date OR NEW.end_date < OLD.end_date THEN
		UPDATE processes p
		SET
			start_date = CASE
				WHEN (p.end_date - p.start_date) > parent_len THEN NEW.start_date
				WHEN (p.start_date + shift_days) < NEW.start_date THEN NEW.start_date
				WHEN (p.end_date + shift_days) > NEW.end_date THEN NEW.end_date - (p.end_date - p.start_date)
				ELSE p.start_date + shift_days
			END,
			end_date = CASE
				WHEN (p.end_date - p.start_date) > parent_len THEN NEW.end_date
				WHEN (p.start_date + shift_days) < NEW.start_date THEN NEW.start_date + (p.end_date - p.start_date)
				WHEN (p.end_date + shift_days) > NEW.end_date THEN NEW.end_date
				ELSE p.end_date + shift_days
			END,
			updated_at = NOW()
		WHERE p.project_id = NEW.id;
	END IF;

	RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION fn_processes_shift_task_dates()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
	shift_days INTEGER := 0;
	parent_len INTEGER;
BEGIN
	IF NEW.start_date > OLD.start_date THEN
		shift_days := shift_days + (NEW.start_date - OLD.start_date);
	END IF;

	IF NEW.end_date < OLD.end_date THEN
		shift_days := shift_days + (NEW.end_date - OLD.end_date);
	END IF;

	parent_len := NEW.end_date - NEW.start_date;

	IF NEW.start_date > OLD.start_date OR NEW.end_date < OLD.end_date THEN
		UPDATE tasks t
		SET
			start_date = CASE
				WHEN (t.end_date - t.start_date) > parent_len THEN NEW.start_date
				WHEN (t.start_date + shift_days) < NEW.start_date THEN NEW.start_date
				WHEN (t.end_date + shift_days) > NEW.end_date THEN NEW.end_date - (t.end_date - t.start_date)
				ELSE t.start_date + shift_days
			END,
			end_date = CASE
				WHEN (t.end_date - t.start_date) > parent_len THEN NEW.end_date
				WHEN (t.start_date + shift_days) < NEW.start_date THEN NEW.start_date + (t.end_date - t.start_date)
				WHEN (t.end_date + shift_days) > NEW.end_date THEN NEW.end_date
				ELSE t.end_date + shift_days
			END,
			updated_at = NOW()
		WHERE t.process_id = NEW.id;
	END IF;

	RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION fn_processes_shift_milestone_dates()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
	shift_days INTEGER := 0;
BEGIN
	IF NEW.start_date > OLD.start_date THEN
		shift_days := shift_days + (NEW.start_date - OLD.start_date);
	END IF;

	IF NEW.end_date < OLD.end_date THEN
		shift_days := shift_days + (NEW.end_date - OLD.end_date);
	END IF;

	IF NEW.start_date > OLD.start_date OR NEW.end_date < OLD.end_date THEN
		UPDATE milestones m
		SET
			date = CASE
				WHEN (m.date + shift_days) < NEW.start_date THEN NEW.start_date
				WHEN (m.date + shift_days) > NEW.end_date THEN NEW.end_date
				ELSE m.date + shift_days
			END,
			updated_at = NOW()
		WHERE m.process_id = NEW.id;
	END IF;

	RETURN NEW;
END;
$$;
