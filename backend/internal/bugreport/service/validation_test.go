package service //nolint:testpackage // Check diagnostic validation and canonicalization directly.

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Koshsky/erp-backend/internal/bugreport/dto"
)

func newValidReport() dto.CreateRequest {
	return dto.CreateRequest{
		ClientReportID: uuid.NewString(),
		Description:    "Ошибка при открытии Диаграммы",
		Steps:          "1. Открыть Диаграмму\n2. Нажать на задачу",
		Diagnostics:    &dto.Diagnostics{Schema: 1, Platform: "web"},
	}
}

func TestNormalizeReport(t *testing.T) {
	t.Parallel()
	report := newValidReport()
	report.ClientReportID = strings.ToUpper(report.ClientReportID)
	report.Description = "  " + report.Description + "\n"
	report.Steps += "\r\n"
	if _, err := normalize(&report); err != nil {
		t.Fatal(err)
	}
	if report.Description != strings.TrimSpace(report.Description) || report.Steps != strings.TrimSpace(report.Steps) {
		t.Fatal("surrounding spaces survived normalization")
	}
	if report.Diagnostics.Events == nil {
		t.Fatal("missing events should normalize to an empty array")
	}
}

func TestInvalidReport(t *testing.T) {
	t.Parallel()
	for name, modify := range map[string]func(*dto.CreateRequest){
		"nil UUID":    func(r *dto.CreateRequest) { r.ClientReportID = uuid.Nil.String() },
		"blank steps": func(r *dto.CreateRequest) { r.Steps = " \n" },
		"NUL in text": func(r *dto.CreateRequest) { r.Description += "\x00" },
		"oversize":    func(r *dto.CreateRequest) { r.Description = strings.Repeat("ё", maxDescriptionLength+1) },
		"no snapshot": func(r *dto.CreateRequest) { r.Diagnostics = nil },
		"bad schema":  func(r *dto.CreateRequest) { r.Diagnostics.Schema++ },
		"bad version": func(r *dto.CreateRequest) { r.Diagnostics.FrontendVersion = "1.0/secret" },
		"too many events": func(r *dto.CreateRequest) {
			r.Diagnostics.Events = make([]dto.Event, maxEvents+1)
		},
		"URL route": func(r *dto.CreateRequest) {
			r.Diagnostics.Events = []dto.Event{{At: 1, Kind: "navigation", Code: "visit", Route: "/private"}}
		},
		"bad request ID": func(r *dto.CreateRequest) {
			r.Diagnostics.Events = []dto.Event{{At: 1, Kind: "error", Code: "INTERNAL_ERROR", RequestID: "token"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			report := newValidReport()
			modify(&report)
			if _, err := normalize(&report); err == nil {
				t.Fatal("accepted invalid report")
			}
		})
	}
}

func TestProjectDiagnostics(t *testing.T) {
	t.Parallel()
	snapshot := dto.Diagnostics{
		Schema: 1, Platform: "desktop",
		Events: []dto.Event{
			{At: 1, Kind: "navigation", Code: "opened", Route: "planner"},
			{At: 2, Kind: "navigation", Code: "opened", Route: "private-page"},
			{At: 3, Kind: "error", Code: "INTERNAL_ERROR", Route: "private-page"},
			{At: 4, Kind: "error", Code: "unknown-diagnostic"},
			{At: 5, Kind: "action", Code: "runtime-start.ready"},
			{At: 6, Kind: "action", Code: "runtime-start.unknown-diagnostic"},
		},
	}
	projected := projectDiagnostics(snapshot)
	if len(projected.Events) != 3 {
		t.Fatalf("stored events = %+v, want three allowed events", projected.Events)
	}
	first, second, third := projected.Events[0], projected.Events[1], projected.Events[2]
	if first.Route != "planner" || second.Code != "INTERNAL_ERROR" || second.Route != "" ||
		third.Code != "runtime-start.ready" {
		t.Fatalf("stored projection = %+v", projected.Events)
	}
	if snapshot.Events[2].Route != "private-page" {
		t.Fatal("storage projection modified the fingerprint input")
	}
}
