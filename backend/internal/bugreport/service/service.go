package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Koshsky/erp-backend/internal/bugreport/domain"
	"github.com/Koshsky/erp-backend/internal/bugreport/dto"
	"github.com/Koshsky/erp-backend/internal/bugreport/repository/sqlc"
)

type Repository interface {
	Store(context.Context, domain.Submission) (id int64, created bool, err error)
	List(context.Context, int, int) ([]sqlc.ListBugReportsRow, int64, error)
	Get(context.Context, int64) (sqlc.GetBugReportRow, error)
}

type Service struct {
	repo Repository
}

func New(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, authorID int64, report dto.CreateRequest) (dto.Receipt, bool, error) {
	return s.create(ctx, authorID, false, report)
}

func (s *Service) CreateAnonymous(ctx context.Context, report dto.CreateRequest) (dto.Receipt, bool, error) {
	return s.create(ctx, 0, true, report)
}

func (s *Service) create(
	ctx context.Context,
	authorID int64,
	anonymous bool,
	report dto.CreateRequest,
) (dto.Receipt, bool, error) {
	clientID, err := normalize(&report)
	if err != nil {
		return dto.Receipt{}, false, err
	}
	payload, err := json.Marshal(projectDiagnostics(*report.Diagnostics))
	if err != nil {
		return dto.Receipt{}, false, errors.New("encode bug report diagnostics")
	}
	// Fingerprint the validated request before applying the storage allowlist.
	// Retrying a report stays stable as new event and route codes are added.
	report.ClientReportID = clientID.String()
	canonical, err := json.Marshal(report)
	if err != nil {
		return dto.Receipt{}, false, errors.New("encode bug report")
	}

	id, created, err := s.repo.Store(ctx, domain.Submission{
		AuthorID:       authorID,
		Anonymous:      anonymous,
		ClientReportID: clientID,
		Hash:           sha256.Sum256(canonical),
		Description:    report.Description,
		Steps:          report.Steps,
		Diagnostics:    payload,
	})
	if err != nil {
		return dto.Receipt{}, false, err
	}
	return receipt(id), created, nil
}

func (s *Service) List(ctx context.Context, limit, offset int) ([]dto.ReportSummary, int64, error) {
	reports, total, err := s.repo.List(ctx, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	out := make([]dto.ReportSummary, 0, len(reports))
	for _, report := range reports {
		out = append(out, summary(
			report.ID, report.Anonymous, report.AuthorID, report.AuthorName, report.CreatedAt, report.Description,
		))
	}
	return out, total, nil
}

func (s *Service) Get(ctx context.Context, id int64) (dto.ReportDetail, error) {
	report, err := s.repo.Get(ctx, id)
	if err != nil {
		return dto.ReportDetail{}, err
	}
	var diagnostics dto.Diagnostics
	if decodeErr := json.Unmarshal(report.Diagnostics, &diagnostics); decodeErr != nil {
		return dto.ReportDetail{}, errors.New("decode stored bug report diagnostics")
	}
	return dto.ReportDetail{
		ReportSummary: summary(
			report.ID, report.Anonymous, report.AuthorID, report.AuthorName, report.CreatedAt, report.Description,
		),
		Steps:       report.Steps,
		Diagnostics: diagnostics,
	}, nil
}

func summary(
	id int64,
	anonymous bool,
	author pgtype.Int8,
	name string,
	createdAt time.Time,
	description string,
) dto.ReportSummary {
	var authorID *int64
	if author.Valid {
		authorID = &author.Int64
	}
	return dto.ReportSummary{
		Receipt:     receipt(id),
		Anonymous:   anonymous,
		AuthorID:    authorID,
		AuthorName:  strings.TrimSpace(name),
		CreatedAt:   createdAt.UTC(),
		Description: description,
	}
}

func receipt(id int64) dto.Receipt {
	return dto.Receipt{ID: id, Number: "CW-" + strconv.FormatInt(id, 10)}
}
