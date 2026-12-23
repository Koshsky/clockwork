//nolint:testpackage // Tests the mapper's SQL null and presence semantics.
package service

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Koshsky/erp-backend/internal/user/dto"
	"github.com/Koshsky/erp-backend/internal/user/repository/sqlc"
)

func TestEmploymentDatePatchNullAndOmission(t *testing.T) {
	t.Parallel()
	existing := pgtype.Date{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true}
	row := sqlc.User{ID: 1, HireDate: existing, TerminationDate: existing}
	mapper := NewUserMapper()
	var request dto.UpdateUserRequest
	if err := json.Unmarshal([]byte(`{"hire_date":null}`), &request); err != nil {
		t.Fatal(err)
	}
	mapper.ApplyUpdateToUser(&row, request)
	patch := mapper.UpdateParams(&row, request)
	if !patch.SetHireDate || patch.HireDate.Valid || patch.SetTerminationDate || !patch.TerminationDate.Valid {
		t.Fatalf("unexpected patch: %#v", patch)
	}
	if err := json.Unmarshal([]byte(`{"hire_date":"2026-01-02","termination_date":null}`), &request); err != nil {
		t.Fatal(err)
	}
	mapper.ApplyUpdateToUser(&row, request)
	patch = mapper.UpdateParams(&row, request)
	if !patch.SetHireDate || !patch.HireDate.Valid || !patch.SetTerminationDate || patch.TerminationDate.Valid {
		t.Fatalf("unexpected patch: %#v", patch)
	}
}
