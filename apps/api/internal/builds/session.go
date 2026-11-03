package builds

import (
	"context"
	"errors"
	"net"

	"github.com/moby/buildkit/session"
)

type buildSession struct {
	ctx     context.Context
	stop    context.CancelCauseFunc
	session *session.Session
	done    chan struct{}
	err     error
}

// The SDK's build request needs a separate session even for anonymous pulls.
// Expose no credentials, host files, SSH agents, or secrets through this session.
func startBuildSession(parent context.Context, docker engine) (*buildSession, error) {
	ctx, stop := context.WithCancelCause(parent)
	raw, err := session.NewSession(ctx, "")
	if err != nil {
		stop(err)
		return nil, err
	}
	active := &buildSession{ctx: ctx, stop: stop, session: raw, done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		err := raw.Run(ctx, func(ctx context.Context, protocol string, metadata map[string][]string) (net.Conn, error) {
			conn, err := docker.DialHijack(ctx, "http://docker/session", protocol, metadata)
			ready <- err
			return conn, err
		})
		if ctx.Err() == nil {
			if err == nil {
				err = errors.New("Docker build session closed unexpectedly")
			}
			active.err = err
			stop(err)
		}
		close(active.done)
	}()
	select {
	case err := <-ready:
		if err == nil {
			return active, nil
		}
		return nil, errors.Join(err, active.Close())
	case <-parent.Done():
		return nil, errors.Join(parent.Err(), active.Close())
	}
}

func (s *buildSession) Close() error {
	// Run holds its mutex while dialing. Cancel first so Close can acquire it.
	s.stop(context.Canceled)
	err := s.session.Close()
	<-s.done
	return errors.Join(err, s.err)
}
