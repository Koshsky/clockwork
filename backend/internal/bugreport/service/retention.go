package service

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Koshsky/erp-backend/internal/config"
	"github.com/Koshsky/erp-backend/internal/diagnostics"
	"github.com/Koshsky/erp-backend/internal/metrics"
)

const (
	retentionBatchSize = 500
	retentionInterval  = 5 * time.Minute
	retentionCycle     = 5 * time.Second
)

type RetentionRepository interface {
	DeleteExpired(ctx context.Context, before time.Time, batchSize int32) (int64, error)
}

type Retention struct {
	repo    RetentionRepository
	logger  *slog.Logger
	metrics *metrics.Metrics
	days    int

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func NewRetention(
	cfg *config.Config,
	logger *slog.Logger,
	repo RetentionRepository,
	meter *metrics.Metrics,
) *Retention {
	return &Retention{
		repo:    repo,
		metrics: meter,
		logger:  logger.With("component", "bugreport_retention"),
		days:    cfg.BugReports.RetentionDays,
	}
}

func (r *Retention) Start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r.cancel, r.done = cancel, done
	go r.run(ctx, done)
}

func (r *Retention) Stop(ctx context.Context) {
	r.mu.Lock()
	cancel, done := r.cancel, r.done
	r.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	select {
	case <-done:
	case <-ctx.Done():
		r.logger.WarnContext(ctx, "bug report retention shutdown timed out")
	}
}

func (r *Retention) run(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(retentionInterval)
	defer ticker.Stop()
	r.cleanup(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.cleanup(ctx)
		}
	}
}

func (r *Retention) cleanup(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, retentionCycle)
	defer cancel()
	start := time.Now()
	before := start.UTC().AddDate(0, 0, -r.days)
	deleted, err := r.deleteBatches(ctx, before)
	elapsed := time.Since(start)
	r.metrics.ObserveBugReportCleanup(elapsed)

	outcome, level := diagnostics.Confirmed, slog.LevelDebug
	switch {
	case err != nil && ctx.Err() != nil:
		outcome = diagnostics.Canceled
	case err != nil:
		outcome, level = diagnostics.Failed, slog.LevelWarn
	case deleted > 0:
		level = slog.LevelInfo
	}
	attrs := []slog.Attr{
		slog.Any("outcome", outcome),
		slog.Int64("deleted_count", deleted),
		slog.Int64("duration_ms", elapsed.Milliseconds()),
	}
	if outcome == diagnostics.Failed {
		attrs = append(attrs, slog.Any("error", err))
	}
	r.logger.LogAttrs(parent, level, "bug report retention pass", attrs...)
}

func (r *Retention) deleteBatches(ctx context.Context, before time.Time) (int64, error) {
	var deleted int64
	for ctx.Err() == nil {
		n, err := r.repo.DeleteExpired(ctx, before, retentionBatchSize)
		if err != nil {
			return deleted, err
		}
		deleted += n
		if n < retentionBatchSize {
			return deleted, nil
		}
	}
	return deleted, ctx.Err()
}
