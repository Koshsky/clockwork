package resource

import (
	"context"
	"database/sql"
	"log/slog"

	access "github.com/Koshsky/erp-backend/internal/authz/domain"
	"github.com/Koshsky/erp-backend/internal/authz/engine"

	"github.com/Koshsky/erp-backend/internal/timesheet/resource/dto"
	tracingpkg "github.com/Koshsky/erp-backend/internal/tracing"
	nullable "github.com/Koshsky/erp-backend/pkg/database"
	"github.com/Koshsky/erp-backend/pkg/date"
	"github.com/Koshsky/erp-backend/pkg/errors"
)

type Service struct {
	logger     *slog.Logger
	repository Repository
	mapper     *Mapper
	validator  *Validator
	tracer     *tracingpkg.Tracer
}

// NewService builds the resource service.
func NewService(logger *slog.Logger, tracer *tracingpkg.Tracer, r Repository) *Service {
	return &Service{
		logger:     logger.With("component", "resource_service"),
		repository: r,
		mapper:     NewMapper(),
		validator:  &Validator{},
		tracer:     tracer,
	}
}

func (s *Service) ListResources(
	ctx context.Context,
	userID int64,
	scope access.ListScope,
	ownerID int64,
	limit, offset int,
) ([]dto.ResourceResponse, int64, error) {
	ctx, end := s.tracer.Start(ctx, "resource.ListResources")
	defer end(nil)

	rows, err := s.repository.ListResources(ctx, userID, scope, ownerID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.repository.CountResources(ctx, userID, scope, ownerID)
	if err != nil {
		return nil, 0, err
	}
	return s.mapper.ToDTOs(rows), total, nil
}

// CreateResource creates a resource. The middleware checked permissions; here
// only owner normalization: if not set, the creator becomes the owner
// (owner_id is required).
func (s *Service) CreateResource(
	ctx context.Context,
	req dto.CreateResourceRequest,
	userID int64,
) (*dto.ResourceResponse, error) {
	ctx, end := s.tracer.Start(ctx, "resource.CreateResource")
	defer end(nil)

	if req.OwnerID == nil {
		req.OwnerID = &userID
	}

	if err := s.validator.ValidateResource(req.Code, req.Title, req.Color); err != nil {
		return nil, err
	}

	created, err := s.repository.CreateResource(ctx, req.Code, req.Title, req.Color, req.OwnerID)
	if err != nil {
		return nil, err
	}

	return s.mapper.ToDTO(created), nil
}

func (s *Service) FindResource(ctx context.Context, id int64) (*dto.ResourceResponse, error) {
	ctx, end := s.tracer.Start(ctx, "resource.FindResource")
	defer end(nil)
	resource, err := s.repository.FindResource(ctx, id)
	if err != nil {
		if errors.IsNotFoundError(err) {
			return nil, errors.ErrResourceNotFound
		}
		return nil, err
	}
	if resource == nil {
		return nil, errors.ErrResourceNotFound
	}
	return s.mapper.ToDTO(resource), nil
}

func (s *Service) UpdateResource(
	ctx context.Context,
	id int64,
	req dto.UpdateResourceRequest,
) (*dto.ResourceResponse, error) {
	ctx, end := s.tracer.Start(ctx, "resource.UpdateResource")
	defer end(nil)

	resource, err := s.repository.FindResource(ctx, id)
	if err != nil || resource == nil {
		return nil, errors.ErrResourceNotFound
	}

	if req.Code != nil {
		resource.Code = *req.Code
	}
	if req.Title != nil {
		resource.Title = *req.Title
	}
	if req.Color != nil {
		if *req.Color == "" {
			resource.Color = sql.NullString{}
		} else {
			resource.Color = sql.NullString{String: *req.Color, Valid: true}
		}
	}
	if req.OwnerID != nil {
		resource.OwnerID = *req.OwnerID
	}
	if err = s.validator.ValidateResource(
		resource.Code,
		resource.Title,
		nullable.StringPtr(resource.Color),
	); err != nil {
		return nil, err
	}

	updated, err := s.repository.UpdateResource(
		ctx,
		resource.ID,
		resource.Code,
		resource.Title,
		nullable.StringPtr(resource.Color),
		&resource.OwnerID,
	)
	if err != nil {
		return nil, err
	}

	return s.mapper.ToDTO(updated), nil
}

func (s *Service) DeleteResource(ctx context.Context, id int64) error {
	ctx, end := s.tracer.Start(ctx, "resource.DeleteResource")
	defer end(nil)

	resource, err := s.repository.FindResource(ctx, id)
	if err != nil {
		if errors.IsNotFoundError(err) {
			return nil // idempotent delete: already deleted — not an error
		}
		return err
	}
	if resource == nil {
		return nil // idempotent delete
	}

	return s.repository.DeleteResource(ctx, id)
}

// ListMembers returns the users attached to a resource.
func (s *Service) ListMembers(ctx context.Context, resourceID int64) ([]dto.ResourceMemberResponse, error) {
	ctx, end := s.tracer.Start(ctx, "resource.ListMembers")
	defer end(nil)

	members, err := s.repository.ListMembersByResourceID(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	return s.mapper.ToMemberDTOs(members), nil
}

// AddMember attaches a user to a resource. The middleware checks resource
// management rights (admin or the resource owner); here we enforce the
// hierarchy rule: vp can attach only their direct subordinates ("a vassal of my vassal is not my vassal"),
// admin — anyone. Exception — self-subordination: the owner can add themselves
// to their own resource.
func (s *Service) AddMember(
	ctx context.Context,
	resourceID int64,
	userID int64,
	actorID int64,
	actorAdmin bool,
) error {
	ctx, end := s.tracer.Start(ctx, "resource.AddMember")
	defer end(nil)

	if err := s.validator.ValidatePositiveID(resourceID, "resource_id"); err != nil {
		return err
	}
	if err := s.validator.ValidatePositiveID(userID, "user_id"); err != nil {
		return err
	}

	if err := s.checkMemberActor(ctx, userID, actorID, actorAdmin); err != nil {
		return err
	}
	return s.repository.AddMember(ctx, resourceID, userID)
}

func (s *Service) checkMemberActor(ctx context.Context, userID, actorID int64, actorAdmin bool) error {
	if !actorAdmin && userID != actorID {
		managerID, err := s.repository.FindUserManager(ctx, userID)
		if err != nil {
			return err
		}
		if managerID == nil || *managerID != actorID {
			return errors.ErrForbidden
		}
	}

	return nil
}

// TransferMember authorizes both resources in the same transaction that changes membership.
func (s *Service) TransferMember(
	ctx context.Context,
	resourceID, fromID, userID int64,
	actor access.UserContext,
) error {
	if resourceID <= 0 || fromID <= 0 || userID <= 0 || resourceID == fromID {
		return errors.BadRequest("invalid resource transfer")
	}
	return s.repository.WithPlanningWrite(ctx, func(ctx context.Context) error {
		for _, id := range []int64{fromID, resourceID} {
			row, err := s.repository.FindResource(ctx, id)
			if err != nil {
				return err
			}
			if row == nil {
				return errors.ErrResourceNotFound
			}
			if !engine.EnforceTarget(
				actor,
				engine.Target{
					Res:    access.ResourceResource,
					Act:    engine.ActionUpdate,
					Owners: access.Owners{Owner: row.OwnerID},
					ID:     id,
					Ctx:    ctx,
				},
			) {
				return errors.ErrForbidden
			}
		}
		if err := s.checkMemberActor(ctx, userID, actor.ID, actor.Admin); err != nil {
			return err
		}
		return s.repository.MoveMember(ctx, resourceID, fromID, userID)
	})
}

// RemoveMember detaches a user from a resource.
func (s *Service) RemoveMember(ctx context.Context, resourceID, userID int64) error {
	ctx, end := s.tracer.Start(ctx, "resource.RemoveMember")
	defer end(nil)

	if err := s.validator.ValidatePositiveID(resourceID, "resource_id"); err != nil {
		return err
	}
	if err := s.validator.ValidatePositiveID(userID, "user_id"); err != nil {
		return err
	}
	return s.repository.RemoveMember(ctx, resourceID, userID)
}

// ListAbsence returns absence ranges (is_available=false states) of the
// resource members overlapping the window.
func (s *Service) ListAbsence(
	ctx context.Context,
	resourceID int64,
	start, end date.Date,
) ([]dto.ResourceAbsenceResponse, error) {
	ctx, finish := s.tracer.Start(ctx, "resource.ListAbsence")
	defer finish(nil)

	if err := s.validator.ValidatePositiveID(resourceID, "resource_id"); err != nil {
		return nil, err
	}
	if err := s.validator.ValidateDayRange(start, end); err != nil {
		return nil, err
	}
	absences, err := s.repository.ListAbsence(ctx, resourceID, start, end)
	if err != nil {
		return nil, err
	}
	return s.mapper.ToAbsenceDTOs(absences), nil
}
