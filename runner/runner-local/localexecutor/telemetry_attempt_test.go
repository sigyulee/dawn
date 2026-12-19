package localexecutor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func TestRetryResetsTelemetryBeforeEarlyProvisioningFailure(t *testing.T) {
	runDir := t.TempDir()
	root := runfs.InstanceDir(runDir, "instance")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	old := []byte("{\"status\":\"final\",\"tokens\":{\"input_tokens\":100}}")
	path := filepath.Join(root, telemetry.Filename)
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(200, 0).UTC()
	executor := &Executor{runDirs: map[string]string{"run": runDir}}
	_, _, err := executor.ExecuteInstance(context.Background(), store.Run{RunID: "run"}, store.Instance{InstanceID: "instance", UpdatedAt: at}, func(domain.InstanceState) error { return nil }, func(string) error { return nil })
	if err == nil {
		t.Fatal("fixture expected invalid case before Docker/bootstrap")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot telemetry.Snapshot
	if err := json.Unmarshal(body, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Status != telemetry.StatusUnavailable || snapshot.Tokens.InputTokens != nil || !snapshot.AttemptStartedAt.Equal(at) {
		t.Fatalf("previous attempt still visible: %s", body)
	}
	previous, err := filepath.Glob(filepath.Join(root, "telemetry-previous-*.json"))
	if err != nil || len(previous) != 1 {
		t.Fatalf("previous telemetry not retained: %v", err)
	}
	body, err = os.ReadFile(previous[0])
	if err != nil || string(body) != string(old) {
		t.Fatal("previous telemetry content lost")
	}
}

func TestExecuteAttempt_scopes_telemetry_to_claimed_attempt(t *testing.T) {
	// Given
	runDir := t.TempDir()
	startedAt := time.Unix(300, 0).UTC()
	executor := &Executor{runDirs: map[string]string{"run": runDir}}

	// When
	_, _, err := executor.ExecuteAttempt(
		context.Background(),
		store.Run{RunID: "run"},
		store.Instance{InstanceID: "instance"},
		engine.AttemptExecution{AttemptID: "att_1", StartedAt: startedAt},
		func(domain.InstanceState) error { return nil },
		func(string) error { return nil },
	)

	// Then
	if err == nil {
		t.Fatal("fixture expected invalid case before Docker/bootstrap")
	}
	body, readErr := os.ReadFile(filepath.Join(runfs.AttemptDir(runDir, "instance", "att_1"), telemetry.Filename))
	if readErr != nil {
		t.Fatalf("read attempt telemetry: %v", readErr)
	}
	var snapshot telemetry.Snapshot
	if err := json.Unmarshal(body, &snapshot); err != nil {
		t.Fatalf("decode attempt telemetry: %v", err)
	}
	if !snapshot.AttemptStartedAt.Equal(startedAt) {
		t.Fatalf("attempt start mismatch: %+v", snapshot)
	}
	if _, statErr := os.Stat(filepath.Join(runfs.InstanceDir(runDir, "instance"), telemetry.Filename)); !os.IsNotExist(statErr) {
		t.Fatalf("attempt telemetry leaked into legacy latest path: %v", statErr)
	}
}
