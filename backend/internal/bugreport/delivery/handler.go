package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Koshsky/erp-backend/internal/bugreport/dto"
	"github.com/Koshsky/erp-backend/internal/bugreport/service"
	"github.com/Koshsky/erp-backend/internal/diagnostics"
	"github.com/Koshsky/erp-backend/internal/middleware/rbac"
	"github.com/Koshsky/erp-backend/internal/response"
	"github.com/Koshsky/erp-backend/internal/userctx"
	domainerrors "github.com/Koshsky/erp-backend/pkg/errors"
)

const maxBodyBytes = 64 * 1024

type Handler struct {
	logger  *slog.Logger
	service *service.Service
	rbac    *rbac.Middleware
}

func NewHandler(logger *slog.Logger, svc *service.Service, mw *rbac.Middleware) *Handler {
	return &Handler{logger: logger.With("component", "bugreport_handler"), service: svc, rbac: mw}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	reports := r.Group("/bug-reports", NoStore)
	reports.POST("", h.Create)
	reports.GET("", h.rbac.Check("bugreport.view"), h.List)
	reports.GET("/:id", h.rbac.Check("bugreport.view"), h.Get)
}

// NoStore prevents clients and intermediaries from caching report submissions and reads.
func NoStore(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Next()
}

// Create records a report from the authenticated user.
//
//	@Summary		Submit a bug report
//	@Description	Save a report for the authenticated account and return its receipt. Repeating the same payload and client report ID returns the existing receipt.
//	@ID				createBugReport
//	@Tags			Bug reports
//	@Security		ApiKeyAuth
//	@Accept			json
//	@Produce		json
//	@Param			report	body		dto.CreateRequest	true	"Bug report"
//	@Success		200		{object}	response.SuccessResponse{data=dto.Receipt,error=nil}
//	@Success		201		{object}	response.SuccessResponse{data=dto.Receipt,error=nil}
//	@Failure		400		{object}	response.ErrorResponse{data=nil}
//	@Failure		401		{object}	response.ErrorResponse{data=nil}
//	@Failure		409		{object}	response.ErrorResponse{data=nil}
//	@Failure		413		{object}	response.ErrorResponse{data=nil}
//	@Failure		429		{object}	response.ErrorResponse{data=nil}
//	@Failure		500		{object}	response.ErrorResponse{data=nil}
//	@Router			/bug-reports [post]
func (h *Handler) Create(c *gin.Context) {
	ctx := c.Request.Context()
	authorID, err := userctx.GetUserID(c)
	if err != nil {
		diagnostics.Record(ctx, h.logger, diagnostics.BugReport, diagnostics.Rejected, nil)
		response.Unauthorized(c, domainerrors.CodeUnauthorized, "authentication required")
		return
	}
	h.submit(c, func(body dto.CreateRequest) (dto.Receipt, bool, error) {
		return h.service.Create(ctx, authorID, body)
	})
}

// CreateAnonymous records a report without assigning an authenticated author.
//
//	@Summary		Submit a bug report anonymously
//	@Description	Save a report without an account. Repeating the same payload and client report ID returns the existing anonymous receipt.
//	@ID				createAnonymousBugReport
//	@Tags			Bug reports
//	@Accept			json
//	@Produce		json
//	@Param			report	body		dto.CreateRequest	true	"Bug report"
//	@Success		200		{object}	response.SuccessResponse{data=dto.Receipt,error=nil}
//	@Success		201		{object}	response.SuccessResponse{data=dto.Receipt,error=nil}
//	@Failure		400		{object}	response.ErrorResponse{data=nil}
//	@Failure		403		{object}	response.ErrorResponse{data=nil}
//	@Failure		409		{object}	response.ErrorResponse{data=nil}
//	@Failure		413		{object}	response.ErrorResponse{data=nil}
//	@Failure		429		{object}	response.ErrorResponse{data=nil}
//	@Failure		500		{object}	response.ErrorResponse{data=nil}
//	@Failure		503		{object}	response.ErrorResponse{data=nil}
//	@Router			/bug-reports/anonymous [post]
func (h *Handler) CreateAnonymous(c *gin.Context) {
	h.submit(c, func(body dto.CreateRequest) (dto.Receipt, bool, error) {
		return h.service.CreateAnonymous(c.Request.Context(), body)
	})
}

func (h *Handler) submit(c *gin.Context, store func(dto.CreateRequest) (dto.Receipt, bool, error)) {
	body, err := decodeReport(c)
	if err != nil {
		h.submissionError(c, err)
		return
	}
	receipt, created, err := store(body)
	if err != nil {
		h.submissionError(c, err)
		return
	}
	ctx := c.Request.Context()
	if created {
		h.logReceipt(ctx, diagnostics.Accepted, receipt.ID)
		response.Created(c, receipt)
		return
	}
	h.logReceipt(ctx, diagnostics.Replayed, receipt.ID)
	response.OK(c, receipt)
}

func (h *Handler) submissionError(c *gin.Context, err error) {
	outcome := diagnostics.Rejected
	switch domainerrors.StatusCode(err) {
	case http.StatusConflict:
		outcome = diagnostics.Conflict
	case http.StatusInternalServerError:
		outcome = diagnostics.Failed
	}
	diagnostics.Record(c.Request.Context(), h.logger, diagnostics.BugReport, outcome, nil)
	response.Error(c, h.logger, err)
}

func (h *Handler) logReceipt(ctx context.Context, outcome diagnostics.Outcome, id int64) {
	diagnostics.Record(ctx, nil, diagnostics.BugReport, outcome, nil)
	h.logger.InfoContext(
		ctx,
		"bug report submission",
		"stage",
		diagnostics.BugReport,
		"outcome",
		outcome,
		"report_id",
		id,
	)
}

func decodeReport(c *gin.Context) (dto.CreateRequest, error) {
	var report dto.CreateRequest
	body := http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	data, err := io.ReadAll(body)
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		return report, &domainerrors.DomainError{
			Code:    domainerrors.CodeBadRequest,
			Message: "bug report exceeds the size limit",
			Status:  http.StatusRequestEntityTooLarge,
		}
	}
	if err != nil || !utf8.Valid(data) {
		return report, domainerrors.BadRequest("invalid bug report")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeErr := decoder.Decode(&report); decodeErr != nil {
		return report, domainerrors.BadRequest("invalid bug report")
	}
	if decodeErr := decoder.Decode(new(any)); !errors.Is(decodeErr, io.EOF) {
		return report, domainerrors.BadRequest("invalid bug report")
	}
	return report, nil
}

// List returns a page of bug reports to an authorized support user.
//
//	@Summary		List bug reports
//	@Description	Return the newest reports first. Requires the bug_reports.view permission.
//	@ID				listBugReports
//	@Tags			Bug reports
//	@Security		ApiKeyAuth
//	@Produce		json
//	@Param			limit	query		int	false	"Page size (default 50, maximum 500)"
//	@Param			offset	query		int	false	"Number of reports to skip"
//	@Success		200		{object}	response.SuccessResponse{data=response.Page{items=[]dto.ReportSummary},error=nil}
//	@Failure		400		{object}	response.ErrorResponse{data=nil}
//	@Failure		401		{object}	response.ErrorResponse{data=nil}
//	@Failure		403		{object}	response.ErrorResponse{data=nil}
//	@Failure		500		{object}	response.ErrorResponse{data=nil}
//	@Router			/bug-reports [get]
func (h *Handler) List(c *gin.Context) {
	limit, offset, err := response.ParsePagination(c)
	if err != nil {
		response.Error(c, h.logger, err)
		return
	}
	reports, total, err := h.service.List(c.Request.Context(), limit, offset)
	if err != nil {
		response.Error(c, h.logger, err)
		return
	}
	response.OK(c, response.Page{Items: reports, Total: total, Limit: limit, Offset: offset})
}

// Get returns the full report to an authorized support user.
//
//	@Summary		Get a bug report
//	@Description	Return the full report including its diagnostic snapshot. Requires the bug_reports.view permission.
//	@ID				getBugReport
//	@Tags			Bug reports
//	@Security		ApiKeyAuth
//	@Produce		json
//	@Param			id	path		int	true	"Bug report ID"
//	@Success		200	{object}	response.SuccessResponse{data=dto.ReportDetail,error=nil}
//	@Failure		400	{object}	response.ErrorResponse{data=nil}
//	@Failure		401	{object}	response.ErrorResponse{data=nil}
//	@Failure		403	{object}	response.ErrorResponse{data=nil}
//	@Failure		404	{object}	response.ErrorResponse{data=nil}
//	@Failure		500	{object}	response.ErrorResponse{data=nil}
//	@Router			/bug-reports/{id} [get]
func (h *Handler) Get(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		response.BadRequest(c, domainerrors.CodeBadRequest, "invalid bug report ID")
		return
	}
	report, err := h.service.Get(c.Request.Context(), id)
	if err != nil {
		response.Error(c, h.logger, err)
		return
	}
	response.OK(c, report)
}
