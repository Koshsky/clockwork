package service

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Koshsky/erp-backend/internal/bugreport/dto"
	domainerrors "github.com/Koshsky/erp-backend/pkg/errors"
)

const (
	maxDescriptionLength = 2000
	maxStepsLength       = 4000
	maxEvents            = 50
	maxMemoryMiB         = 1 << 30
	maxViewport          = 65535
	maxTimestamp         = 8640000000000000
	maxEventCount        = 1_000_000
	minHTTPStatus        = 100
	maxHTTPStatus        = 599
)

var (
	diagnosticToken   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	diagnosticVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]{0,63}$`)
	requestID         = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

func normalize(report *dto.CreateRequest) (uuid.UUID, error) {
	id, err := uuid.Parse(report.ClientReportID)
	if err != nil || id == uuid.Nil || len(report.ClientReportID) != len(id.String()) {
		return uuid.Nil, domainerrors.BadRequest("invalid bug report submission ID")
	}
	report.Description = strings.TrimSpace(report.Description)
	report.Steps = strings.TrimSpace(report.Steps)
	if !validText(report.Description, maxDescriptionLength) {
		return uuid.Nil, domainerrors.BadRequest("invalid bug report description")
	}
	if !validText(report.Steps, maxStepsLength) {
		return uuid.Nil, domainerrors.BadRequest("invalid bug report steps")
	}
	if !validDiagnostics(report.Diagnostics) {
		return uuid.Nil, domainerrors.BadRequest("invalid bug report diagnostics")
	}
	if report.Diagnostics.Events == nil {
		snapshot := *report.Diagnostics
		snapshot.Events = []dto.Event{}
		report.Diagnostics = &snapshot
	}
	return id, nil
}

func validText(text string, maxLength int) bool {
	return text != "" && utf8.ValidString(text) && !strings.ContainsRune(text, 0) &&
		utf8.RuneCountInString(text) <= maxLength
}

func validDiagnostics(snapshot *dto.Diagnostics) bool {
	if snapshot == nil || snapshot.Schema != 1 || (snapshot.Platform != "web" && snapshot.Platform != "desktop") ||
		len(snapshot.Events) > maxEvents {
		return false
	}
	for _, value := range []string{snapshot.FrontendVersion, snapshot.BackendVersion, snapshot.RuntimeVersion} {
		if !optionalToken(value, diagnosticVersion) {
			return false
		}
	}
	for _, value := range []string{snapshot.OS, snapshot.Browser, snapshot.Architecture} {
		if !optionalToken(value, diagnosticToken) {
			return false
		}
	}
	if !inRange(snapshot.MemoryMiB, 1, maxMemoryMiB) || !inRange(snapshot.ViewportWidth, 1, maxViewport) ||
		!inRange(snapshot.ViewportHeight, 1, maxViewport) {
		return false
	}
	for _, event := range snapshot.Events {
		if !validEvent(event) {
			return false
		}
	}
	return true
}

func validEvent(event dto.Event) bool {
	return event.At > 0 && event.At <= maxTimestamp &&
		(event.Kind == "error" || event.Kind == eventNavigation || event.Kind == "action") &&
		diagnosticToken.MatchString(event.Code) && optionalToken(event.Route, diagnosticToken) &&
		optionalToken(event.RequestID, requestID) && inRange(event.Status, minHTTPStatus, maxHTTPStatus) &&
		inRange(event.Count, 1, maxEventCount)
}

func optionalToken(value string, pattern *regexp.Regexp) bool {
	return value == "" || pattern.MatchString(value)
}

func inRange(value *int, minValue, maxValue int) bool {
	return value == nil || (*value >= minValue && *value <= maxValue)
}
