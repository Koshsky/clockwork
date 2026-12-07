package repository

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Koshsky/erp-backend/internal/bugreport/domain"
	"github.com/Koshsky/erp-backend/internal/bugreport/repository/sqlc"
	"github.com/Koshsky/erp-backend/internal/database"
	"github.com/Koshsky/erp-backend/internal/diagnostics"
	domainerrors "github.com/Koshsky/erp-backend/pkg/errors"
)

const (
	quotaWindow = 10 * time.Minute
	quotaCount  = 5
)

type Repository struct {
	pool *pgxpool.Pool
	db   *sqlc.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, db: sqlc.New(pool)}
}

func (r *Repository) Store(ctx context.Context, report domain.Submission) (int64, bool, error) {
	// The receipt lookup after the advisory lock must see the previous writer's commit.
	tx, owned, err := database.BeginOrJoinTx(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return 0, false, storageError("begin submission", err)
	}
	if !owned {
		return storeReport(ctx, r.db.WithTx(tx), report)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	id, created, err := storeReport(ctx, r.db.WithTx(tx), report)
	if err != nil {
		return 0, false, err
	}
	if commitErr := tx.Commit(ctx); commitErr != nil {
		return 0, false, storageError("commit submission", commitErr)
	}
	return id, created, nil
}

func storeReport(ctx context.Context, q *sqlc.Queries, report domain.Submission) (int64, bool, error) {
	if report.Anonymous {
		return storeAnonymousReport(ctx, q, report)
	}
	// All submissions by this account are serialized across backend instances.
	// An existing receipt is checked before the quota, so safe retries still work at the limit.
	if err := q.LockBugReportAuthor(ctx, report.AuthorID); err != nil {
		return 0, false, storageError("lock submission", err)
	}
	receipt, err := q.FindBugReportReceipt(ctx, sqlc.FindBugReportReceiptParams{
		ActorID:        report.AuthorID,
		ClientReportID: report.ClientReportID,
	})
	switch {
	case err == nil:
		return matchReceipt(receipt.ID, receipt.ContentHash, report.Hash[:])
	case !errors.Is(err, pgx.ErrNoRows):
		return 0, false, storageError("find receipt", err)
	}
	recent, err := q.CountRecentBugReports(ctx, sqlc.CountRecentBugReportsParams{
		ActorID:      report.AuthorID,
		QuotaSeconds: int32(quotaWindow / time.Second),
	})
	if err != nil {
		return 0, false, storageError("check quota", err)
	}
	if recent >= quotaCount {
		return 0, false, &domainerrors.DomainError{
			Code:    domainerrors.CodeTooManyRequests,
			Message: "bug report submission limit reached",
			Status:  http.StatusTooManyRequests,
		}
	}
	id, err := q.InsertBugReport(ctx, sqlc.InsertBugReportParams{
		ActorID:        report.AuthorID,
		ClientReportID: report.ClientReportID,
		ContentHash:    report.Hash[:],
		Description:    report.Description,
		Steps:          report.Steps,
		Diagnostics:    report.Diagnostics,
	})
	if err != nil {
		return 0, false, storageError("insert report", err)
	}
	return id, true, nil
}

func storeAnonymousReport(ctx context.Context, q *sqlc.Queries, report domain.Submission) (int64, bool, error) {
	if err := q.LockAnonymousBugReport(ctx, report.ClientReportID); err != nil {
		return 0, false, storageError("lock anonymous submission", err)
	}
	receipt, err := q.FindAnonymousBugReportReceipt(ctx, report.ClientReportID)
	switch {
	case err == nil:
		return matchReceipt(receipt.ID, receipt.ContentHash, report.Hash[:])
	case !errors.Is(err, pgx.ErrNoRows):
		return 0, false, storageError("find anonymous receipt", err)
	}
	id, err := q.InsertAnonymousBugReport(ctx, sqlc.InsertAnonymousBugReportParams{
		ClientReportID: report.ClientReportID,
		ContentHash:    report.Hash[:],
		Description:    report.Description,
		Steps:          report.Steps,
		Diagnostics:    report.Diagnostics,
	})
	if err != nil {
		return 0, false, storageError("insert anonymous report", err)
	}
	return id, true, nil
}

func matchReceipt(id int64, storedHash, requestHash []byte) (int64, bool, error) {
	if !bytes.Equal(storedHash, requestHash) {
		return 0, false, domainerrors.Conflict("bug report submission ID has already been used")
	}
	return id, false, nil
}

func (r *Repository) List(ctx context.Context, limit, offset int) ([]sqlc.ListBugReportsRow, int64, error) {
	// The rows and count reflect the same snapshot even during retention or submission.
	tx, owned, err := database.BeginOrJoinTx(ctx, r.pool, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return nil, 0, storageError("begin list", err)
	}
	if owned {
		defer func() { _ = tx.Rollback(ctx) }()
	}
	q := r.db.WithTx(tx)
	rows, err := q.ListBugReports(ctx, sqlc.ListBugReportsParams{
		PageLimit:  int64(limit),
		PageOffset: int64(offset),
	})
	if err != nil {
		return nil, 0, storageError("list reports", err)
	}
	total, err := q.CountBugReports(ctx)
	if err != nil {
		return nil, 0, storageError("count reports", err)
	}
	return rows, total, nil
}

func (r *Repository) Get(ctx context.Context, id int64) (sqlc.GetBugReportRow, error) {
	row, err := r.q(ctx).GetBugReport(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetBugReportRow{}, domainerrors.NotFound("bug report not found")
	}
	if err != nil {
		return sqlc.GetBugReportRow{}, storageError("get report", err)
	}
	return row, nil
}

func (r *Repository) DeleteExpired(ctx context.Context, before time.Time, batchSize int32) (int64, error) {
	n, err := r.q(ctx).DeleteExpiredBugReports(ctx, sqlc.DeleteExpiredBugReportsParams{
		CreatedBefore: before,
		BatchSize:     batchSize,
	})
	if err != nil {
		return 0, storageError("delete expired reports", err)
	}
	return n, nil
}

func (r *Repository) q(ctx context.Context) *sqlc.Queries {
	if tx, ok := database.TxFrom(ctx); ok {
		return r.db.WithTx(tx)
	}
	return r.db
}

func storageError(operation string, err error) error {
	return diagnostics.DatabaseFailure("bug report storage: "+operation, err)
}
