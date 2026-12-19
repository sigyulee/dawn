package localrunner

import (
	"context"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/usage"
)

func TestService_resume_preserves_source_attempts_without_double_billing(t *testing.T) {
	root := t.TempDir()
	sourceDir := testRunDir(root, "source-attempts")
	targetDir := testRunDir(root, "target-attempts")
	chainedDir := testRunDir(root, "chained-attempts")
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.RetryCount = 1
	sourceExecutor := &attemptScriptExecutor{results: []store.InstanceResult{
		{FinalState: domain.InstanceStateInfraFailed, Usage: &usage.Metrics{InputTokens: int64Ptr(100)}},
		{FinalState: domain.InstanceStateSucceeded, Usage: &usage.Metrics{InputTokens: int64Ptr(50)}},
	}}
	sourceService, err := NewService(Config{Executor: sourceExecutor, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new source service: %v", err)
	}
	sourceRun, err := sourceService.SubmitRun(context.Background(), freshSubmitInput("source_attempt_run", "source", bundle, sourceDir))
	if err != nil {
		t.Fatalf("submit source run: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sourceService.Start(ctx)
	defer shutdownAttemptTestService(sourceService)
	if _, err := sourceService.WaitForTerminalRun(ctx, sourceRun.RunID, 5*time.Millisecond); err != nil {
		t.Fatalf("wait for source run: %v", err)
	}
	targetService, err := NewService(Config{Executor: fakeExecutor{onExecute: func() { t.Error("carried instance executed") }}, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new target service: %v", err)
	}
	targetRun, err := targetService.SubmitRun(ctx, resumeSubmitInput("target_attempt_run", "target", bundle, targetDir, sourceDir, runnerapi.ResumeModeResume, runnerapi.ResumeBundlePolicyExact))
	if err != nil {
		t.Fatalf("submit resumed run: %v", err)
	}
	if _, err := targetService.WaitForTerminalRun(ctx, targetRun.RunID, 5*time.Millisecond); err != nil {
		t.Fatalf("wait for target run: %v", err)
	}
	records := readAttemptRecords(t, targetDir, targetRun.RunID+"-inst-0001")
	if len(records) != 2 {
		t.Fatalf("source attempt history not preserved: %+v", records)
	}
	for _, record := range records {
		if record.Source.Kind != store.AttemptWorkCarried || record.Source.RunID != sourceRun.RunID || record.Source.InstanceID != sourceRun.RunID+"-inst-0001" || record.Source.AttemptID == "" {
			t.Fatalf("carried source identity missing: %+v", record.Source)
		}
	}
	summary := readResultsSummary(t, targetDir)
	if summary.AllAttempts.CurrentAttempts != 0 || summary.AllAttempts.CarriedAttempts != 2 || summary.AllAttempts.InputTokens.Value != nil {
		t.Fatalf("carried usage was double billed as current work: %+v", summary.AllAttempts)
	}

	chainedService, err := NewService(Config{Executor: fakeExecutor{onExecute: func() { t.Error("chained carried instance executed") }}, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new chained service: %v", err)
	}
	chainedRun, err := chainedService.SubmitRun(ctx, resumeSubmitInput("chained_attempt_run", "chained", bundle, chainedDir, targetDir, runnerapi.ResumeModeResume, runnerapi.ResumeBundlePolicyAllowMismatch))
	if err != nil {
		t.Fatalf("submit chained resumed run: %v", err)
	}
	if _, err := chainedService.WaitForTerminalRun(ctx, chainedRun.RunID, 5*time.Millisecond); err != nil {
		t.Fatalf("wait for chained resumed run: %v", err)
	}
	chainedRecords := readAttemptRecords(t, chainedDir, chainedRun.RunID+"-inst-0001")
	if len(chainedRecords) != 2 {
		t.Fatalf("chained source attempt history not preserved: %+v", chainedRecords)
	}
	for _, record := range chainedRecords {
		if record.Source.Kind != store.AttemptWorkCarried || record.Source.RunID != sourceRun.RunID || record.Source.InstanceID != sourceRun.RunID+"-inst-0001" || record.Source.RunID == chainedRun.RunID || record.Source.InstanceID == chainedRun.RunID+"-inst-0001" {
			t.Fatalf("chained resume lost original source identity: target=%s/%s source=%+v", chainedRun.RunID, chainedRun.RunID+"-inst-0001", record.Source)
		}
	}
	chainedSummary := readResultsSummary(t, chainedDir)
	if chainedSummary.AllAttempts.CurrentAttempts != 0 || chainedSummary.AllAttempts.CarriedAttempts != 2 || chainedSummary.AllAttempts.InputTokens.Value != nil {
		t.Fatalf("chained carried usage was double billed as current work: %+v", chainedSummary.AllAttempts)
	}
}
