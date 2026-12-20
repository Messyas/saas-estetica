package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestStartWorkerGracefulShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Setenv("WORKER_TICK_SECONDS", "3600")
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	done := startWorker(ctx, nil, logger)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not shut down promptly after context cancellation")
	}
}
