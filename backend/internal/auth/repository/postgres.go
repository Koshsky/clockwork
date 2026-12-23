//go:generate go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.27.0 generate -f ./sqlc.yaml
package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Koshsky/erp-backend/internal/auth/repository/sqlc"
	"github.com/Koshsky/erp-backend/internal/database"
)

// AuthRepository persists refresh sessions (rotation/revocation, AD-06).
type AuthRepository struct {
	pool *pgxpool.Pool
	db   *sqlc.Queries
}

// NewAuthRepository builds the auth repository.
func NewAuthRepository(pool *pgxpool.Pool) *AuthRepository {
	return &AuthRepository{pool: pool, db: sqlc.New(pool)}
}

// q resolves the query handle: the request-scoped transaction when one is
// active (idempotency middleware), otherwise the shared pool.
func (r *AuthRepository) q(ctx context.Context) *sqlc.Queries {
	if tx, ok := database.TxFrom(ctx); ok {
		return sqlc.New(tx)
	}
	return r.db
}

// WithUserSessions serializes session mutations per account and commits all
// changes together. An existing request transaction keeps ownership of commit.
func (r *AuthRepository) WithUserSessions(ctx context.Context, userID int64, work func(context.Context) error) error {
	tx, owned, err := database.BeginOrJoin(ctx, r.pool)
	if err != nil {
		return err
	}
	if owned {
		defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
		ctx = database.WithTx(ctx, tx)
	}
	if err = r.q(ctx).LockUserSessions(ctx, userID); err != nil {
		return err
	}
	if err = work(ctx); err != nil {
		return err
	}
	if owned {
		return tx.Commit(ctx)
	}
	return nil
}

func (r *AuthRepository) FindSessionByHash(ctx context.Context, tokenHash string) (sqlc.FindSessionByHashRow, error) {
	return r.q(ctx).FindSessionByHash(ctx, tokenHash)
}

// FindSessionByReplacedBy returns a live replacement anywhere in the rotation chain.
func (r *AuthRepository) FindSessionByReplacedBy(
	ctx context.Context,
	id int64,
) (sqlc.FindSessionByReplacedByRow, error) {
	return r.q(ctx).FindSessionByReplacedBy(ctx, id)
}

func (r *AuthRepository) CreateSession(
	ctx context.Context,
	userID int64,
	tokenHash string,
	expiresAt time.Time,
	replacedBy pgtype.Int8,
) (sqlc.CreateSessionRow, error) {
	return r.q(ctx).CreateSession(ctx, sqlc.CreateSessionParams{
		UserID:     userID,
		TokenHash:  tokenHash,
		ExpiresAt:  expiresAt,
		ReplacedBy: replacedBy, // nil for fresh logins; the rotated-away session id on rotation
	})
}

func (r *AuthRepository) RevokeSession(ctx context.Context, id int64) error {
	return r.q(ctx).RevokeSession(ctx, id)
}

func (r *AuthRepository) RevokeSessionFamily(ctx context.Context, id int64) error {
	return r.q(ctx).RevokeSessionFamily(ctx, id)
}

func (r *AuthRepository) RevokeAllUserSessions(ctx context.Context, userID int64) error {
	return r.WithUserSessions(ctx, userID, func(ctx context.Context) error {
		return r.q(ctx).RevokeAllUserSessions(ctx, userID)
	})
}

func (r *AuthRepository) DeleteExpiredSessions(ctx context.Context, olderThan time.Time) error {
	return r.q(ctx).DeleteExpiredSessions(ctx, olderThan)
}
