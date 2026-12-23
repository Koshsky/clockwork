package taskdependency

import (
	"context"

	"github.com/Koshsky/erp-backend/internal/project_mgmt/task_dependency/repository/sqlc"
	"github.com/Koshsky/erp-backend/pkg/date"
)

// Repository is the data access contract of the dependency
// service (implemented by repository.TaskDependencyRepository).
type Repository interface {
	WithPlanningWrite(ctx context.Context, write func(context.Context) error) error
	ListScheduleTasks(ctx context.Context, taskID int64) ([]sqlc.ListScheduleTasksRow, error)
	ListScheduleDependencies(ctx context.Context, taskID int64) ([]sqlc.TaskDependency, error)
	UpdateScheduleDates(ctx context.Context, taskID int64, start, end date.Date) error
	CreateDependency(ctx context.Context, taskID, dependsOnTaskID int64, typ string) (*sqlc.TaskDependency, error)
	ListDependenciesByTask(ctx context.Context, taskID int64) ([]sqlc.TaskDependency, error)
	FindDependency(ctx context.Context, id int64) (*sqlc.TaskDependency, error)
	UpdateDependencyType(ctx context.Context, id int64, typ string) (*sqlc.TaskDependency, error)
	DeleteDependency(ctx context.Context, id int64) error
	DependencyExists(ctx context.Context, taskID, dependsOnTaskID int64) (bool, error)
	ValidateLink(ctx context.Context, taskID, dependsOnTaskID int64) (sqlc.ValidateLinkRow, error)
	DependencyCycle(ctx context.Context, taskID, dependsOnTaskID int64) (bool, error)
	ListTaskConstraints(ctx context.Context, taskID int64) ([]sqlc.ListTaskConstraintsRow, error)
	FindTaskDates(ctx context.Context, taskID int64) (sqlc.FindTaskDatesRow, error)
}
