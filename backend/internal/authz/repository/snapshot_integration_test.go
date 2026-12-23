package repository_test

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Koshsky/erp-backend/internal/authz/repository"
	"github.com/Koshsky/erp-backend/internal/database"
)

func TestReadPolicySnapshotCommittedIsolation(t *testing.T) {
	t.Parallel()
	const selectValue = "SELECT value FROM erp136_snapshot_fixture"
	pool := snapshotTestPool(t)
	repo := repository.NewRuleRepository(slog.New(slog.DiscardHandler), pool)
	mutation, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mutation.Rollback(t.Context()) }()
	if _, err = mutation.Exec(t.Context(), "UPDATE erp136_snapshot_fixture SET value=2"); err != nil {
		t.Fatal(err)
	}
	verifyAmbientSnapshotRejected(database.WithTx(t.Context(), mutation), t, repo)
	err = repo.ReadPolicySnapshot(t.Context(), func(snapshot context.Context) error {
		tx, ok := database.TxFrom(snapshot)
		if !ok || tx == mutation {
			t.Fatal("snapshot reused mutation transaction")
		}
		var first, second int
		if queryErr := tx.QueryRow(snapshot, selectValue).Scan(&first); queryErr != nil {
			return queryErr
		}
		if commitErr := mutation.Commit(t.Context()); commitErr != nil {
			return commitErr
		}
		if queryErr := tx.QueryRow(snapshot, selectValue).Scan(&second); queryErr != nil {
			return queryErr
		}
		if first != 1 || second != 1 {
			t.Fatalf("snapshot read values %d, %d; want 1, 1", first, second)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = repo.ReadPolicySnapshot(t.Context(), func(snapshot context.Context) error {
		tx, _ := database.TxFrom(snapshot)
		var value int
		if queryErr := tx.QueryRow(snapshot, selectValue).Scan(&value); queryErr != nil {
			return queryErr
		}
		if value != 2 {
			t.Fatalf("new snapshot read %d; want 2", value)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func verifyAmbientSnapshotRejected(ctx context.Context, t *testing.T, repo *repository.RuleRepository) {
	t.Helper()
	if err := repo.ReadPolicySnapshot(ctx, func(context.Context) error {
		t.Fatal("snapshot callback ran with an ambient transaction")
		return nil
	}); err == nil {
		t.Fatal("ambient transaction was accepted")
	}
}

func snapshotTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("MIGRATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("explicit isolated PostgreSQL fixture required")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cfg.ConnConfig.Database, "erp_migrator_") {
		t.Fatal("snapshot test requires a disposable migration fixture")
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err = pool.Exec(
		t.Context(),
		"CREATE TABLE erp136_snapshot_fixture(value int); INSERT INTO erp136_snapshot_fixture VALUES(1)",
	); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, dropErr := pool.Exec(context.Background(), "DROP TABLE erp136_snapshot_fixture"); dropErr != nil {
			t.Error(dropErr)
		}
	})
	return pool
}
