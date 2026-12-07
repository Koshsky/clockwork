// Package domain defines the report data exchanged with persistence.
package domain

import (
	"crypto/sha256"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Submission is the validated payload and its canonical fingerprint.
type Submission struct {
	AuthorID       int64
	Anonymous      bool
	ClientReportID uuid.UUID
	Hash           [sha256.Size]byte
	Description    string
	Steps          string
	Diagnostics    json.RawMessage
}

type Report struct {
	ID          int64
	Anonymous   bool
	AuthorID    *int64
	AuthorName  string
	CreatedAt   time.Time
	Description string
	Steps       string
	Diagnostics json.RawMessage
}
