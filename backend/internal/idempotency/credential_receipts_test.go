package idempotency_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	idem "github.com/Koshsky/erp-backend/internal/idempotency"
	"github.com/Koshsky/erp-backend/internal/idempotency/repository"
)

func TestCredentialReceipts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, method, route, path, original, safe string
	}{
		{
			"create", http.MethodPost, "/api/v1/user", "/api/v1/user",
			`{"data":{"user":{"id":9007199254740993,"password_hash":"fixture"},"password":"fixture"},"error":{}}`,
			`{"data":{"user":{"id":9007199254740993}},"error":{}}`,
		},
		{
			"reset", http.MethodPost, "/api/v1/user/:id/reset-password", "/api/v1/user/42/reset-password",
			`{"data":{"password":"fixture"},"error":{}}`,
			`{"data":{},"error":{}}`,
		},
		{
			"list", http.MethodGet, "/api/v1/user/accounts", "/api/v1/user/accounts",
			`{"data":{"items":[{"id":42,"password_hash":"fixture","nested":[{"password":"fixture","keep":true}]}],"total":1},"error":{}}`,
			`{"data":{"items":[{"id":42,"nested":[{"keep":true}]}],"total":1},"error":{}}`,
		},
		{
			"employee list", http.MethodGet, "/api/v1/user", "/api/v1/user",
			`{"data":{"items":[{"id":42,"password_hash":"fixture"}],"total":1},"error":{}}`,
			`{"data":{"items":[{"id":42}],"total":1},"error":{}}`,
		},
		{
			"no generated password", http.MethodPost, "/api/v1/user", "/api/v1/user",
			`{"data":{"user":{"id":42}},"error":{}}`,
			`{"data":{"user":{"id":42}},"error":{}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := newFakeRepo()
			router := gin.New()
			router.Use(setUser(), idem.New(repo, nil, nil).Handler())
			calls := 0
			router.Handle(tc.method, tc.route, func(c *gin.Context) {
				calls++
				c.Data(http.StatusOK, "application/json", []byte(tc.original))
			})
			request := func(key string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(tc.method, tc.path, nil)
				req.Header.Set(headerKey, key)
				result := httptest.NewRecorder()
				router.ServeHTTP(result, req)
				return result
			}
			first := request("new")
			if first.Code != http.StatusOK || first.Body.String() != tc.original {
				t.Fatal("initial response changed")
			}
			saved := repo.complete[scope("new", 7, tc.method, tc.path)]
			if string(saved.Body) != tc.safe {
				t.Fatal("stored acknowledgement differs from safe response")
			}
			second := request("new")
			if second.Code != http.StatusOK || second.Body.String() != tc.safe ||
				second.Header().Get("Idempotency-Replayed") != "true" || calls != 1 {
				t.Fatal("retry did not return safe acknowledgement exactly once")
			}
			repo.complete[scope("historical", 7, tc.method, tc.path)] = repository.StoredResult{
				Status: http.StatusOK,
				Body:   json.RawMessage(tc.original),
			}
			historical := request("historical")
			if historical.Code != http.StatusOK || historical.Body.String() != tc.safe || calls != 1 {
				t.Fatal("historical replay exposed credentials or executed the handler")
			}
		})
	}
}

func TestCredentialRoutesRejectDurableOperation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ method, route, path string }{
		{http.MethodPost, "/api/v1/user", "/api/v1/user"},
		{http.MethodPost, "/api/v1/user/:id/reset-password", "/api/v1/user/42/reset-password"},
		{http.MethodGet, "/api/v1/user", "/api/v1/user"},
		{http.MethodGet, "/api/v1/user/accounts", "/api/v1/user/accounts"},
	} {
		t.Run(tc.method+" "+tc.route, func(t *testing.T) {
			t.Parallel()
			repo := newFakeRepo()
			router := gin.New()
			router.Use(setUser(), idem.New(repo, nil, nil).Handler())
			router.Handle(tc.method, tc.route, func(c *gin.Context) {
				t.Error("credential handler executed for a durable operation")
				c.Status(http.StatusOK)
			})
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Operation-Id", "credential-operation")
			req.Header.Set(headerKey, "credential-operation")
			result := httptest.NewRecorder()
			router.ServeHTTP(result, req)
			if result.Code != http.StatusBadRequest || repo.claims != 0 {
				t.Fatalf("credential operation was not rejected before claiming: %d", result.Code)
			}
		})
	}
}
