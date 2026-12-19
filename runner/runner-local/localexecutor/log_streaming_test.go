package localexecutor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/store"
)

func TestLogCapturesPersistMoreThanDiagnosticTailLimit(t *testing.T) {
	for _, role := range []string{store.ArtifactRoleAgentRuntime, store.ArtifactRoleAgentPTY} {
		t.Run(role, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "source.log")
			payload := []byte("begin\n" + strings.Repeat("complete transcript\n", 240000) + "end\n")
			if err := os.WriteFile(source, payload, 0600); err != nil {
				t.Fatal(err)
			}
			executor := &Executor{dockerBinary: writeFakeDockerBinary(t, fmt.Sprintf("#!/bin/sh\nexec cat %q\n", source))}
			logs, err := newExecutionLogs(t.TempDir(), "instance")
			if err != nil {
				t.Fatal(err)
			}
			defer logs.Close()
			if role == store.ArtifactRoleAgentRuntime {
				err = executor.captureAgentServerRuntimeLog(context.Background(), "fixture-container", logs)
			} else {
				err = executor.captureAgentServerPTYLog(context.Background(), "fixture-container", logs)
			}
			if err != nil {
				t.Fatal(err)
			}
			actual, err := os.ReadFile(artifactPathByRole(t, logs.Artifacts(), role))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(actual, payload) {
				t.Fatalf("snapshot truncated: got %d bytes, want %d", len(actual), len(payload))
			}
			sum, err := fileSHA256(artifactPathByRole(t, logs.Artifacts(), role))
			if err != nil {
				t.Fatal(err)
			}
			expected := sha256.Sum256(payload)
			if sum != hex.EncodeToString(expected[:]) {
				t.Fatal("streamed file hash did not cover complete snapshot")
			}
		})
	}
}

func TestFailedLogCapturePreservesPreviousSnapshot(t *testing.T) {
	logs, err := newExecutionLogs(t.TempDir(), "instance")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	if err := logs.Replace(store.ArtifactRoleAgentRuntime, []byte("old complete snapshot")); err != nil {
		t.Fatal(err)
	}
	executor := &Executor{dockerBinary: writeFakeDockerBinary(t, "#!/bin/sh\nprintf 'partial replacement'\nprintf 'capture failed' >&2\nexit 2\n")}
	if err := executor.captureAgentServerRuntimeLog(context.Background(), "fixture-container", logs); err == nil {
		t.Fatal("failed capture accepted")
	}
	body, err := os.ReadFile(artifactPathByRole(t, logs.Artifacts(), store.ArtifactRoleAgentRuntime))
	if err != nil || string(body) != "old complete snapshot" {
		t.Fatal("failed replacement damaged old snapshot")
	}
}

func TestEmptyPTYCapturePreservesPreviousSnapshot(t *testing.T) {
	logs, err := newExecutionLogs(t.TempDir(), "instance")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	if err := logs.Replace(store.ArtifactRoleAgentPTY, []byte("prior transcript")); err != nil {
		t.Fatal(err)
	}
	executor := &Executor{dockerBinary: writeFakeDockerBinary(t, "#!/bin/sh\nexit 0\n")}
	if err := executor.captureAgentServerPTYLog(context.Background(), "fixture-container", logs); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(artifactPathByRole(t, logs.Artifacts(), store.ArtifactRoleAgentPTY))
	if err != nil || string(body) != "prior transcript" {
		t.Fatal("empty PTY replaced existing transcript")
	}
}

func TestStreamReplacementCallbackDoesNotHoldLogMutex(t *testing.T) {
	logs, err := newExecutionLogs(t.TempDir(), "instance")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	writer, err := logs.Writer(store.ArtifactRoleAgentRuntime)
	if err != nil {
		t.Fatal(err)
	}
	err = logs.ReplaceFrom(store.ArtifactRoleAgentRuntime, func(out io.Writer) error {
		if err := logs.Step(store.ArtifactRoleAgentControl, "capture", "done", "fixture", nil); err != nil {
			return err
		}
		_, err := io.WriteString(out, "complete")
		return err
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("obsolete")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("old role descriptor remains open: %v", err)
	}
}

func TestRemoveContainerReturnsFailureAndHonorsCancellation(t *testing.T) {
	executor := &Executor{dockerBinary: writeFakeDockerBinary(t, "#!/bin/sh\nexec sleep 60\n")}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := executor.removeContainer(ctx, "fixture-container")
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("removal deadline was swallowed: %v", err)
	}
	if time.Since(started) > time.Second {
		t.Fatal("removal did not honor shorter caller deadline")
	}
}

func TestFailedCaptureStderrDiagnosticsAreBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stderr.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("diagnostic", 200000)+"last-error"), 0600); err != nil {
		t.Fatal(err)
	}
	executor := &Executor{dockerBinary: writeFakeDockerBinary(t, fmt.Sprintf("#!/bin/sh\ncat %q >&2\nexit 2\n", path))}
	logs, err := newExecutionLogs(t.TempDir(), "instance")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	err = executor.captureAgentServerRuntimeLog(context.Background(), "fixture-container", logs)
	if err == nil || len(err.Error()) > 66000 || !strings.Contains(err.Error(), "last-error") {
		t.Fatal("diagnostic tail is missing or unbounded")
	}
}

func TestCaptureLogDelta_reads_only_new_bytes_and_resets_on_rotation_or_truncation(t *testing.T) {
	// Given
	logs, err := newExecutionLogs(t.TempDir(), "instance")
	if err != nil {
		t.Fatalf("new logs: %v", err)
	}
	defer logs.Close()
	source := &fakeIncrementalLogSource{identity: "file-a", payload: []byte("first")}
	cursor := logCaptureCursor{}

	// When
	if err := captureLogDelta(context.Background(), logs, store.ArtifactRoleAgentRuntime, source, &cursor); err != nil {
		t.Fatalf("initial delta: %v", err)
	}
	source.payload = append(source.payload, []byte("-second")...)
	if err := captureLogDelta(context.Background(), logs, store.ArtifactRoleAgentRuntime, source, &cursor); err != nil {
		t.Fatalf("appended delta: %v", err)
	}
	source.identity = "file-b"
	source.payload = []byte("rotated")
	if err := captureLogDelta(context.Background(), logs, store.ArtifactRoleAgentRuntime, source, &cursor); err != nil {
		t.Fatalf("rotated delta: %v", err)
	}
	source.payload = []byte("x")
	if err := captureLogDelta(context.Background(), logs, store.ArtifactRoleAgentRuntime, source, &cursor); err != nil {
		t.Fatalf("truncated delta: %v", err)
	}

	// Then
	body, err := os.ReadFile(artifactPathByRole(t, logs.Artifacts(), store.ArtifactRoleAgentRuntime))
	if err != nil {
		t.Fatalf("read captured log: %v", err)
	}
	if string(body) != "x" {
		t.Fatalf("rotation/truncation did not replace snapshot: %q", body)
	}
	wantOffsets := []int64{0, 5, 0, 0}
	wantLimits := []int64{5, 7, 7, 1}
	if len(source.offsets) != len(wantOffsets) {
		t.Fatalf("capture calls: got=%v want=%v", source.offsets, wantOffsets)
	}
	for index, offset := range wantOffsets {
		if source.offsets[index] != offset || source.limits[index] != wantLimits[index] || source.limits[index] > maxLiveLogDeltaBytes {
			t.Fatalf("capture %d was not bounded/delta-only: offsets=%v limits=%v", index, source.offsets, source.limits)
		}
	}
}

func TestCaptureLogDelta_bounds_large_live_reads_and_reconstructs_exact_bytes(t *testing.T) {
	// Given
	payload := append(bytes.Repeat([]byte("a"), int(maxLiveLogDeltaBytes)), []byte("correct-suffix")...)
	logs, err := newExecutionLogs(t.TempDir(), "instance")
	if err != nil {
		t.Fatalf("new logs: %v", err)
	}
	defer logs.Close()
	source := &fakeIncrementalLogSource{identity: "large", payload: payload}
	cursor := logCaptureCursor{}

	// When
	if err := captureLogDelta(context.Background(), logs, store.ArtifactRoleAgentRuntime, source, &cursor); err != nil {
		t.Fatalf("first live delta: %v", err)
	}
	first, err := os.ReadFile(artifactPathByRole(t, logs.Artifacts(), store.ArtifactRoleAgentRuntime))
	if err != nil {
		t.Fatalf("read first live view: %v", err)
	}
	if err := captureLogDelta(context.Background(), logs, store.ArtifactRoleAgentRuntime, source, &cursor); err != nil {
		t.Fatalf("second live delta: %v", err)
	}
	complete, err := os.ReadFile(artifactPathByRole(t, logs.Artifacts(), store.ArtifactRoleAgentRuntime))
	if err != nil {
		t.Fatalf("read completed live view: %v", err)
	}

	// Then
	if int64(len(first)) != maxLiveLogDeltaBytes || !bytes.Equal(first, payload[:maxLiveLogDeltaBytes]) {
		t.Fatalf("first live read was not the exact bounded prefix: %d", len(first))
	}
	if !bytes.Equal(complete, payload) || !bytes.HasSuffix(complete, []byte("correct-suffix")) {
		t.Fatalf("delta reconstruction lost suffix or bytes: got=%d want=%d", len(complete), len(payload))
	}
	if len(source.offsets) != 2 || source.offsets[0] != 0 || source.offsets[1] != maxLiveLogDeltaBytes || source.limits[0] != maxLiveLogDeltaBytes || source.limits[1] != int64(len("correct-suffix")) {
		t.Fatalf("large capture was not offset-bounded: offsets=%v limits=%v", source.offsets, source.limits)
	}
}

type fakeIncrementalLogSource struct {
	identity string
	payload  []byte
	offsets  []int64
	limits   []int64
}

func (s *fakeIncrementalLogSource) Probe(context.Context) (logFileState, error) {
	return logFileState{Identity: s.identity, Size: int64(len(s.payload))}, nil
}

func (s *fakeIncrementalLogSource) Capture(_ context.Context, _ logFileState, offset, limit int64, output io.Writer) error {
	s.offsets = append(s.offsets, offset)
	s.limits = append(s.limits, limit)
	end := offset + limit
	if end > int64(len(s.payload)) {
		end = int64(len(s.payload))
	}
	_, err := output.Write(s.payload[offset:end])
	return err
}
