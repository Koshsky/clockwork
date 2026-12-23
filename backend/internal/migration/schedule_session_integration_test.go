package migration //nolint:testpackage // Rehearses invariants in an isolated migrated schema.

import (
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	authsession "github.com/Koshsky/erp-backend/internal/auth/repository/sqlc"

	dependency "github.com/Koshsky/erp-backend/internal/project_mgmt/task_dependency/repository/sqlc"
	calendar "github.com/Koshsky/erp-backend/internal/timesheet/calendar/repository/sqlc"
	resource "github.com/Koshsky/erp-backend/internal/timesheet/resource/repository/sqlc"
)

func TestSchedulingInvariants(t *testing.T) {
	t.Parallel()
	pool := testPool(t, true)
	if err := Run(t.Context(), pool, testLogger()); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(t.Context(), `INSERT INTO users (id, username, first_name,last_name,password_hash,preset)
VALUES (1,'admin_test','Admin','Test','fixture','admin');
INSERT INTO projects(id,code,priority,owner_id,start_date,end_date) VALUES (1,'demo',1,1,'2026-01-01','2026-01-30');
INSERT INTO processes(id,project_id,sort_order,title,owner_id,start_date,end_date)
VALUES (1,1,1,'Process',1,'2026-01-01','2026-01-30');
INSERT INTO tasks(id,process_id,title,owner_id,start_date,end_date,sort_order)
SELECT n,1,'Task '||n,1,'2026-01-01','2026-01-02',n FROM generate_series(1,105) n;
INSERT INTO milestones(process_id,title,content,date) VALUES (1,'milestone','','2026-01-30');
INSERT INTO task_dependencies(task_id,depends_on_task_id,type)
SELECT n,n-1,'ss' FROM generate_series(2,103) n;`)
	if err != nil {
		t.Fatal(err)
	}
	repo := dependency.New(pool)
	cycle, err := repo.DependencyCycle(t.Context(), dependency.DependencyCycleParams{TaskID: 1, DependsOnTaskID: 103})
	if err != nil || !cycle {
		t.Fatalf("long graph cycle: %v %v", cycle, err)
	}
	if _, err = pool.Exec(
		t.Context(),
		"INSERT INTO task_dependencies(task_id,depends_on_task_id,type) VALUES(1,103,'ss')",
	); err == nil {
		t.Fatal("long graph cycle accepted")
	}
	// The two reverse links start concurrently; exactly one may commit.
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, pair := range [][2]int{{104, 105}, {105, 104}} {
		wg.Go(func() {
			<-start
			_, insertErr := pool.Exec(
				t.Context(),
				"INSERT INTO task_dependencies(task_id,depends_on_task_id,type) VALUES($1,$2,'ss')",
				pair[0],
				pair[1],
			)
			results <- insertErr
		})
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for result := range results {
		if result == nil {
			success++
		} else {
			var pgErr *pgconn.PgError
			if !errors.As(result, &pgErr) || pgErr.ConstraintName != "task_dependencies_acyclic" {
				t.Fatal(result)
			}
		}
	}
	if success != 1 {
		t.Fatalf("reverse edges committed: %d", success)
	}
	// Symmetric project shortening must clamp the process, its tasks, and milestones.
	if _, err = pool.Exec(
		t.Context(),
		`UPDATE projects SET start_date='2026-01-05',end_date='2026-01-26' WHERE id=1`,
	); err != nil {
		t.Fatal(err)
	}
	var outside int
	if err = pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM processes WHERE start_date<'2026-01-05' OR end_date>'2026-01-26') + (SELECT count(*) FROM tasks WHERE start_date<'2026-01-05' OR end_date>'2026-01-26') + (SELECT count(*) FROM milestones WHERE date<'2026-01-05' OR date>'2026-01-26')`).
		Scan(&outside); err != nil ||
		outside != 0 {
		t.Fatalf("children outside new bounds: %d %v", outside, err)
	}
}

func TestLastAdminAndExpiredSessions(t *testing.T) {
	t.Parallel()
	pool := testPool(t, true)
	if err := Run(t.Context(), pool, testLogger()); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(t.Context(), `INSERT INTO users(id,username,first_name,last_name,password_hash,preset) VALUES
(1,'first','First','Admin','fixture','admin'),(2,'second','Second','Admin','fixture','admin'),(3,'worker','Worker','Test','fixture','worker');
INSERT INTO refresh_sessions(id,user_id,token_hash,expires_at) VALUES (1,3,'old',now()-interval '40 days');
INSERT INTO refresh_sessions(id,user_id,token_hash,expires_at,replaced_by) VALUES (2,3,'new',now()+interval '1 day',1);
DELETE FROM refresh_sessions WHERE expires_at<now()-interval '30 days';`)
	if err != nil {
		t.Fatal(err)
	}
	var retained int
	if err = pool.QueryRow(t.Context(), `SELECT count(*) FROM refresh_sessions WHERE id=2 AND replaced_by IS NULL`).
		Scan(&retained); err != nil ||
		retained != 1 {
		t.Fatalf("child session: %d, %v", retained, err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { <-start; _, e := pool.Exec(t.Context(), `DELETE FROM users WHERE id=1`); results <- e })
	wg.Go(func() {
		<-start
		_, e := pool.Exec(t.Context(), `UPDATE users SET preset='worker' WHERE id=2`)
		results <- e
	})
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for result := range results {
		if result == nil {
			success++
		} else {
			var pgErr *pgconn.PgError
			if !errors.As(result, &pgErr) || pgErr.ConstraintName != "users_last_admin" {
				t.Fatal(result)
			}
		}
	}
	if success != 1 {
		t.Fatalf("admin removals committed: %d", success)
	}
	if _, err = pool.Exec(t.Context(), `DELETE FROM users WHERE preset='admin'`); err == nil {
		t.Fatal("last admin deleted")
	}
}

func TestCalendarClipsAbsencesToEmployment(t *testing.T) {
	t.Parallel()
	pool := testPool(t, true)
	if err := Run(t.Context(), pool, testLogger()); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(
		t.Context(),
		`INSERT INTO users(id,username,first_name,last_name,password_hash,preset,hire_date,termination_date)
VALUES (1,'worker','Worker','Test','fixture','worker','2026-01-10','2026-01-20');
INSERT INTO resources(id,code,title,owner_id) VALUES(1,'r','Resource',1);
INSERT INTO resource_members(resource_id,user_id) VALUES(1,1);
INSERT INTO states(id,code,name,is_available) VALUES(1,'a','Absent',false);
INSERT INTO user_states(user_id,state_id,start_date,end_date) VALUES(1,1,'2026-01-01','2026-01-08'),(1,1,'2026-01-09','2026-01-11'),(1,1,'2026-01-20','2026-01-23'),(1,1,'2026-01-25','2026-01-26');`,
	)
	if err != nil {
		t.Fatal(err)
	}
	repo := calendar.New(pool)
	rows, err := repo.ListUnavailableRanges(
		t.Context(),
		calendar.ListUnavailableRangesParams{StartDate: "2026-01-01", EndDate: "2026-01-31"},
	)
	if err != nil || len(rows) != 2 {
		t.Fatalf("unexpected rows: %+v %v", rows, err)
	}
	if rows[0].StartDate != "2026-01-10" || rows[0].EndDate != "2026-01-11" || rows[1].StartDate != "2026-01-20" ||
		rows[1].EndDate != "2026-01-20" {
		t.Fatalf("ranges not clipped: %+v", rows)
	}
	verifyResourceAbsenceEmployment(t, pool)
}

func verifyResourceAbsenceEmployment(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	rows, err := resource.New(pool).ListResourceAbsence(t.Context(), resource.ListResourceAbsenceParams{
		ResourceID: 1, StartDate: "2026-01-01", EndDate: "2026-01-31",
	})
	if err != nil || len(rows) != 2 {
		t.Fatalf("unexpected resource absence details: %+v %v", rows, err)
	}
	if rows[0].StartDate != "2026-01-10" || rows[0].EndDate != "2026-01-11" ||
		rows[1].StartDate != "2026-01-20" || rows[1].EndDate != "2026-01-20" {
		t.Fatalf("resource absence ranges not clipped: %+v", rows)
	}
}

func TestProcessShorteningPreservesLinkedDurations(t *testing.T) {
	t.Parallel()
	pool := testPool(t, true)
	if err := Run(t.Context(), pool, testLogger()); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(t.Context(), `INSERT INTO users (id, username, first_name,last_name,password_hash,preset)
VALUES (1,'admin_test','Admin','Test','fixture','admin');
INSERT INTO projects(id,code,priority,owner_id,start_date,end_date) VALUES (1,'demo',1,1,'2026-01-01','2026-01-20');
INSERT INTO processes(id,project_id,sort_order,title,owner_id,start_date,end_date)
VALUES (1,1,1,'Process',1,'2026-01-01','2026-01-20');
INSERT INTO tasks(id,process_id,title,owner_id,start_date,end_date,sort_order) VALUES
    (1,1,'A',1,'2026-01-01','2026-01-06',1),(2,1,'B',1,'2026-01-06','2026-01-08',2),
    (3,1,'C',1,'2026-01-11','2026-01-15',3),(4,1,'D',1,'2026-01-15','2026-01-19',4);
INSERT INTO task_dependencies(task_id,depends_on_task_id,type) VALUES(2,1,'fs'),(4,3,'fs');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(
		t.Context(),
		`UPDATE projects SET start_date='2026-01-05', end_date='2026-01-16' WHERE id=1`,
	); err != nil {
		t.Fatal(err)
	}
	assertShortenedTaskDates(t, pool)
	// Two linked durations no longer fit. The attempted shortening must leave
	// the entire project, process and task schedule unchanged.
	if _, err = pool.Exec(t.Context(), `UPDATE processes SET end_date='2026-01-11' WHERE id=1`); err == nil {
		t.Fatal("an impossible process schedule was accepted")
	}
	assertShortenedTaskDates(t, pool)
	var unchanged bool
	const processBounds = `SELECT start_date='2026-01-05' AND end_date='2026-01-16' FROM processes WHERE id=1`
	if err = pool.QueryRow(t.Context(), processBounds).Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("process dates changed on rollback: %v %v", unchanged, err)
	}
}

func assertShortenedTaskDates(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var matched int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM tasks WHERE
    (id=1 AND start_date='2026-01-05' AND end_date='2026-01-10') OR
    (id=2 AND start_date='2026-01-10' AND end_date='2026-01-12') OR
    (id=3 AND start_date='2026-01-08' AND end_date='2026-01-12') OR
    (id=4 AND start_date='2026-01-12' AND end_date='2026-01-16')`).Scan(&matched); err != nil || matched != 4 {
		t.Fatalf("linked task dates or durations changed unexpectedly: %d %v", matched, err)
	}
}

func TestSessionFamilySurvivesPredecessorCleanup(t *testing.T) {
	t.Parallel()
	pool := testPool(t, true)
	runner, err := engine(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err = runner.Migrate(18); err != nil {
		t.Fatal(err)
	}
	if err = closeEngine(runner); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(t.Context(), `INSERT INTO users(id,username,first_name,last_name,password_hash,preset)
VALUES (1,'worker','Worker','Test','fixture','worker');
INSERT INTO refresh_sessions(id,user_id,token_hash,expires_at) VALUES (1,1,'old',now()-interval '40 days');
INSERT INTO refresh_sessions(id,user_id,token_hash,expires_at,replaced_by) VALUES
(2,1,'left',now()+interval '1 day',1),(3,1,'right',now()+interval '1 day',1);
INSERT INTO refresh_sessions(id,user_id,token_hash,expires_at) VALUES (4,1,'separate',now()+interval '1 day');`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Run(t.Context(), pool, testLogger()); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(t.Context(), `INSERT INTO refresh_sessions(id,user_id,token_hash,expires_at,replaced_by)
VALUES (5,1,'latest',now()+interval '1 day',3);
DELETE FROM refresh_sessions WHERE id=1;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = authsession.New(pool).RevokeSessionFamily(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	var revoked, untouched int
	if err = pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE id IN (2,3,5) AND revoked_at IS NOT NULL),
count(*) FILTER (WHERE id=4 AND revoked_at IS NULL) FROM refresh_sessions`).Scan(&revoked, &untouched); err != nil || revoked != 3 || untouched != 1 {
		t.Fatalf("family logout after cleanup: revoked=%d independent=%d error=%v", revoked, untouched, err)
	}
}
