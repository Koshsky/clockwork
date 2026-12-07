package delivery //nolint:testpackage // Exercise the HTTP parser without a database.

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Koshsky/erp-backend/internal/bugreport/dto"
	domainerrors "github.com/Koshsky/erp-backend/pkg/errors"
)

func TestDecodeReport(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{name: "invalid UTF-8", body: `{"steps":"` + "\xff" + `"}`, want: http.StatusBadRequest},
		{name: "unknown author", body: `{"author_id":1}`, want: http.StatusBadRequest},
		{name: "raw log", body: `{"diagnostics":{"logs":"sensitive"}}`, want: http.StatusBadRequest},
		{name: "event message", body: `{"diagnostics":{"events":[{"message":"sensitive"}]}}`, want: http.StatusBadRequest},
		{name: "trailing JSON", body: `{} {}`, want: http.StatusBadRequest},
		{name: "max body", body: `{}` + strings.Repeat(" ", maxBodyBytes-2)},
		{name: "too large", body: `{}` + strings.Repeat(" ", maxBodyBytes-1), want: http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			_, err := decodeReport(c)
			if tc.want == 0 && err == nil {
				return
			}
			if err == nil || tc.want == 0 || domainerrors.StatusCode(err) != tc.want {
				t.Fatalf("decode = %v, want status %d", err, tc.want)
			}
		})
	}
}

func TestDecodeReportPreservesAllowedFields(t *testing.T) {
	t.Parallel()
	const reportID = "c9c310d0-a6c1-4abc-8ae4-fefeba9cded2"
	const body = `{"client_report_id":"` + reportID + `","description":"Broken view","steps":"Open login",
"diagnostics":{"schema":1,"platform":"web","events":[{"at":1,"kind":"navigation","code":"opened","route":"login"}]}}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	got, err := decodeReport(c)
	if err != nil {
		t.Fatal(err)
	}
	want := dto.CreateRequest{
		ClientReportID: reportID, Description: "Broken view", Steps: "Open login",
		Diagnostics: &dto.Diagnostics{Schema: 1, Platform: "web", Events: []dto.Event{
			{At: 1, Kind: "navigation", Code: "opened", Route: "login"},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded report = %#v, want %#v", got, want)
	}
}
