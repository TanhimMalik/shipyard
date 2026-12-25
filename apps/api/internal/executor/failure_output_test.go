package executor

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/internal/runtime"
)

type testLogStream struct {
	entries []runtime.LogEntry
	end     error
	closed  *bool
}

func (s *testLogStream) Next() (runtime.LogEntry, error) {
	if len(s.entries) == 0 {
		return runtime.LogEntry{}, s.end
	}
	entry := s.entries[0]
	s.entries = s.entries[1:]
	return entry, nil
}
func (s *testLogStream) Close() error { *s.closed = true; return nil }

func TestFailedContainerOutputIsSavedBeforeRemoval(t *testing.T) {
	for _, test := range []struct {
		name              string
		openErr, end, err error
		want              []string
	}{
		{name: "complete", end: io.EOF, want: []string{"stop", "logs", "save listening\npanic\n", "remove"}},
		{name: "interrupted read keeps partial output", end: errors.New("lost stream"), want: []string{"stop", "logs", "save listening\npanic\n", "remove"}},
		{name: "unreadable logs", openErr: errors.New("Docker unavailable"), want: []string{"stop", "logs", "remove"}},
		{name: "storage failure", end: io.EOF, err: errors.New("storage unavailable"), want: []string{"stop", "logs", "save listening\npanic\n", "remove"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			claim := workerTestClaim()
			deployment := workerTestStarting(claim, strings.Repeat("a", 40))
			w, _ := startupTestWorker(t, claim, deployment)
			var calls []string
			closed := false
			store := w.store.(testStore)
			store.saveOutput = func(ctx context.Context, got deployments.Claim, output string) error {
				workerTestWrite(t, ctx, got, claim)
				calls = append(calls, "save "+output)
				return test.err
			}
			w.store = store
			w.runtime = testRuntime{
				inspect: func(_ context.Context, spec runtime.Spec) (runtime.Instance, error) {
					return workerTestContainer(spec, true), nil
				},
				stop: func(_ context.Context, spec runtime.Spec) (runtime.Instance, error) {
					calls = append(calls, "stop")
					got := workerTestContainer(spec, false)
					got.Status = "exited"
					return got, nil
				},
				logs: func(_ context.Context, spec runtime.Spec, options runtime.LogOptions) (runtime.LogStream, error) {
					calls = append(calls, "logs")
					if spec.ContainerID != strings.Repeat("c", 64) || options.Follow {
						t.Fatalf("read logs from an unpinned or live container: %+v %+v", spec, options)
					}
					if test.openErr != nil {
						return nil, test.openErr
					}
					return &testLogStream{entries: []runtime.LogEntry{{Stream: "stdout", Message: "listening\n"}, {Stream: "stderr", Message: "panic\n"}}, end: test.end, closed: &closed}, nil
				},
				remove: func(context.Context, runtime.Spec) error { calls = append(calls, "remove"); return nil },
			}
			if err := w.cleanupStartup(t.Context(), claim, deployment); err != nil {
				t.Fatalf("diagnostics blocked cleanup: %v", err)
			}
			if !slices.Equal(calls, test.want) || closed != (test.openErr == nil) {
				t.Errorf("calls = %q, want %q; stream closed = %t", calls, test.want, closed)
			}
		})
	}
}
