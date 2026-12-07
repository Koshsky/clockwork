package service

import (
	"slices"
	"strings"

	"github.com/Koshsky/erp-backend/internal/bugreport/dto"
)

const eventNavigation = "navigation"

// The client journals supply these versioned page keys and event codes. An
// older backend can still accept a report that carries newer diagnostic codes.
//
//nolint:gochecknoglobals // Schema 1 allowlists, aligned with the web and desktop journals.
var (
	reportRoutes = []string{
		"planner", "projects", "processes", "resources", "timesheet", "employees", "users", "structure",
		"auto-create", "permissions", "audit", "profile", "system-settings", "bug-reports", "login",
	}
	webErrorCodes = []string{
		"component", "window", "promise", "chunk", eventNavigation, "pdf", "timeout", "network_or_cors",
		"unauthorized", "forbidden", "conflict", "server_error", "http_error", "unexpected",
	}
	desktopErrorCodes = []string{
		"ERR_NETWORK", "ECONNABORTED", "ETIMEDOUT", "ERR_CANCELED", "STORAGE_FULL", "STORAGE_BUSY",
		"STORAGE_READ_ONLY", "STORAGE_UNAVAILABLE", "DESKTOP_CONTEXT_UNAVAILABLE", "INTERNAL_ERROR",
		"BAD_REQUEST", "UNAUTHORIZED", "FORBIDDEN", "NOT_FOUND", "TOO_MANY_REQUESTS", "INVALID_CREDENTIALS",
		"INVALID_TOKEN", "VALIDATION_ERROR", "CONFLICT", "UNEXPECTED",
	}
	desktopEvents = []string{
		"diagnostic", "http-network", "cache-hit", "cache-miss", "outbox-send", "runtime-start",
		"runtime-cleanup", "timesheet-fallback", "desktop-start",
	}
	desktopOutcomes = []string{
		"observed", "ready", "stopped", "queued", "confirmed", "receipt_confirmed", "suspended", "resumed",
	}
)

func projectDiagnostics(snapshot dto.Diagnostics) dto.Diagnostics {
	events := make([]dto.Event, 0, len(snapshot.Events))
	for _, event := range snapshot.Events {
		if !slices.Contains(reportRoutes, event.Route) {
			event.Route = ""
		}
		if allowedEvent(snapshot.Platform, event) {
			events = append(events, event)
		}
	}
	snapshot.Events = events
	return snapshot
}

func allowedEvent(platform string, event dto.Event) bool {
	switch event.Kind {
	case eventNavigation:
		return event.Code == "opened" && event.Route != ""
	case "action":
		if event.Code == "resource_usage_opened" {
			return event.Route == "planner"
		}
		operation, outcome, ok := strings.Cut(event.Code, ".")
		return platform == "desktop" && ok && slices.Contains(desktopEvents, operation) &&
			slices.Contains(desktopOutcomes, outcome)
	case "error":
		if platform == "web" {
			return slices.Contains(webErrorCodes, event.Code)
		}
		return slices.Contains(desktopErrorCodes, event.Code)
	default:
		return false
	}
}
