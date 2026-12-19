package localrunner

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/usage"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func TestService_persists_and_totals_every_infra_retry_attempt(t *testing.T) {
	runDir := testRunDir(t.TempDir(), "attempt-retry")
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.RetryCount = 1
	executor := &attemptScriptExecutor{results: []store.InstanceResult{
		{FinalState: domain.InstanceStateInfraFailed, Usage: &usage.Metrics{InputTokens: int64Ptr(100), OutputTokens: int64Ptr(10)}},
		{FinalState: domain.InstanceStateSucceeded, Usage: &usage.Metrics{InputTokens: int64Ptr(50), OutputTokens: int64Ptr(5)}},
	}}
	service, err := NewService(Config{Executor: executor, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	run, err := service.SubmitRun(context.Background(), freshSubmitInput("run_attempt_retry", "retry", bundle, runDir))
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	service.Start(ctx)
	defer shutdownAttemptTestService(service)
	if _, err := service.WaitForTerminalRun(ctx, run.RunID, 5*time.Millisecond); err != nil {
		t.Fatalf("wait for run: %v", err)
	}
	records := readAttemptRecords(t, runDir, run.RunID+"-inst-0001")
	if len(records) != 2 || records[0].AttemptID == records[1].AttemptID {
		t.Fatalf("expected two distinct attempt records, got %+v", records)
	}
	summary := readResultsSummary(t, runDir)
	if summary.Usage.InputTokens != 50 {
		t.Fatalf("legacy final usage changed: %+v", summary.Usage)
	}
	if summary.AllAttempts.CurrentAttempts != 2 || summary.AllAttempts.InputTokens.Value == nil || *summary.AllAttempts.InputTokens.Value != 150 || summary.AllAttempts.InputTokens.KnownAttempts != 2 || summary.AllAttempts.InputTokens.MissingAttempts != 0 {
		t.Fatalf("all-attempt input accounting mismatch: %+v", summary.AllAttempts)
	}
}

func TestService_flushes_started_attempt_usage_when_run_is_canceled(t *testing.T) {
	runDir := testRunDir(t.TempDir(), "attempt-cancel")
	executor := &attemptScriptExecutor{started: make(chan struct{}, 1)}
	runStore := store.NewMemoryStore()
	service, err := NewService(Config{RunStore: runStore, Executor: executor, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	run, err := service.SubmitRun(context.Background(), freshSubmitInput("run_attempt_cancel", "cancel", validBundle(), runDir))
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	service.Start(ctx)
	defer shutdownAttemptTestService(service)
	select {
	case <-executor.started:
	case <-ctx.Done():
		t.Fatal("executor did not start")
	}
	attempts, err := runStore.ListInstanceAttempts(ctx, run.RunID+"-inst-0001")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("list active attempt: %+v %v", attempts, err)
	}
	liveBody, err := os.ReadFile(runfs.AttemptLivePath(runDir, run.RunID+"-inst-0001", attempts[0].AttemptID))
	if err != nil {
		t.Fatalf("read live attempt snapshot: %v", err)
	}
	var live store.AttemptLiveRecord
	if err := json.Unmarshal(liveBody, &live); err != nil {
		t.Fatalf("decode live attempt snapshot: %v", err)
	}
	if live.AttemptID != attempts[0].AttemptID || live.ResolvedImage == "" || live.StartedAt.IsZero() {
		t.Fatalf("live attempt identity/image missing: %+v", live)
	}
	if _, err := service.(Lifecycle).CancelRun(ctx, run.RunID); err != nil {
		t.Fatalf("cancel run: %v", err)
	}
	if _, err := service.WaitForTerminalRun(ctx, run.RunID, 5*time.Millisecond); err != nil {
		t.Fatalf("wait for canceled run: %v", err)
	}
	records := readAttemptRecords(t, runDir, run.RunID+"-inst-0001")
	if len(records) != 1 || records[0].Result.FinalState != domain.InstanceStateCanceled || records[0].Usage.InputTokens.Value == nil || *records[0].Usage.InputTokens.Value != 70 {
		t.Fatalf("canceled attempt not flushed exactly once with usage: %+v", records)
	}
}
