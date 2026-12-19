package localrunner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func TestService_timeout_flushes_each_retried_attempt_once(t *testing.T) {
	runDir := testRunDir(t.TempDir(), "attempt-timeout")
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.InstanceTimeoutSecond = 1
	bundle.ResolvedSnapshot.Execution.RetryCount = 1
	service, err := NewService(Config{Executor: &attemptScriptExecutor{}, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	run, err := service.SubmitRun(context.Background(), freshSubmitInput("run_attempt_timeout", "timeout", bundle, runDir))
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	service.Start(ctx)
	defer shutdownAttemptTestService(service)
	finalRun, err := service.WaitForTerminalRun(ctx, run.RunID, 5*time.Millisecond)
	if err != nil || finalRun.State != domain.RunStateFailed {
		t.Fatalf("timeout run: state=%s err=%v", finalRun.State, err)
	}
	records := readAttemptRecords(t, runDir, run.RunID+"-inst-0001")
	if len(records) != 2 {
		t.Fatalf("timeout attempts not flushed once each: %+v", records)
	}
	seen := map[string]struct{}{}
	for _, record := range records {
		if record.Result.ErrorCode != "INSTANCE_TIMEOUT" {
			t.Fatalf("timeout error classification lost: %+v", record.Result)
		}
		if _, duplicate := seen[record.AttemptID]; duplicate {
			t.Fatalf("duplicate attempt record: %s", record.AttemptID)
		}
		seen[record.AttemptID] = struct{}{}
	}
	summary := readResultsSummary(t, runDir)
	if summary.AllAttempts.InputTokens.Value == nil || *summary.AllAttempts.InputTokens.Value != 140 {
		t.Fatalf("timeout retry spend missing: %+v", summary.AllAttempts)
	}
}

func TestLoadInstanceAttemptRecords_rejects_oversized_record_with_typed_error(t *testing.T) {
	runDir := t.TempDir()
	path := runfs.AttemptResultPath(runDir, "instance", "attempt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create attempt dir: %v", err)
	}
	if err := os.WriteFile(path, make([]byte, maxAttemptRecordBytes+1), 0o600); err != nil {
		t.Fatalf("write oversized attempt: %v", err)
	}
	_, err := loadInstanceAttemptRecords(runDir, "run", "instance")
	var readErr *AttemptRecordReadError
	if !errors.As(err, &readErr) || readErr.Kind != AttemptRecordReadTooLarge {
		t.Fatalf("expected typed oversized error, got %T %v", err, err)
	}
}
