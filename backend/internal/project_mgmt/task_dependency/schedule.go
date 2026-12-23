package taskdependency

import (
	"context"

	access "github.com/Koshsky/erp-backend/internal/authz/domain"
	"github.com/Koshsky/erp-backend/internal/authz/engine"
	"github.com/Koshsky/erp-backend/internal/project_mgmt/task_dependency/repository/sqlc"
	"github.com/Koshsky/erp-backend/pkg/date"
	"github.com/Koshsky/erp-backend/pkg/errors"
)

type scheduleDates struct{ start, end date.Date }
type scheduleEdge struct {
	id, taskID, predecessorID int64
	typ                       string
}

// CascadeTaskDates resolves the requested task move and persists downstream date
// changes inside the caller's locked transaction. The caller persists the root.
func (s *Service) CascadeTaskDates(
	ctx context.Context,
	taskID int64,
	start, end date.Date,
) (date.Date, date.Date, error) {
	dates, err := s.resolveSchedule(ctx, taskID, &scheduleDates{start, end}, nil)
	return dates.start, dates.end, err
}

// resolveSchedule loads the process once, applies one edge or date mutation, and
// propagates only along its successors in topological order (no repeated paths).
// Every changed successor is authorized before any change is written.
func (s *Service) resolveSchedule(
	ctx context.Context,
	taskID int64,
	moved *scheduleDates,
	replacement *scheduleEdge,
) (scheduleDates, error) {
	actor, ok := access.ActorFrom(ctx)
	if !ok {
		return scheduleDates{}, errors.ErrForbidden
	}
	rows, err := s.repository.ListScheduleTasks(ctx, taskID)
	if err != nil {
		return scheduleDates{}, err
	}
	if moved != nil && (moved.start == "" || moved.end == "" || moved.start > moved.end) {
		return scheduleDates{}, errors.BadRequest("invalid task dates")
	}
	dates := make(map[int64]scheduleDates, len(rows))
	for _, row := range rows {
		dates[row.ID] = scheduleDates{row.StartDate, row.EndDate}
	}
	if _, present := dates[taskID]; !present && moved != nil {
		// Operations have no dependency edges. Their existing update path applies.
		return *moved, nil
	}
	if moved != nil {
		dates[taskID] = *moved
	}
	edges, err := s.scheduleEdges(ctx, taskID, replacement)
	if err != nil {
		return scheduleDates{}, err
	}
	if err = resolveDateGraph(rows, dates, edges, taskID); err != nil {
		return scheduleDates{}, err
	}
	if err = validateScheduleChanges(ctx, actor, rows, dates); err != nil {
		return scheduleDates{}, err
	}
	if err = s.persistScheduleChanges(ctx, rows, dates, taskID, moved != nil); err != nil {
		return scheduleDates{}, err
	}
	return dates[taskID], nil
}

func (s *Service) scheduleEdges(ctx context.Context, taskID int64, replacement *scheduleEdge) ([]scheduleEdge, error) {
	stored, err := s.repository.ListScheduleDependencies(ctx, taskID)
	if err != nil {
		return nil, err
	}
	edges := make([]scheduleEdge, 0, len(stored)+1)
	for _, edge := range stored {
		if replacement != nil && replacement.id == edge.ID {
			continue
		}
		edges = append(
			edges,
			scheduleEdge{id: edge.ID, taskID: edge.TaskID, predecessorID: edge.DependsOnTaskID, typ: edge.Type},
		)
	}
	if replacement != nil {
		edges = append(edges, *replacement)
	}
	return edges, nil
}

func validateScheduleChanges(
	ctx context.Context,
	actor access.UserContext,
	rows []sqlc.ListScheduleTasksRow,
	dates map[int64]scheduleDates,
) error {
	for _, row := range rows {
		changed := dates[row.ID]
		if changed == (scheduleDates{row.StartDate, row.EndDate}) {
			continue
		}
		if changed.start < row.ProcessStart || changed.end > row.ProcessEnd {
			return errors.BadRequest("dependency cascade exceeds process dates")
		}
		owners := access.Owners{Owner: row.OwnerID, ProcessOwner: row.ProcessOwner, ProjectOwner: row.ProjectOwner}
		if !engine.EnforceTarget(
			actor,
			engine.Target{Res: access.ResourceTask, Act: engine.ActionUpdate, Owners: owners, ID: row.ID, Ctx: ctx},
		) {
			return errors.ErrForbidden
		}
	}
	return nil
}

func (s *Service) persistScheduleChanges(
	ctx context.Context,
	rows []sqlc.ListScheduleTasksRow,
	dates map[int64]scheduleDates,
	taskID int64,
	moved bool,
) error {
	for _, row := range rows {
		changed := dates[row.ID]
		if changed == (scheduleDates{row.StartDate, row.EndDate}) || moved && row.ID == taskID {
			continue
		}
		if err := s.repository.UpdateScheduleDates(ctx, row.ID, changed.start, changed.end); err != nil {
			return err
		}
	}
	return nil
}

func resolveDateGraph(
	rows []sqlc.ListScheduleTasksRow,
	dates map[int64]scheduleDates,
	edges []scheduleEdge,
	root int64,
) error {
	graph, err := newScheduleGraph(rows, dates, edges)
	if err != nil {
		return err
	}
	queue := make([]int64, 0, len(rows))
	for _, row := range rows {
		if graph.indegree[row.ID] == 0 {
			queue = append(queue, row.ID)
		}
	}
	affected := map[int64]bool{root: true}
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		if affected[id] {
			dates[id] = applyIncomingBounds(dates[id], graph.incoming[id], dates)
		}
		for _, child := range graph.outgoing[id] {
			if affected[id] {
				affected[child] = true
			}
			graph.indegree[child]--
			if graph.indegree[child] == 0 {
				queue = append(queue, child)
			}
		}
	}
	if len(queue) != len(rows) {
		return errors.NewValidationError("связь создала бы цикл зависимостей")
	}
	return nil
}

type scheduleGraph struct {
	indegree map[int64]int
	incoming map[int64][]scheduleEdge
	outgoing map[int64][]int64
}

func newScheduleGraph(
	rows []sqlc.ListScheduleTasksRow,
	dates map[int64]scheduleDates,
	edges []scheduleEdge,
) (scheduleGraph, error) {
	graph := scheduleGraph{
		indegree: make(map[int64]int, len(rows)),
		incoming: make(map[int64][]scheduleEdge),
		outgoing: make(map[int64][]int64),
	}
	for _, row := range rows {
		graph.indegree[row.ID] = 0
	}
	for _, edge := range edges {
		if _, ok := dates[edge.taskID]; !ok {
			return scheduleGraph{}, errors.BadRequest("invalid task dependency graph")
		}
		if _, ok := dates[edge.predecessorID]; !ok || !ValidType(edge.typ) {
			return scheduleGraph{}, errors.BadRequest("invalid task dependency graph")
		}
		graph.indegree[edge.taskID]++
		graph.incoming[edge.taskID] = append(graph.incoming[edge.taskID], edge)
		graph.outgoing[edge.predecessorID] = append(graph.outgoing[edge.predecessorID], edge.taskID)
	}
	return graph, nil
}

func applyIncomingBounds(current scheduleDates, incoming []scheduleEdge, dates map[int64]scheduleDates) scheduleDates {
	for _, edge := range incoming {
		pred := dates[edge.predecessorID]
		bound := boundDate(edge.typ, current.start, current.end)
		anchor := anchorDate(edge.typ, pred.start, pred.end)
		if bound >= anchor {
			continue
		}
		const secondsPerDay = 24 * 60 * 60
		days := int((anchor.Time().Unix() - bound.Time().Unix()) / secondsPerDay)
		current.start = date.From(current.start.Time().AddDate(0, 0, days))
		current.end = date.From(current.end.Time().AddDate(0, 0, days))
	}
	return current
}
