// Package dto defines the bug report submission and support API.
package dto

import "time"

// CreateRequest is the payload for an authenticated or anonymous report.
// @Description Extra fields return HTTP 400.
type CreateRequest struct {
	ClientReportID string       `json:"client_report_id" binding:"required" format:"uuid"`
	Description    string       `json:"description"      binding:"required"               maxLength:"2000"`
	Steps          string       `json:"steps"            binding:"required"               maxLength:"4000"`
	Diagnostics    *Diagnostics `json:"diagnostics"      binding:"required"`
}

// Diagnostics contains technical context captured by the client.
// @Description Extra fields in submissions return HTTP 400.
type Diagnostics struct {
	Schema          int     `json:"schema"                     binding:"required" enums:"1"`
	Platform        string  `json:"platform"                   binding:"required" enums:"web,desktop"`
	FrontendVersion string  `json:"frontend_version,omitempty"                                        maxLength:"64"`
	BackendVersion  string  `json:"backend_version,omitempty"                                         maxLength:"64"`
	OS              string  `json:"os,omitempty"                                                      maxLength:"64"`
	Browser         string  `json:"browser,omitempty"                                                 maxLength:"64"`
	RuntimeVersion  string  `json:"runtime_version,omitempty"                                         maxLength:"64"`
	Architecture    string  `json:"architecture,omitempty"                                            maxLength:"64"`
	MemoryMiB       *int    `json:"memory_mib,omitempty"                                                             minimum:"1" maximum:"1073741824"`
	ViewportWidth   *int    `json:"viewport_width,omitempty"                                                         minimum:"1" maximum:"65535"`
	ViewportHeight  *int    `json:"viewport_height,omitempty"                                                        minimum:"1" maximum:"65535"`
	Events          []Event `json:"events"                                                                                                            maxItems:"50"`
}

// Event describes one diagnostic event.
// @Description Extra fields in submissions return HTTP 400.
type Event struct {
	At        int64  `json:"at"                   binding:"required"`
	Kind      string `json:"kind"                 binding:"required" enums:"error,navigation,action"`
	Code      string `json:"code"                 binding:"required"                                 maxLength:"64"`
	Route     string `json:"route,omitempty"                                                         maxLength:"64"`
	Status    *int   `json:"status,omitempty"                                                                       minimum:"100" maximum:"599"`
	RequestID string `json:"request_id,omitempty"                                                    maxLength:"32"                                 minLength:"32"`
	Count     *int   `json:"count,omitempty"                                                                        minimum:"1"   maximum:"1000000"`
}

type Receipt struct {
	ID     int64  `json:"id"     binding:"required"`
	Number string `json:"number" binding:"required"`
}

type ReportSummary struct {
	Receipt

	Anonymous   bool      `json:"anonymous,omitempty"`
	AuthorID    *int64    `json:"author_id"             binding:"required" extensions:"x-nullable"`
	AuthorName  string    `json:"author_name,omitempty"`
	CreatedAt   time.Time `json:"created_at"            binding:"required"`
	Description string    `json:"description"           binding:"required"`
}

type ReportDetail struct {
	ReportSummary

	Steps       string      `json:"steps"       binding:"required"`
	Diagnostics Diagnostics `json:"diagnostics" binding:"required"`
}
