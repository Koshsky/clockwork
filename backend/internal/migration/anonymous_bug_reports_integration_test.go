package migration //nolint:testpackage // Rehearse the V16 to V17 upgrade with existing reports.

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Koshsky/erp-backend/internal/bugreport/dto"
	"github.com/Koshsky/erp-backend/internal/bugreport/repository"
	"github.com/Koshsky/erp-backend/internal/bugreport/service"
	apierrors "github.com/Koshsky/erp-backend/pkg/errors"
)

func TestAnonymousBugReportStorage(t *testing.T) {
	t.Parallel()
	pool := testPool(t, true)
	report := dto.CreateRequest{
		ClientReportID: uuid.NewString(),
		Description:    "Cannot sign in",
		Steps:          "Open login",
		Diagnostics:    &dto.Diagnostics{Schema: 1, Platform: "web"},
	}
	oldID := upgradeToAnonymousReports(t, pool, report.ClientReportID)
	svc := service.New(repository.New(pool))
	checkGuestAndExistingReport(t, svc, oldID, false)

	// The same client key is valid independently in both channels.
	guestID := checkConcurrentGuestSubmissions(t, svc, report)
	if guestID == oldID {
		t.Fatal("guest submission matched an authenticated report")
	}
	checkGuestAndExistingReport(t, svc, guestID, true)
	checkAnonymousConstraints(t, pool, guestID)

	// Losing the original author cannot relabel a report as anonymous or claim the guest receipt.
	if _, err := pool.Exec(t.Context(), "DELETE FROM users WHERE id = $1", reportAuthorID); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.Get(t.Context(), oldID)
	if err != nil || detail.Anonymous || detail.AuthorID != nil {
		t.Fatalf(
			"orphaned authenticated report status = anonymous:%v, author:%v, error:%v",
			detail.Anonymous,
			detail.AuthorID,
			err,
		)
	}
	if receipt, created, retryErr := svc.CreateAnonymous(t.Context(), report); retryErr != nil || created ||
		receipt.ID != guestID {
		t.Fatalf("guest replay after author deletion = %+v, %v, %v", receipt, created, retryErr)
	}
	report.Steps += " and retry"
	if _, _, conflictErr := svc.CreateAnonymous(t.Context(), report); conflictErr == nil ||
		apierrors.StatusCode(conflictErr) != http.StatusConflict {
		t.Fatalf("different guest payload with the same key = %v, want conflict", conflictErr)
	}

	items, total, err := svc.List(t.Context(), 5, 0)
	if err != nil || total != 2 || len(items) != 2 || !items[0].Anonymous || items[1].Anonymous {
		t.Fatalf("list after upgrade has %d reports, %v", total, err)
	}
}

func upgradeToAnonymousReports(t *testing.T, pool *pgxpool.Pool, clientID string) int64 {
	t.Helper()
	runner, err := engine(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err = runner.Migrate(16); err != nil {
		t.Fatal(err)
	}
	if err = closeEngine(runner); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(t.Context(), `
INSERT INTO users (id, last_name, first_name, username, password_hash) VALUES ($1,'Test','Author','reporter','unused')
`, reportAuthorID); err != nil {
		t.Fatal(err)
	}
	var id int64
	err = pool.QueryRow(t.Context(), `
INSERT INTO bug_reports (author_id,client_report_id,content_hash,description,steps,diagnostics)
VALUES ($1,$2::uuid,decode(repeat('00',32),'hex'),'Old report','Old steps','{"schema":1,"platform":"web","events":[]}')
RETURNING id
`, reportAuthorID, clientID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	if err = Run(t.Context(), pool, testLogger()); err != nil {
		t.Fatal(err)
	}
	state, err := Status(t.Context(), pool)
	if err != nil || state.Version != 17 || state.Dirty {
		t.Fatalf("guest report upgrade: %+v, %v", state, err)
	}
	return id
}

func checkConcurrentGuestSubmissions(t *testing.T, svc *service.Service, report dto.CreateRequest) int64 {
	t.Helper()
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
			receipt, created, err := svc.CreateAnonymous(ctx, report)
			out <- result{id: receipt.ID, created: created, err: err}
		})
	}
	wg.Wait()
	close(out)
	var id int64
	var creates int
	for got := range out {
		if got.err != nil || got.id < 1 || (id != 0 && got.id != id) {
			t.Fatalf("guest submission result %+v, expected receipt ID %d", got, id)
		}
		id = got.id
		if got.created {
			creates++
		}
	}
	if creates != 1 {
		t.Fatalf("created %d guest reports, want 1", creates)
	}
	return id
}

func checkGuestAndExistingReport(t *testing.T, svc *service.Service, id int64, anonymous bool) {
	t.Helper()
	report, err := svc.Get(t.Context(), id)
	if err != nil || report.Anonymous != anonymous || (report.AuthorID == nil) != anonymous {
		t.Fatalf(
			"report %d: anonymous=%v (want %v), author=%v, error=%v",
			id,
			report.Anonymous,
			anonymous,
			report.AuthorID,
			err,
		)
	}
}

func checkAnonymousConstraints(t *testing.T, pool *pgxpool.Pool, guestID int64) {
	t.Helper()
	_, err := pool.Exec(t.Context(), "UPDATE bug_reports SET author_id = $1 WHERE id = $2", reportAuthorID, guestID)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23514" {
		t.Fatalf("anonymous author assignment: %v, want check violation", err)
	}
	_, err = pool.Exec(t.Context(), `
INSERT INTO bug_reports (anonymous, client_report_id, content_hash, description, steps, diagnostics)
SELECT TRUE, client_report_id, content_hash, description, steps, diagnostics FROM bug_reports WHERE id = $1
`, guestID)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23505" {
		t.Fatalf("anonymous client ID duplicate: %v, want unique violation", err)
	}
}
