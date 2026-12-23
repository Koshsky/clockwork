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

-- Find a duration-preserving schedule inside the new process bounds after the
-- regular clamp. A backward pass computes the latest permissible start of
-- each node; the forward pass keeps its clamped date wherever feasible.
CREATE FUNCTION fit_process_dependencies(process_key BIGINT, process_start DATE, process_end DATE)
RETURNS VOID LANGUAGE plpgsql AS $$
DECLARE
    pending BIGINT[];
    ordered BIGINT[] := '{}';
    node BIGINT;
    node_start DATE;
    node_duration INTEGER;
    latest_dates JSONB := '{}';
    latest_start DATE;
    minimum_start DATE;
    proposed_start DATE;
    edge RECORD;
    offset_days INTEGER;
    position INTEGER;
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM task_dependencies d
        JOIN tasks p ON p.id = d.depends_on_task_id
        JOIN tasks s ON s.id = d.task_id
        WHERE s.process_id = process_key AND
            (CASE WHEN d.type IN ('fs', 'ss') THEN s.start_date ELSE s.end_date END)
            < (CASE WHEN d.type IN ('ss', 'sf') THEN p.start_date ELSE p.end_date END)
    ) THEN
        RETURN;
    END IF;

    SELECT ARRAY(SELECT id FROM tasks WHERE process_id = process_key AND parent_id IS NULL ORDER BY id)
        INTO pending;
    WHILE cardinality(pending) > 0 LOOP
        SELECT candidate INTO node FROM unnest(pending) AS ids(candidate)
        WHERE NOT EXISTS (SELECT 1 FROM task_dependencies d
            WHERE d.task_id = candidate AND d.depends_on_task_id = ANY(pending))
        ORDER BY candidate LIMIT 1;
        IF node IS NULL THEN
            RAISE EXCEPTION 'task dependency graph is cyclic' USING ERRCODE = '23514', CONSTRAINT = 'task_dependency_dates';
        END IF;
        ordered := array_append(ordered, node);
        pending := array_remove(pending, node);
    END LOOP;

    FOR position IN REVERSE cardinality(ordered)..1 LOOP
        node := ordered[position];
        SELECT end_date - start_date INTO node_duration FROM tasks WHERE id = node;
        latest_start := process_end - node_duration;
        FOR edge IN SELECT d.type, d.task_id, s.end_date - s.start_date AS duration
            FROM task_dependencies d JOIN tasks s ON s.id = d.task_id WHERE d.depends_on_task_id = node LOOP
            offset_days := (CASE WHEN edge.type IN ('fs', 'ff') THEN node_duration ELSE 0 END)
                - (CASE WHEN edge.type IN ('ff', 'sf') THEN edge.duration ELSE 0 END);
            latest_start := LEAST(latest_start, (latest_dates->>edge.task_id::text)::date - offset_days);
        END LOOP;
        IF latest_start < process_start THEN
            RAISE EXCEPTION 'task dependencies do not fit process dates' USING ERRCODE = '23514', CONSTRAINT = 'task_dependency_dates';
        END IF;
        latest_dates := latest_dates || jsonb_build_object(node::text, latest_start);
    END LOOP;

    FOREACH node IN ARRAY ordered LOOP
        SELECT start_date, end_date - start_date INTO node_start, node_duration FROM tasks WHERE id = node;
        SELECT MAX((CASE WHEN d.type IN ('fs', 'ff') THEN p.end_date ELSE p.start_date END)
            - (CASE WHEN d.type IN ('ff', 'sf') THEN node_duration ELSE 0 END))
        INTO minimum_start FROM task_dependencies d JOIN tasks p ON p.id = d.depends_on_task_id WHERE d.task_id = node;
        latest_start := (latest_dates->>node::text)::date;
        proposed_start := GREATEST(process_start, minimum_start, LEAST(node_start, latest_start));
        IF proposed_start > latest_start THEN
            RAISE EXCEPTION 'task dependencies do not fit process dates' USING ERRCODE = '23514', CONSTRAINT = 'task_dependency_dates';
        END IF;
        IF proposed_start <> node_start THEN
            UPDATE tasks SET start_date = proposed_start, end_date = proposed_start + node_duration, updated_at = NOW()
            WHERE id = node;
        END IF;
    END LOOP;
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
		PERFORM fit_process_dependencies(NEW.id, NEW.start_date, NEW.end_date);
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
