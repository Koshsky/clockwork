//nolint:testpackage // Exercises the application shutdown sequence with its real audit sender.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Koshsky/erp-backend/internal/audit"
	"github.com/Koshsky/erp-backend/internal/config"
	"github.com/Koshsky/erp-backend/internal/server/profiler"
)

func TestShutdownDrainsActiveMutationBeforeAudit(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	received := make(chan struct{}, 1)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received <- struct{}{}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer sink.Close()
	logger := slog.New(slog.DiscardHandler)
	cfg := config.AuditConfig{Enabled: true, URL: sink.URL}
	sender := audit.NewSender(logger, audit.NewClient(logger, cfg, nil), cfg)
	auditMw := audit.NewMiddleware(logger, cfg, sender)
	router := gin.New()
	router.Use(auditMw.Handler())
	started, release, stopping := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	router.POST("/api/v1/task", func(c *gin.Context) { close(started); <-release; c.Status(http.StatusCreated) })
	server := httptest.NewServer(router)
	defer server.Close()
	defer once.Do(func() { close(release) })
	server.Config.RegisterOnShutdown(func() { close(stopping) })
	app := &App{
		httpServer: server.Config,
		auditMw:    auditMw,
		logger:     logger,
		profiler:   profiler.New(config.ProfilingConfig{}, logger),
	}
	requestErr := make(chan error, 1)
	go func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/v1/task", strings.NewReader("{}"))
		if err == nil {
			var res *http.Response
			res, err = server.Client().Do(req)
			if err == nil {
				err = res.Body.Close()
			}
		}
		requestErr <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("request did not start")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- app.Stop(ctx) }()
	select {
	case <-stopping:
	case <-ctx.Done():
		t.Fatal("HTTP shutdown did not start")
	}
	once.Do(func() { close(release) })
	select {
	case err := <-requestErr:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("request did not finish")
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("shutdown did not finish")
	}
	select {
	case <-received:
	default:
		t.Fatal("committed mutation audit event was dropped during shutdown")
	}
}
