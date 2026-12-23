package idempotency_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Koshsky/erp-backend/internal/database"
	idem "github.com/Koshsky/erp-backend/internal/idempotency"
)

func TestLegacyAfterCommit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                     string
		status                   int
		failComplete, failCommit bool
		want                     int
	}{
		{name: "committed", status: http.StatusCreated, want: 1},
		{name: "rejected", status: http.StatusConflict},
		{name: "completion failure", status: http.StatusCreated, failComplete: true},
		{name: "commit failure", status: http.StatusCreated, failCommit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testLegacyAfterCommit(t, tc.status, tc.failComplete, tc.failCommit, tc.want)
		})
	}
}

func testLegacyAfterCommit(t *testing.T, status int, failComplete, failCommit bool, want int) {
	t.Helper()
	repo := newFakeRepo()
	repo.completeErr, repo.commitErr = failComplete, failCommit
	router := gin.New()
	router.Use(setUser(), idem.New(repo, nil, nil).Handler())
	calls := 0
	router.POST("/tasks", func(c *gin.Context) {
		if !database.AfterCommit(c.Request.Context(), func(ctx context.Context) {
			if _, ok := database.TxFrom(ctx); ok || !repo.tx().isCommitted() {
				t.Error("publication occurred before confirmed commit or retained transaction")
			}
			calls++
		}) {
			t.Error("missing transaction")
		}
		if calls != 0 {
			t.Error("callback ran in handler")
		}
		c.JSON(status, gin.H{"data": gin.H{"id": 1}})
	})
	first := doPost(router, "key")
	if calls != want {
		t.Fatalf("publication calls %d, want %d", calls, want)
	}
	if want == 1 {
		if first.Code != status {
			t.Fatalf("status %d", first.Code)
		}
		second := doPost(router, "key")
		if second.Header().Get("Idempotency-Replayed") != "true" || calls != 1 {
			t.Fatal("replay published again")
		}
	}
}
