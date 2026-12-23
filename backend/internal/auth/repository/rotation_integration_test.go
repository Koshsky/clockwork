package repository_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Koshsky/erp-backend/internal/auth/repository"
	"github.com/Koshsky/erp-backend/internal/migration"
)

func TestSessionRotationTransactionAndRevocation(t *testing.T) {
	t.Parallel()
	repo := rotationFixture(t)
	const userID = 142
	ctx := t.Context()
	expires := time.Now().Add(time.Hour)
	old, err := repo.CreateSession(ctx, userID, "fixture-old", expires, pgtype.Int8{})
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("fixture insertion failure")
	err = repo.WithUserSessions(ctx, userID, func(ctx context.Context) error {
		if revokeErr := repo.RevokeSession(ctx, old.ID); revokeErr != nil {
			return revokeErr
		}
		_, insertErr := repo.CreateSession(ctx, userID, "fixture-old", expires, pgtype.Int8{Int64: old.ID, Valid: true})
		if insertErr == nil {
			return failure
		}
		return insertErr
	})
	if err == nil || errors.Is(err, failure) {
		t.Fatal("fixture did not exercise failed insertion", err)
	}
	active, err := repo.FindSessionByHash(ctx, "fixture-old")
	if err != nil || active.RevokedAt.Valid {
		t.Fatal("failed insertion did not roll back revoke", err)
	}
	verifyConcurrentRevocation(t, repo, old.ID, expires)
	verifyLiveReplacementBranch(t, repo, expires)
}

func verifyConcurrentRevocation(t *testing.T, repo *repository.AuthRepository, oldID int64, expires time.Time) {
	t.Helper()
	const userID = 142
	rotated := make(chan struct{})
	release := make(chan struct{})
	rotationDone := make(chan error, 1)
	revokeDone := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go func() {
		rotationDone <- repo.WithUserSessions(ctx, userID, func(ctx context.Context) error {
			if err := repo.RevokeSession(ctx, oldID); err != nil {
				return err
			}
			if _, err := repo.CreateSession(ctx, userID, "fixture-new", expires, pgtype.Int8{Int64: oldID, Valid: true}); err != nil {
				return err
			}
			close(rotated)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	select {
	case <-rotated:
	case err := <-rotationDone:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go func() { revokeDone <- repo.RevokeAllUserSessions(ctx, userID) }()
	select {
	case err := <-revokeDone:
		close(release)
		t.Fatalf("revocation escaped transaction lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-rotationDone; err != nil {
		t.Fatal(err)
	}
	if err := <-revokeDone; err != nil {
		t.Fatal(err)
	}
	replacement, err := repo.FindSessionByHash(ctx, "fixture-new")
	if err != nil || !replacement.RevokedAt.Valid {
		t.Fatal("concurrent revocation missed new session", err)
	}
}

func verifyLiveReplacementBranch(t *testing.T, repo *repository.AuthRepository, expires time.Time) {
	t.Helper()
	const userID = 142
	ctx := t.Context()
	root, err := repo.CreateSession(ctx, userID, "branch-root", expires, pgtype.Int8{})
	if err != nil {
		t.Fatal(err)
	}
	parent := pgtype.Int8{Int64: root.ID, Valid: true}
	if _, err = repo.CreateSession(ctx, userID, "branch-expired", time.Now().Add(-time.Hour), parent); err != nil {
		t.Fatal(err)
	}
	sibling, err := repo.CreateSession(ctx, userID, "branch-sibling", expires, parent)
	if err != nil {
		t.Fatal(err)
	}
	live, err := repo.CreateSession(ctx, userID, "branch-live", expires, parent)
	if err != nil {
		t.Fatal(err)
	}
	found, err := repo.FindSessionByReplacedBy(ctx, root.ID)
	if err != nil || found.ID != sibling.ID {
		t.Fatal("expired branch hid live descendant", err)
	}
	if err = repo.WithUserSessions(ctx, userID, func(ctx context.Context) error {
		return repo.RevokeSessionFamily(ctx, live.ID)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.FindSessionByReplacedBy(ctx, root.ID); err == nil {
		t.Fatal("logout left a live descendant")
	}
}

func rotationFixture(t *testing.T) *repository.AuthRepository {
	t.Helper()
	dsn := os.Getenv("MIGRATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("explicit isolated PostgreSQL fixture required")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(config.ConnConfig.Database, "erp_migrator_") {
		t.Fatal("rotation test requires disposable migration fixture")
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Run(t.Context(), pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(
		t.Context(),
		`INSERT INTO users(id,last_name,first_name,username,password_hash) VALUES(142,'Example','Auth','erp138-fixture','fixture-only')`,
	); err != nil {
		t.Fatal(err)
	}
	return repository.NewAuthRepository(pool)
}
