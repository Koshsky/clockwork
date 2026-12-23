package database

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// requestTxKey is the context key carrying the request-scoped transaction,
// opened by the idempotency middleware for requests with an Idempotency-Key.
type requestTxKey struct{}

type requestTransaction struct {
	tx          pgx.Tx
	afterCommit []func(context.Context)
}

// WithTx returns a context carrying tx. Repository layers resolve their query
// handle from the context (see TxFrom), so every database access of a request
// runs inside the same transaction when one is active.
func WithTx(ctx context.Context, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, requestTxKey{}, &requestTransaction{tx: tx})
}

// TxFrom returns the request-scoped transaction carried by ctx, if any.
func TxFrom(ctx context.Context) (pgx.Tx, bool) {
	request, ok := ctx.Value(requestTxKey{}).(*requestTransaction)
	if !ok || request.tx == nil {
		return nil, false
	}
	return request.tx, true
}

// AfterCommit defers a side effect until the request transaction has committed.
// A false result means the caller has no request transaction and may act now.
// The transaction owner runs the registered callbacks only after a successful commit.
func AfterCommit(ctx context.Context, callback func(context.Context)) bool {
	request, ok := ctx.Value(requestTxKey{}).(*requestTransaction)
	if !ok || request.tx == nil {
		return false
	}
	request.afterCommit = append(request.afterCommit, callback)
	return true
}

// RunAfterCommit is called by the transaction owner after a confirmed commit.
// Callbacks see the committed database through the normal pool, even when the
// original HTTP request has been cancelled.
func RunAfterCommit(ctx context.Context) {
	request, ok := ctx.Value(requestTxKey{}).(*requestTransaction)
	if !ok || request.tx == nil {
		return
	}
	callbacks := request.afterCommit
	request.afterCommit = nil
	committedCtx := WithTx(context.WithoutCancel(ctx), nil)
	for _, callback := range callbacks {
		callback(committedCtx)
	}
}
