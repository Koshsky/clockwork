package repository_test

import (
	"database/sql"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Koshsky/erp-backend/internal/migration"
	"github.com/Koshsky/erp-backend/internal/user/dto"
	"github.com/Koshsky/erp-backend/internal/user/repository"
	"github.com/Koshsky/erp-backend/internal/user/repository/sqlc"
	"github.com/Koshsky/erp-backend/internal/user/service"
)

func TestProfilePatchPreservesConcurrentCredentials(t *testing.T) {
	t.Parallel()
	pool := profileTestPool(t)
	repo := repository.NewUserRepository(slog.New(slog.DiscardHandler), pool)
	stale, err := repo.FindUser(t.Context(), 42)
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.UpdatePassword(t.Context(), 42, "new-fixture-hash"); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.UpdateUser(t.Context(), sqlc.UpdateUserParams{
		UserID: 42, SetPreset: true, Preset: sql.NullString{String: "worker", Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	name := "Updated"
	request := dto.UpdateUserRequest{FirstName: &name}
	mapper := service.NewUserMapper()
	mapper.ApplyUpdateToUser(stale, request)
	updated, err := repo.UpdateUser(t.Context(), mapper.UpdateParams(stale, request))
	if err != nil {
		t.Fatal(err)
	}
	if updated.PasswordHash != "new-fixture-hash" || updated.Preset.String != "worker" ||
		updated.FirstName != name || updated.LastName != "Example" {
		t.Fatal("stale profile overwrote independently changed fields")
	}
	// Clearing a manager explicitly must preserve the newer credentials too.
	updated, err = repo.UpdateUser(t.Context(), sqlc.UpdateUserParams{UserID: 42, SetManagerID: true})
	if err != nil || updated.ManagerID.Valid || updated.PasswordHash != "new-fixture-hash" ||
		updated.Preset.String != "worker" {
		t.Fatal("manager change overwrote another field", err)
	}
}

func profileTestPool(t *testing.T) *pgxpool.Pool {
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
		t.Fatal("profile test requires disposable migration fixture")
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Run(t.Context(), pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(t.Context(), `INSERT INTO users(id,last_name,first_name,username,password_hash,preset) VALUES
 (41,'Manager','Fixture','manager-erp137','fixture-hash','worker'),
 (42,'Example','Initial','user-erp137','old-fixture-hash','admin');
 UPDATE users SET manager_id=41 WHERE id=42;`); err != nil {
		t.Fatal(err)
	}
	return pool
}
