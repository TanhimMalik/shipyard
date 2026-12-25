package executor

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/internal/runtime"
)

// Removing a container deletes its Docker logs, so cleanup saves them first.
func (w *Worker) saveContainerOutput(ctx context.Context, claim deployments.Claim, spec runtime.Spec) {
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stream, err := w.runtime.OpenLogs(readCtx, spec, runtime.LogOptions{Tail: 200})
	if err != nil {
		slog.Warn("Could not read failed container output", "deployment_id", claim.ID, "error", err)
		return
	}
	defer stream.Close()
	var output strings.Builder
	for {
		entry, err := stream.Next()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				slog.Warn("Failed container output is incomplete", "deployment_id", claim.ID, "error", err)
			}
			break
		}
		output.WriteString(entry.Message)
	}
	w.saveFailureOutput(ctx, claim, output.String())
}

// Output is diagnostic only. Losing it must not block cleanup or change the
// recorded failure.
func (w *Worker) saveFailureOutput(ctx context.Context, claim deployments.Claim, output string) {
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := w.store.SaveFailureOutput(writeCtx, claim, output); err != nil {
		slog.Warn("Could not save failure output", "deployment_id", claim.ID, "error", err)
	}
}
