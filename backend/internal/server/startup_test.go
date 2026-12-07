//nolint:testpackage // construct the app without a database to test business listener ownership.
package server

import (
	"errors"
	"log/slog"
	"net"
	"syscall"
	"testing"

	"github.com/Koshsky/erp-backend/internal/config"
	"github.com/Koshsky/erp-backend/internal/idempotency"
	"github.com/Koshsky/erp-backend/internal/middleware/ratelimit"
	"github.com/Koshsky/erp-backend/internal/server/profiler"
)

func TestStartRejectsAnOccupiedBusinessPort(t *testing.T) {
	t.Parallel()
	var listenConfig net.ListenConfig
	occupied, listenErr := listenConfig.Listen(t.Context(), "tcp", ":0")
	if listenErr != nil {
		t.Fatal(listenErr)
	}
	t.Cleanup(func() { _ = occupied.Close() })
	address, ok := occupied.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("expected a TCP test listener")
	}
	logger := slog.New(slog.DiscardHandler)
	app := &App{
		cfg:         &config.Config{HTTPServer: config.HTTPServerConfig{Port: address.Port}},
		logger:      logger,
		profiler:    profiler.New(config.ProfilingConfig{}, logger),
		rateLimiter: ratelimit.ProvideProvider(nil, config.RedisConfig{}, logger),
		idemMw:      idempotency.New(nil, logger, nil),
	}
	if err := app.Start(); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("Start() error = %v, want address already in use", err)
	}
}
