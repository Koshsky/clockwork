package database

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	errapi "github.com/Koshsky/erp-backend/pkg/errors"
)

// BeginOrJoin starts a new transaction on pool, or returns the request-scoped
// transaction already carried by ctx (owned=false) so the caller joins it
// instead of opening a nested one. A caller that receives owned=true owns the
// transaction and must Commit/Rollback it; a caller with owned=false must leave
// commit/rollback to the transaction owner (the idempotency middleware).
func BeginOrJoin(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, bool, error) {
	if tx, ok := TxFrom(ctx); ok {
		return tx, false, nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	return tx, true, nil
}

// WithPlanningWrite serializes validation and mutation with the shared V15
// writer lock. A request transaction (legacy or durable replay) is retained.
func WithPlanningWrite(ctx context.Context, pool *pgxpool.Pool, write func(context.Context) error) error {
	tx, owned, err := BeginOrJoin(ctx, pool)
	if err != nil {
		return err
	}
	if owned {
		defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
		ctx = WithTx(ctx, tx)
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(718226341)"); err != nil {
		return err
	}
	if err = write(ctx); err != nil {
		return err
	}
	if !owned {
		return nil
	}
	if err = tx.Commit(ctx); err != nil {
		_, mapped := errapi.ScheduleConstraint(err)
		return mapped
	}
	RunAfterCommit(ctx)
	return nil
}
