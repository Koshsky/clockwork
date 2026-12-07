package migration_test

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Koshsky/erp-backend/internal/bugreport/dto"
	"github.com/Koshsky/erp-backend/internal/bugreport/repository"
	"github.com/Koshsky/erp-backend/internal/bugreport/service"
	"github.com/Koshsky/erp-backend/internal/database"
	"github.com/Koshsky/erp-backend/internal/diagnostics"
	"github.com/Koshsky/erp-backend/internal/migration"
	domainerrors "github.com/Koshsky/erp-backend/pkg/errors"
)

const reportAuthorID int64 = 915

//nolint:paralleltest // btree_gist is installed once per database, before parallel migrations.
func TestBugReportStorage(t *testing.T) {
	pool := migration.RehearsalPool(t)
	prepareBugReportUpgrade(t, pool)
	repo := repository.New(pool)
	svc := service.New(repo)
	checkAmbientBugReportTransaction(t, pool, repo, svc)
	report, id := checkSimultaneousReports(t, svc)
	checkReportQuota(t, svc, report, id)
	checkReportRetention(t, pool, repo, svc, report, id)
	checkReportWriteFailure(t, pool, svc, report)
}

func checkAmbientBugReportTransaction(
	t *testing.T,
	pool *pgxpool.Pool,
	repo *repository.Repository,
	svc *service.Service,
) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	ctx := database.WithTx(t.Context(), tx)
	report := dto.CreateRequest{
		ClientReportID: uuid.NewString(),
		Description:    "Database transaction rehearsal",
		Steps:          "Open planner",
		Diagnostics:    &dto.Diagnostics{Schema: 1, Platform: "web"},
	}
	receipt, created, err := svc.Create(ctx, reportAuthorID, report)
	if err != nil || !created {
		t.Fatalf("create within transaction = %v, %v", created, err)
	}
	checkReportMissing(t, svc, receipt.ID)
	if detail, getErr := svc.Get(ctx, receipt.ID); getErr != nil || detail.ID != receipt.ID {
		t.Fatalf("report detail within transaction = %+v, %v", detail, getErr)
	}
	if rows, total, listErr := svc.List(ctx, 1, 0); listErr != nil || total != 1 || len(rows) != 1 ||
		rows[0].ID != receipt.ID {
		t.Fatalf("report list within transaction = %v, %d, %v", rows, total, listErr)
	}
	if removed, deleteErr := repo.DeleteExpired(ctx, time.Now().Add(time.Hour), 1); deleteErr != nil || removed != 1 {
		t.Fatalf("delete within transaction = %d, %v", removed, deleteErr)
	}
	if err = tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func prepareBugReportUpgrade(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	migration.RehearseToVersion(t, pool, 15)
	if _, err := pool.Exec(t.Context(), `
INSERT INTO users (id, last_name, first_name, username, password_hash) VALUES
(915, 'Иванов', 'Павел', 'reporter', 'unused'),
(916, 'Петрова', 'Анна', 'second_reporter', 'unused')
`); err != nil {
		t.Fatal(err)
	}
	if err := migration.Run(t.Context(), pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	state, err := migration.Status(t.Context(), pool)
	if err != nil || state.Version != 17 || state.Dirty {
		t.Fatalf("bug reports upgrade: %+v, %v", state, err)
	}
	var kind string
	var permissionMatches bool
	err = pool.QueryRow(t.Context(), `
SELECT kind, params->'permissions' = '["bug_reports/view"]'::jsonb
FROM rbac_route_policies WHERE name = 'bugreport.view' AND active
`).Scan(&kind, &permissionMatches)
	if err != nil || kind != "any_capability" || !permissionMatches {
		t.Fatalf("support route policy = %q, permission match %v, %v", kind, permissionMatches, err)
	}
}

func checkSimultaneousReports(t *testing.T, svc *service.Service) (dto.CreateRequest, int64) {
	t.Helper()
	report := dto.CreateRequest{
		ClientReportID: uuid.NewString(),
		Description:    strings.Repeat("ё", 400),
		Steps:          "Открыть Диаграмму",
		Diagnostics:    &dto.Diagnostics{Schema: 1, Platform: "desktop"},
	}
	type result struct {
		id      int64
		created bool
		err     error
	}
	const callers = 8
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	out := make(chan result, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			receipt, created, err := svc.Create(ctx, reportAuthorID, report)
			out <- result{id: receipt.ID, created: created, err: err}
		})
	}
	wg.Wait()
	close(out)
	var id int64
	var creates int
	for got := range out {
		if got.err != nil || got.id < 1 || (id != 0 && got.id != id) {
			t.Fatalf("submission result %+v, expected receipt ID %d", got, id)
		}
		id = got.id
		if got.created {
			creates++
		}
	}
	if creates != 1 {
		t.Fatalf("created %d reports, want 1", creates)
	}
	return report, id
}

func checkReportQuota(t *testing.T, svc *service.Service, report dto.CreateRequest, id int64) {
	t.Helper()
	for range 4 {
		copyReport := report
		copyReport.ClientReportID = uuid.NewString()
		if _, created, err := svc.Create(t.Context(), reportAuthorID, copyReport); err != nil || !created {
			t.Fatalf("below quota, create = %v, %v", created, err)
		}
	}

	retry := report
	retry.ClientReportID = strings.ToUpper(retry.ClientReportID)
	retry.Description += "\n"
	retry.Diagnostics = &dto.Diagnostics{Schema: 1, Platform: "desktop", Events: []dto.Event{}}
	if receipt, created, err := svc.Create(
		t.Context(),
		reportAuthorID,
		retry,
	); err != nil || created ||
		receipt.ID != id {
		t.Fatalf("retry at quota = %+v, %v, %v", receipt, created, err)
	}

	retry.Steps = "Другие шаги"
	if _, _, err := svc.Create(t.Context(), reportAuthorID, retry); err == nil ||
		domainerrors.StatusCode(err) != http.StatusConflict {
		t.Fatalf("changed report using the same key = %v, expected conflict", err)
	}

	retry.ClientReportID = uuid.NewString()
	if _, _, err := svc.Create(t.Context(), reportAuthorID, retry); err == nil ||
		domainerrors.StatusCode(err) != http.StatusTooManyRequests {
		t.Fatalf("sixth submission = %v, expected quota", err)
	}
	if receipt, created, err := svc.Create(t.Context(), reportAuthorID+1, report); err != nil || !created ||
		receipt.ID == id {
		t.Fatalf("same key from a different account = %+v, %v, %v", receipt, created, err)
	}
}

func checkReportRetention(
	t *testing.T,
	pool *pgxpool.Pool,
	repo *repository.Repository,
	svc *service.Service,
	report dto.CreateRequest,
	id int64,
) {
	t.Helper()
	got, getErr := svc.Get(t.Context(), id)
	if getErr != nil || got.AuthorID == nil || *got.AuthorID != reportAuthorID || got.AuthorName != "Иванов Павел" ||
		got.Description != report.Description || got.Diagnostics.Events == nil {
		t.Fatalf("full report = %+v, %v", got, getErr)
	}
	items, total, listErr := svc.List(t.Context(), 1, 5)
	if listErr != nil || total != 6 || len(items) != 1 || items[0].ID != id ||
		items[0].Description != strings.Repeat("ё", 160) {
		t.Fatalf("list page = %+v, %d, %v", items, total, listErr)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM users WHERE id = $1", reportAuthorID); err != nil {
		t.Fatal(err)
	}
	got, getErr = svc.Get(t.Context(), id)
	if getErr != nil || got.AuthorID != nil || got.AuthorName != "" {
		t.Fatalf("deleted reporter's report = %+v, %v", got, getErr)
	}
	if _, err := pool.Exec(
		t.Context(),
		"UPDATE bug_reports SET created_at = NOW() - INTERVAL '31 days' WHERE id = $1",
		id,
	); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.DeleteExpired(t.Context(), time.Now().UTC().AddDate(0, 0, -30), 1); err != nil || n != 1 {
		t.Fatalf("retention delete = %d, %v", n, err)
	}
	checkReportMissing(t, svc, id)
	_, total, listErr = svc.List(t.Context(), 1, 0)
	if listErr != nil || total != 5 {
		t.Fatalf("retained reports = %d, %v", total, listErr)
	}
}

func checkReportMissing(t *testing.T, svc *service.Service, id int64) {
	t.Helper()
	if _, err := svc.Get(t.Context(), id); domainerrors.StatusCode(err) != http.StatusNotFound {
		t.Fatalf("report is visible outside the transaction or after deletion: %v", err)
	}
}

func checkReportWriteFailure(t *testing.T, pool *pgxpool.Pool, svc *service.Service, report dto.CreateRequest) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `
ALTER TABLE bug_reports ADD CONSTRAINT bug_reports_rehearsal_failure CHECK (description <> 'rehearsal')
`); err != nil {
		t.Fatal(err)
	}
	report.ClientReportID = uuid.NewString()
	report.Description = "rehearsal"
	receipt, created, err := svc.Create(t.Context(), reportAuthorID+1, report)
	if err == nil || domainerrors.StatusCode(err) != http.StatusInternalServerError || created || receipt.ID != 0 {
		t.Fatalf("failed database insert returned %+v, %v, %v", receipt, created, err)
	}
	code := diagnostics.ErrorCode(err)
	if code != "DATABASE_SQLSTATE_23514" || strings.Contains(err.Error(), "rehearsal") {
		t.Fatalf("database failure classification or redaction failed: %s, %v", code, err)
	}
	if _, err = pool.Exec(
		t.Context(),
		"ALTER TABLE bug_reports DROP CONSTRAINT bug_reports_rehearsal_failure",
	); err != nil {
		t.Fatal(err)
	}
	receipt, created, err = svc.Create(t.Context(), reportAuthorID+1, report)
	if err != nil || !created || receipt.ID < 1 {
		t.Fatalf("retry after database recovery returned %+v, %v, %v", receipt, created, err)
	}
}
