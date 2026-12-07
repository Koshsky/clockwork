package repository

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Koshsky/erp-backend/internal/bugreport/domain"
	"github.com/Koshsky/erp-backend/internal/bugreport/repository/sqlc"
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
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return 0, false, storageError("begin submission")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	id, created, err := storeReport(ctx, r.db.WithTx(tx), report)
	if err != nil {
		return 0, false, err
	}
	if commitErr := tx.Commit(ctx); commitErr != nil {
		return 0, false, storageError("commit submission")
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
		return 0, false, storageError("lock submission")
	}
	receipt, err := q.FindBugReportReceipt(ctx, sqlc.FindBugReportReceiptParams{
		ActorID:        report.AuthorID,
		ClientReportID: report.ClientReportID,
	})
	switch {
	case err == nil:
		return matchReceipt(receipt.ID, receipt.ContentHash, report.Hash[:])
	case !errors.Is(err, pgx.ErrNoRows):
		return 0, false, storageError("find receipt")
	}
	recent, err := q.CountRecentBugReports(ctx, sqlc.CountRecentBugReportsParams{
		ActorID:      report.AuthorID,
		QuotaSeconds: int32(quotaWindow / time.Second),
	})
	if err != nil {
		return 0, false, storageError("check quota")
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
		return 0, false, storageError("insert report")
	}
	return id, true, nil
}

func storeAnonymousReport(ctx context.Context, q *sqlc.Queries, report domain.Submission) (int64, bool, error) {
	if err := q.LockAnonymousBugReport(ctx, report.ClientReportID); err != nil {
		return 0, false, storageError("lock anonymous submission")
	}
	receipt, err := q.FindAnonymousBugReportReceipt(ctx, report.ClientReportID)
	switch {
	case err == nil:
		return matchReceipt(receipt.ID, receipt.ContentHash, report.Hash[:])
	case !errors.Is(err, pgx.ErrNoRows):
		return 0, false, storageError("find anonymous receipt")
	}
	id, err := q.InsertAnonymousBugReport(ctx, sqlc.InsertAnonymousBugReportParams{
		ClientReportID: report.ClientReportID,
		ContentHash:    report.Hash[:],
		Description:    report.Description,
		Steps:          report.Steps,
		Diagnostics:    report.Diagnostics,
	})
	if err != nil {
		return 0, false, storageError("insert anonymous report")
	}
	return id, true, nil
}

func matchReceipt(id int64, storedHash, requestHash []byte) (int64, bool, error) {
	if !bytes.Equal(storedHash, requestHash) {
		return 0, false, domainerrors.Conflict("bug report submission ID has already been used")
	}
	return id, false, nil
}

func (r *Repository) List(ctx context.Context, limit, offset int) ([]domain.Report, int64, error) {
	// The rows and count reflect the same snapshot even during retention or submission.
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, 0, storageError("begin list")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := r.db.WithTx(tx)
	rows, err := q.ListBugReports(ctx, sqlc.ListBugReportsParams{
		PageLimit:  int64(limit),
		PageOffset: int64(offset),
	})
	if err != nil {
		return nil, 0, storageError("list reports")
	}
	total, err := q.CountBugReports(ctx)
	if err != nil {
		return nil, 0, storageError("count reports")
	}
	out := make([]domain.Report, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Report{
			ID:          row.ID,
			AuthorID:    authorID(row.AuthorID),
			Anonymous:   row.Anonymous,
			AuthorName:  row.AuthorName,
			CreatedAt:   row.CreatedAt,
			Description: row.Description,
		})
	}
	return out, total, nil
}

func (r *Repository) Get(ctx context.Context, id int64) (domain.Report, error) {
	row, err := r.db.GetBugReport(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Report{}, domainerrors.NotFound("bug report not found")
	}
	if err != nil {
		return domain.Report{}, storageError("get report")
	}
	return domain.Report{
		ID:          row.ID,
		AuthorID:    authorID(row.AuthorID),
		Anonymous:   row.Anonymous,
		AuthorName:  row.AuthorName,
		CreatedAt:   row.CreatedAt,
		Description: row.Description,
		Steps:       row.Steps,
		Diagnostics: row.Diagnostics,
	}, nil
}

func (r *Repository) DeleteExpired(ctx context.Context, before time.Time, batchSize int32) (int64, error) {
	n, err := r.db.DeleteExpiredBugReports(ctx, sqlc.DeleteExpiredBugReportsParams{
		CreatedBefore: before,
		BatchSize:     batchSize,
	})
	if err != nil {
		return 0, storageError("delete expired reports")
	}
	return n, nil
}

func authorID(author pgtype.Int8) *int64 {
	if author.Valid {
		return &author.Int64
	}
	return nil
}

// PostgreSQL errors may carry entire report values (for example in a failing row).
func storageError(operation string) error {
	return fmt.Errorf("bug report storage: %s", operation)
}
