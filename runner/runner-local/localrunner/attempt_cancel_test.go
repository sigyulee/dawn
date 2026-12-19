package localrunner

import (
	"context"
	"errors"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/usage"
)

type startedAttempt struct {
	InstanceID string
	AttemptID  string
}

type multiCancelExecutor struct {
	started chan startedAttempt
}

func (e multiCancelExecutor) ExecuteInstance(_ context.Context, _ store.Run, _ store.Instance, _ func(domain.InstanceState) error, _ func(string) error) (store.InstanceResult, []store.Artifact, error) {
	return store.InstanceResult{}, nil, errors.New("legacy executor path used")
}

func (e multiCancelExecutor) ExecuteAttempt(ctx context.Context, _ store.Run, instance store.Instance, attempt engine.AttemptExecution, _ func(domain.InstanceState) error, _ func(string) error) (store.InstanceResult, []store.Artifact, error) {
	e.started <- startedAttempt{InstanceID: instance.InstanceID, AttemptID: attempt.AttemptID}
	<-ctx.Done()
	return store.InstanceResult{Usage: &usage.Metrics{InputTokens: int64Ptr(11)}}, nil, ctx.Err()
}

func TestService_run_cancel_flushes_all_started_attempts_and_stops_queued_work(t *testing.T) {
	// Given
	runDir := testRunDir(t.TempDir(), "multi-cancel")
	executor := multiCancelExecutor{started: make(chan startedAttempt, 2)}
	config := defaultEngineConfig()
	config.WorkerCount = 2
	bundle := validBundleWithCases("one", "two", "queued")
	bundle.ResolvedSnapshot.Execution.MaxConcurrency = 2
	service, err := NewService(Config{Executor: executor, EngineConfig: config})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	run, err := service.SubmitRun(context.Background(), freshSubmitInput("run_multi_cancel", "cancel", bundle, runDir))
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	service.Start(ctx)
	defer shutdownAttemptTestService(service)
	started := make([]startedAttempt, 0, 2)
	for len(started) < 2 {
		select {
		case item := <-executor.started:
			started = append(started, item)
		case <-ctx.Done():
			t.Fatal("two attempts did not start")
		}
	}

	// When
	if _, err := service.(Lifecycle).CancelRun(ctx, run.RunID); err != nil {
		t.Fatalf("cancel run: %v", err)
	}
	finalRun, err := service.WaitForTerminalRun(ctx, run.RunID, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("wait for run: %v", err)
	}

	// Then
	if finalRun.State != domain.RunStateCanceled || finalRun.Counts.Canceled != 3 {
		t.Fatalf("cancel state/counts mismatch: %+v", finalRun)
	}
	for _, item := range started {
		records := readAttemptRecords(t, runDir, item.InstanceID)
		if len(records) != 1 || records[0].AttemptID != item.AttemptID || records[0].Result.FinalState != domain.InstanceStateCanceled {
			t.Fatalf("started attempt not flushed once: item=%+v records=%+v", item, records)
		}
	}
	queuedRecords, err := loadInstanceAttemptRecords(runDir, run.RunID, run.RunID+"-inst-0003")
	if err != nil {
		t.Fatalf("load queued attempt records: %v", err)
	}
	if len(queuedRecords) != 0 {
		t.Fatalf("queued work started after cancellation: %+v", queuedRecords)
	}
	summary := readResultsSummary(t, runDir)
	if summary.AllAttempts.CurrentAttempts != 2 || summary.AllAttempts.InputTokens.Value == nil || *summary.AllAttempts.InputTokens.Value != 22 {
		t.Fatalf("started cancel spend mismatch: %+v", summary.AllAttempts)
	}
}
