package migration

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RehearsalPool opens the existing isolated migration fixture.
func RehearsalPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return testPool(t, true)
}

// RehearseToVersion applies core migrations through the specified version.
func RehearseToVersion(t *testing.T, pool *pgxpool.Pool, version uint) {
	t.Helper()
	runner, err := engine(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(runner.Migrate(version), closeEngine(runner)); err != nil {
		t.Fatal(err)
	}
}
