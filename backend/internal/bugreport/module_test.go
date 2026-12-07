package bugreport_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Koshsky/erp-backend/internal/bugreport"
	"github.com/Koshsky/erp-backend/internal/bugreport/delivery"
	"github.com/Koshsky/erp-backend/internal/bugreport/domain"
	"github.com/Koshsky/erp-backend/internal/bugreport/repository/sqlc"
	"github.com/Koshsky/erp-backend/internal/bugreport/service"
	"github.com/Koshsky/erp-backend/internal/config"
	"github.com/Koshsky/erp-backend/internal/middleware/ratelimit"
)

type guestRepo struct {
	submissions []domain.Submission
}

func (r *guestRepo) Store(_ context.Context, report domain.Submission) (int64, bool, error) {
	r.submissions = append(r.submissions, report)
	return int64(len(r.submissions)), true, nil
}

func (*guestRepo) Get(context.Context, int64) (sqlc.GetBugReportRow, error) {
	return sqlc.GetBugReportRow{}, nil
}

func (*guestRepo) List(context.Context, int, int) ([]sqlc.ListBugReportsRow, int64, error) {
	return nil, 0, nil
}

func TestAnonymousRouteOriginAndTrustedIPLimit(t *testing.T) {
	t.Parallel()
	repo := &guestRepo{}
	logger := slog.New(slog.DiscardHandler)
	handler := delivery.NewHandler(logger, service.New(repo), nil)
	mod := bugreport.ProvideModule(
		handler, ratelimit.ProvideProvider(nil, config.RedisConfig{}, logger),
		config.JWTConfig{SecretKey: "test fixture signing key"},
	)
	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		t.Fatal(err)
	}
	mod.RegisterPublicRoutes(router.Group("/api/v1"))

	crossOrigin := guestRequest("192.0.2.1:5000")
	crossOrigin.Header.Set("Origin", "https://cross-origin.example")
	crossOrigin.Header.Set("Sec-Fetch-Site", "cross-site")
	checkGuestStatus(t, router, crossOrigin, http.StatusForbidden)

	for attempt := range 6 {
		req := guestRequest("192.0.2.1:5000")
		req.Header.Set("X-Forwarded-For", "192.0.2."+strconv.Itoa(10+attempt))
		req.Header.Set("Authorization", "Bearer ignored-fixture")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		want := http.StatusCreated
		if attempt == 5 {
			want = http.StatusTooManyRequests
		}
		checkGuestStatus(t, router, req, want)
	}

	checkGuestStatus(t, router, guestRequest("192.0.2.2:5000"), http.StatusCreated)
	if len(repo.submissions) != 6 {
		t.Fatalf("stored requests = %d, want 6", len(repo.submissions))
	}
	for _, report := range repo.submissions {
		if !report.Anonymous || report.AuthorID != 0 ||
			!strings.Contains(string(report.Diagnostics), `"route":"login"`) {
			t.Fatalf("invalid guest storage request: anonymous=%v, author=%d", report.Anonymous, report.AuthorID)
		}
	}
}

func guestRequest(remoteAddr string) *http.Request {
	body := `{"client_report_id":"c9c310d0-a6c1-4abc-8ae4-fefeba9cded2","description":"Error","steps":"Open login",
"diagnostics":{"schema":1,"platform":"web","events":[{"at":1,"kind":"navigation","code":"opened","route":"login"}]}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1"+bugreport.AnonymousPath, strings.NewReader(body))
	req.RemoteAddr = remoteAddr
	req.Header.Set("Content-Type", "application/json")
	return req
}

func checkGuestStatus(t *testing.T, router *gin.Engine, req *http.Request, want int) {
	t.Helper()
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != want || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf(
			"guest response status=%d cache=%q, want %d/no-store",
			res.Code,
			res.Header().Get("Cache-Control"),
			want,
		)
	}
}
