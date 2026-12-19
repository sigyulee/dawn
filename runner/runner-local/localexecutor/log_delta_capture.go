package localexecutor

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"dawn.local/dawn/runner/runner-core/store"
)

const maxLiveLogDeltaBytes int64 = 4 << 20

type logFileState struct {
	Identity string
	Path     string
	Size     int64
}

type incrementalLogSource interface {
	Probe(context.Context) (logFileState, error)
	Capture(context.Context, logFileState, int64, int64, io.Writer) error
}

type logCaptureCursor struct {
	Identity string
	Offset   int64
}

func captureLogDelta(ctx context.Context, logs *executionLogs, role string, source incrementalLogSource, cursor *logCaptureCursor) error {
	if logs == nil || source == nil || cursor == nil {
		return fmt.Errorf("logs, source, and cursor are required")
	}
	state, err := source.Probe(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(state.Identity) == "" || state.Size < 0 {
		return fmt.Errorf("invalid remote log state")
	}
	reset := cursor.Identity != state.Identity || state.Size < cursor.Offset
	offset := cursor.Offset
	if reset {
		offset = 0
	}
	if state.Size == offset {
		cursor.Identity = state.Identity
		cursor.Offset = offset
		return nil
	}
	want := state.Size - offset
	if want > maxLiveLogDeltaBytes {
		want = maxLiveLogDeltaBytes
	}
	count := int64(0)
	capture := func(output io.Writer) error {
		writer := &countingWriter{writer: output}
		if err := source.Capture(ctx, state, offset, want, writer); err != nil {
			return err
		}
		count = writer.written
		return nil
	}
	if reset {
		err = logs.ReplaceFrom(role, capture, true)
	} else {
		err = logs.AppendFrom(role, capture)
	}
	if err != nil {
		return err
	}
	if count <= 0 || count > want {
		return fmt.Errorf("remote log delta bytes=%d, expected 1..%d", count, want)
	}
	cursor.Identity = state.Identity
	cursor.Offset = offset + count
	return nil
}

type countingWriter struct {
	writer  io.Writer
	written int64
}

func (w *countingWriter) Write(payload []byte) (int, error) {
	written, err := w.writer.Write(payload)
	w.written += int64(written)
	return written, err
}

type dockerLogSource struct {
	executor    *Executor
	containerID string
	pathScript  string
}

func (s dockerLogSource) Probe(ctx context.Context) (logFileState, error) {
	probeScript := s.pathScript + `; [ -n "$path" ] || exit 0; stat -c '%i %s' "$path"; printf '\n%s\n' "$path"`
	output, err := s.executor.runDocker(ctx, "exec", s.containerID, "sh", "-lc", probeScript)
	if err != nil {
		return logFileState{}, err
	}
	lines := strings.SplitN(strings.TrimSpace(output), "\n", 2)
	if len(lines) != 2 {
		return logFileState{}, fmt.Errorf("invalid remote log probe response")
	}
	fields := strings.Fields(lines[0])
	if len(fields) != 2 {
		return logFileState{}, fmt.Errorf("invalid remote log stat response")
	}
	size, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || size < 0 {
		return logFileState{}, fmt.Errorf("invalid remote log size %q", fields[1])
	}
	path := strings.TrimSpace(lines[1])
	if path == "" {
		return logFileState{}, fmt.Errorf("remote log path is empty")
	}
	return logFileState{Identity: fields[0] + "\x00" + path, Path: path, Size: size}, nil
}

func (s dockerLogSource) Capture(ctx context.Context, state logFileState, offset, limit int64, output io.Writer) error {
	script := `path=$1; inode=$2; offset=$3; limit=$4; [ "$(stat -c %i "$path")" = "$inode" ] || exit 75; tail -c +$((offset + 1)) "$path" | head -c "$limit"`
	inode := strings.SplitN(state.Identity, "\x00", 2)[0]
	return s.executor.streamDockerSnapshot(ctx, output, "exec", s.containerID, "sh", "-lc", script, "dawn-log-delta", state.Path, inode, strconv.FormatInt(offset, 10), strconv.FormatInt(limit, 10))
}

func (e *Executor) captureAgentServerRuntimeLogDelta(ctx context.Context, containerID string, logs *executionLogs, cursor *logCaptureCursor) error {
	captureCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	source := dockerLogSource{executor: e, containerID: containerID, pathScript: `path=` + agentServerRuntimeLogPath}
	return captureLogDelta(captureCtx, logs, store.ArtifactRoleAgentRuntime, source, cursor)
}

func (e *Executor) captureAgentServerPTYLogDelta(ctx context.Context, containerID string, logs *executionLogs, cursor *logCaptureCursor) error {
	captureCtx, cancel := context.WithTimeout(ctx, defaultPTYCaptureTimeout)
	defer cancel()
	source := dockerLogSource{executor: e, containerID: containerID, pathScript: `path=$(ls -1t /tmp/dawn/state/runs/*/artifacts/pty.log 2>/dev/null | head -n 1)`}
	return captureLogDelta(captureCtx, logs, store.ArtifactRoleAgentPTY, source, cursor)
}
