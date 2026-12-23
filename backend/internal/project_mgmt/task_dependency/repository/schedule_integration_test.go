package repository_test

import (
	"context"
	"crypto/rand"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	access "github.com/Koshsky/erp-backend/internal/authz/domain"
	"github.com/Koshsky/erp-backend/internal/migration"
	"github.com/Koshsky/erp-backend/internal/project_mgmt/process"
	processdto "github.com/Koshsky/erp-backend/internal/project_mgmt/process/dto"
	processrepo "github.com/Koshsky/erp-backend/internal/project_mgmt/process/repository"
	"github.com/Koshsky/erp-backend/internal/project_mgmt/project"
	projectdto "github.com/Koshsky/erp-backend/internal/project_mgmt/project/dto"
	projectrepo "github.com/Koshsky/erp-backend/internal/project_mgmt/project/repository"
	"github.com/Koshsky/erp-backend/internal/project_mgmt/task"
	taskdto "github.com/Koshsky/erp-backend/internal/project_mgmt/task/dto"
	taskrepo "github.com/Koshsky/erp-backend/internal/project_mgmt/task/repository"
	dependency "github.com/Koshsky/erp-backend/internal/project_mgmt/task_dependency"
	"github.com/Koshsky/erp-backend/internal/project_mgmt/task_dependency/dto"
	"github.com/Koshsky/erp-backend/internal/project_mgmt/task_dependency/repository"
	resource "github.com/Koshsky/erp-backend/internal/timesheet/resource"
	resrepo "github.com/Koshsky/erp-backend/internal/timesheet/resource/repository"
	"github.com/Koshsky/erp-backend/internal/tracing"
	"github.com/Koshsky/erp-backend/pkg/date"
)

func TestAtomicScheduleCascade(t *testing.T) {
	t.Parallel()
	url := os.Getenv("MIGRATION_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("isolated PostgreSQL fixture required")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cfg.ConnConfig.Database, "erp_migrator_") {
		t.Fatal("integration tests require an isolated erp_migrator_ database")
	}
	base, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	schema := pgx.Identifier{"cascade_" + strings.ToLower(rand.Text())}.Sanitize()
	if _, err = base.Exec(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, dropErr := base.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); dropErr != nil {
			t.Error(dropErr)
		}
	}()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	cfg.ConnConfig.RuntimeParams["application_name"] = schema
	cfg.MaxConns = max(cfg.MaxConns, 5)
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	logger := slog.New(slog.DiscardHandler)
	if err = migration.Run(t.Context(), pool, logger); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(
		t.Context(),
		`INSERT INTO users(id,username,first_name,last_name,password_hash,preset) VALUES (1,'admin_test','Admin','Test','fixture','admin');
INSERT INTO projects(id,code,priority,owner_id,start_date,end_date) VALUES(1,'p',1,1,'2026-01-01','2026-01-31');
INSERT INTO processes(id,project_id,sort_order,title,owner_id,start_date,end_date) VALUES(1,1,1,'p',1,'2026-01-01','2026-01-31');
INSERT INTO tasks(id,process_id,title,owner_id,start_date,end_date,sort_order) VALUES
(1,1,'A',1,'2026-01-01','2026-01-05',1),(2,1,'B',1,'2026-01-01','2026-01-03',2),(3,1,'C',1,'2026-01-03','2026-01-04',3);
INSERT INTO task_dependencies(task_id,depends_on_task_id,type) VALUES(3,2,'ss');`,
	)
	if err != nil {
		t.Fatal(err)
	}
	deps := dependency.NewService(logger, tracing.New(nil), repository.NewTaskDependencyRepository(logger, pool))
	tasks := task.NewService(logger, tracing.New(nil), taskrepo.NewTaskRepository(logger, pool), deps)
	ctx := access.WithActor(t.Context(), access.UserContext{ID: 1, Admin: true})
	assertDates := func(id int64, start, end date.Date) {
		t.Helper()
		var s, e date.Date
		if err = pool.QueryRow(ctx, "SELECT start_date,end_date FROM tasks WHERE id=$1", id).
			Scan(&s, &e); err != nil || s != start ||
			e != end {
			t.Fatalf("task %d: %s–%s, err %v", id, s, e, err)
		}
	}
	if _, err = deps.CreateDependency(
		ctx,
		2,
		dto.CreateDependencyRequest{DependsOnTaskID: 1, Type: "fs", Cascade: true},
	); err != nil {
		t.Fatal(err)
	}
	assertDates(2, "2026-01-05", "2026-01-07")
	assertDates(3, "2026-01-05", "2026-01-06")
	if _, err = deps.UpdateDependencyType(
		ctx,
		3,
		1,
		dto.UpdateDependencyRequest{Type: "fs", Cascade: true},
	); err != nil {
		t.Fatal(err)
	}
	assertDates(3, "2026-01-07", "2026-01-08")
	if _, err = tasks.UpdateTask(
		ctx,
		1,
		taskdto.UpdateTaskRequest{EndDate: new(date.Date("2026-01-10")), Cascade: true},
	); err != nil {
		t.Fatal(err)
	}
	assertDates(2, "2026-01-10", "2026-01-12")
	assertDates(3, "2026-01-12", "2026-01-13")
	// Unauthorized downstream changes must not persist any date.
	denied := access.WithActor(t.Context(), access.UserContext{ID: 99})
	if _, err = tasks.UpdateTask(
		denied,
		1,
		taskdto.UpdateTaskRequest{EndDate: new(date.Date("2026-01-11")), Cascade: true},
	); err == nil {
		t.Fatal("unauthorized cascade accepted")
	}
	assertDates(2, "2026-01-10", "2026-01-12")
	// Out-of-range movement must fail without changing any task.
	if _, err = tasks.UpdateTask(
		ctx,
		1,
		taskdto.UpdateTaskRequest{EndDate: new(date.Date("2026-01-31")), Cascade: true},
	); err == nil {
		t.Fatal("impossible cascade accepted")
	}
	assertDates(1, "2026-01-01", "2026-01-10")
	assertDates(2, "2026-01-10", "2026-01-12")
	assertDates(3, "2026-01-12", "2026-01-13")
	// Legacy callers cannot save a schedule violating an outgoing constraint.
	if _, err = tasks.UpdateTask(ctx, 1, taskdto.UpdateTaskRequest{EndDate: new(date.Date("2026-01-11"))}); err == nil {
		t.Fatal("legacy invalid shift accepted")
	}
	assertDates(1, "2026-01-01", "2026-01-10")
	verifyResourceMove(t, pool, logger)
	verifyPlanningPatchAfterShift(t, pool, logger, tasks)
}

func verifyResourceMove(t *testing.T, pool *pgxpool.Pool, logger *slog.Logger) {
	t.Helper()
	_, err := pool.Exec(
		t.Context(),
		`INSERT INTO users(id,username,first_name,last_name,password_hash,preset) VALUES (2,'worker_test','Worker','Test','fixture','worker');
INSERT INTO resources(id,code,title,owner_id) VALUES(1,'first','first',1),(2,'second','second',1),(3,'third','third',1);
INSERT INTO resource_members(resource_id,user_id) VALUES(1,2);`,
	)
	if err != nil {
		t.Fatal(err)
	}
	svc := resource.NewService(logger, tracing.New(nil), resrepo.NewResourceRepository(logger, pool))
	actor := access.UserContext{ID: 1, Admin: true}
	if err = svc.TransferMember(t.Context(), 2, 1, 2, actor); err != nil {
		t.Fatal(err)
	}
	if err = svc.TransferMember(t.Context(), 2, 1, 2, actor); err != nil {
		t.Fatal("retry failed", err)
	}
	if err = svc.TransferMember(t.Context(), 3, 1, 2, actor); err == nil {
		t.Fatal("stale source accepted")
	}
	if err = svc.TransferMember(t.Context(), 3, 2, 2, access.UserContext{ID: 99}); err == nil {
		t.Fatal("unauthorized transfer accepted")
	}
	if err = svc.AddMember(t.Context(), 3, 2, actor.ID, actor.Admin); err == nil {
		t.Fatal("duplicate cross-resource attach accepted")
	}
	var current int64
	if err = pool.QueryRow(t.Context(), "SELECT resource_id FROM resource_members WHERE user_id=2").
		Scan(&current); err != nil ||
		current != 2 {
		t.Fatalf("member moved to %d: %v", current, err)
	}
}

func verifyPlanningPatchAfterShift(t *testing.T, pool *pgxpool.Pool, logger *slog.Logger, tasks *task.Service) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	// Hold the writer lock and change dates, but do not expose the new dates to
	// unlocked reads. The metadata-only requests must wait before they read.
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(718226341);
UPDATE projects SET end_date='2026-02-01' WHERE id=1;
UPDATE processes SET end_date='2026-02-01' WHERE id=1;
UPDATE tasks SET start_date='2026-01-13', end_date='2026-01-14' WHERE id=3;`)
	if err != nil {
		t.Fatal(err)
	}
	projects := project.NewService(logger, tracing.New(nil), projectrepo.NewProjectRepository(logger, pool))
	processes := process.NewService(logger, tracing.New(nil), processrepo.NewProcessRepository(logger, pool))
	results := make(chan error, 3)
	go func() {
		_, updateErr := projects.UpdateProject(ctx, 1, projectdto.UpdateProjectRequest{Code: new("renamed-project")})
		results <- updateErr
	}()
	go func() {
		_, updateErr := processes.UpdateProcess(ctx, 1, processdto.UpdateProcessRequest{Title: new("renamed-process")})
		results <- updateErr
	}()
	go func() {
		_, updateErr := tasks.UpdateTask(ctx, 3, taskdto.UpdateTaskRequest{Title: new("renamed-task")})
		results <- updateErr
	}()
	awaitPlanningLockWaiters(ctx, t, pool)
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		select {
		case err = <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("metadata patches did not finish")
		}
	}
	var unchanged bool
	if err = pool.QueryRow(ctx, `SELECT
(SELECT code='renamed-project' AND end_date='2026-02-01' FROM projects WHERE id=1) AND
(SELECT title='renamed-process' AND end_date='2026-02-01' FROM processes WHERE id=1) AND
(SELECT title='renamed-task' AND start_date='2026-01-13' AND end_date='2026-01-14' FROM tasks WHERE id=3)`).
		Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("a metadata patch overwrote committed dates: %v %v", unchanged, err)
	}
}

func awaitPlanningLockWaiters(ctx context.Context, t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid
WHERE l.locktype='advisory' AND l.objid=718226341 AND NOT l.granted
AND a.application_name=current_setting('application_name')`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count >= 3 {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("metadata patch did not wait for the planning writer lock")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
