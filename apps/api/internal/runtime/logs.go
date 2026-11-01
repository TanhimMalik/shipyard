package runtime

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strconv"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

var (
	ErrLogLimit = errors.New("container log session limit reached")
	ErrLogFrame = errors.New("unsupported container log frame")
)

const (
	maxLogFrame   = 64 << 10
	maxLogSession = 1 << 20
)

type LogOptions struct {
	Tail   int
	Follow bool
}

type LogEntry struct {
	Stream  string `json:"stream"`
	Message string `json:"message"`
}

type LogStream interface {
	Next() (LogEntry, error)
	Close() error
}

// OpenLogs pins the saved full identity before opening Docker's output stream.
// It never accepts a container name or adopts an unrecorded container.
func (m *Manager) OpenLogs(ctx context.Context, spec Spec, options LogOptions) (LogStream, error) {
	spec, err := normalizeSpec(spec)
	if err != nil || spec.ContainerID == "" || options.Tail < 0 || options.Tail > 1000 {
		return nil, ErrInvalidInput
	}
	if options.Tail == 0 {
		options.Tail = 200
	}
	ctx, cancel := context.WithTimeout(ctx, min(m.timeout, 30*time.Second))
	found, err := m.inspectOwned(ctx, spec, spec.ContainerID)
	if err == nil && found.Config.Tty {
		err = ErrUnsafeContainer
	}
	if err != nil {
		cancel()
		return nil, runtimeError(err)
	}
	body, err := m.docker.ContainerLogs(ctx, found.ID, client.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Timestamps: true,
		Follow: options.Follow, Tail: strconv.Itoa(options.Tail),
	})
	if err != nil {
		cancel()
		return nil, runtimeError(err)
	}
	if body == nil {
		cancel()
		return nil, runtimeError(errors.New("Docker returned no log stream"))
	}
	return &logStream{ctx: ctx, cancel: cancel, body: body}, nil
}

type logStream struct {
	ctx       context.Context
	cancel    context.CancelFunc
	body      io.ReadCloser
	buffer    [maxLogFrame]byte
	read      int
	closeOnce sync.Once
	closeErr  error
}

func (s *logStream) Next() (entry LogEntry, resultErr error) {
	defer func() {
		if resultErr != nil {
			resultErr = runtimeError(resultErr)
		}
	}()
	for {
		if err := s.ctx.Err(); err != nil {
			return LogEntry{}, err
		}
		var header [8]byte
		if _, err := io.ReadFull(s.body, header[:]); err != nil {
			if s.ctx.Err() != nil {
				return LogEntry{}, s.ctx.Err()
			}
			return LogEntry{}, err
		}
		if header[0] != 1 && header[0] != 2 || header[1] != 0 || header[2] != 0 || header[3] != 0 {
			return LogEntry{}, ErrLogFrame
		}
		frameLength := binary.BigEndian.Uint32(header[4:])
		if frameLength > uint32(len(s.buffer)) {
			return LogEntry{}, ErrLogFrame
		}
		length := int(frameLength)
		if s.read > maxLogSession-len(header)-length {
			return LogEntry{}, ErrLogLimit
		}
		s.read += len(header) + length
		if length == 0 {
			continue
		}
		if _, err := io.ReadFull(s.body, s.buffer[:length]); err != nil {
			if s.ctx.Err() != nil {
				return LogEntry{}, s.ctx.Err()
			}
			return LogEntry{}, err
		}
		if err := s.ctx.Err(); err != nil {
			return LogEntry{}, err
		}
		stream := "stdout"
		if header[0] == 2 {
			stream = "stderr"
		}
		return LogEntry{Stream: stream, Message: string(s.buffer[:length])}, nil
	}
}

func (s *logStream) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		s.closeErr = s.body.Close()
	})
	return s.closeErr
}
