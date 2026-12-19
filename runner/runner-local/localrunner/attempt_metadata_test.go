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

func TestService_persists_attempt_termination_and_provider_observation_in_latest_view(t *testing.T) {
	runDir := testRunDir(t.TempDir(), "attempt-metadata")
	resolvedModel := "provider/resolved-model"
	timingBase := time.Now().UTC().Add(time.Second)
	limit, observed, overshoot := int64(100), int64(104), int64(4)
	executor := &attemptScriptExecutor{results: []store.InstanceResult{{
		FinalState: domain.InstanceStateSucceeded, Usage: &usage.Metrics{InputTokens: &observed}, UsageSources: usage.FieldSources{InputTokens: usage.SourceFinalTelemetry},
		Termination:           &store.AgentTermination{Kind: store.AgentTerminationObservedLimit, LimitField: store.AgentLimitInputTokens, Limit: &limit, Observed: &observed, Overshoot: &overshoot, ObservedAt: time.Unix(200, 0).UTC(), StopEnforced: true},
		ResolvedProviderModel: &resolvedModel, ResolvedProviderModelSource: store.ProviderModelSourceResponse, ResolvedContainerPlatform: "linux/arm64",
		ProvisionedAt: timePointer(timingBase), AgentStartedAt: timePointer(timingBase.Add(time.Second)), AgentEndedAt: timePointer(timingBase.Add(3 * time.Second)), TestStartedAt: timePointer(timingBase.Add(3 * time.Second)), TestEndedAt: timePointer(timingBase.Add(5 * time.Second)),
	}}}
	service, err := NewService(Config{Executor: executor, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	run, err := service.SubmitRun(context.Background(), freshSubmitInput("run_attempt_metadata", "metadata", validBundle(), runDir))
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
	if len(records) != 1 || records[0].Termination == nil || records[0].ResolvedProviderModel == nil || *records[0].ResolvedProviderModel != resolvedModel || records[0].ResolvedProviderModelSource != store.ProviderModelSourceResponse || records[0].ResolvedContainerPlatform != "linux/arm64" || records[0].Usage.InputTokens.Source != usage.SourceFinalTelemetry {
		t.Fatalf("attempt metadata lost: %+v", records)
	}
	body, err := os.ReadFile(runfs.InstanceResultPath(runDir, run.RunID+"-inst-0001"))
	if err != nil {
		t.Fatalf("read latest result: %v", err)
	}
	var latest struct {
		Termination               *store.AgentTermination `json:"termination"`
		ResolvedProviderModel     *string                 `json:"resolved_provider_model"`
		ResolvedContainerPlatform string                  `json:"resolved_container_platform"`
	}
	if err := json.Unmarshal(body, &latest); err != nil {
		t.Fatalf("decode latest result: %v", err)
	}
	if latest.Termination == nil || latest.ResolvedProviderModel == nil || *latest.ResolvedProviderModel != resolvedModel || latest.ResolvedContainerPlatform != "linux/arm64" {
		t.Fatalf("latest view metadata lost: %+v", latest)
	}
	summary := readResultsSummary(t, runDir)
	if summary.AllAttempts.Timings.Agent.TotalMS == nil || *summary.AllAttempts.Timings.Agent.TotalMS != 2_000 || summary.AllAttempts.Timings.Grader.TotalMS == nil || *summary.AllAttempts.Timings.Grader.TotalMS != 2_000 {
		t.Fatalf("all-attempt timing totals missing: %+v", summary.AllAttempts.Timings)
	}
}

func TestService_attempt_usage_uses_fieldwise_trajectory_final_live_precedence(t *testing.T) {
	runDir := testRunDir(t.TempDir(), "partial-telemetry")
	service, err := NewService(Config{Executor: partialTelemetryExecutor{runDir: runDir}, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	run, err := service.SubmitRun(context.Background(), freshSubmitInput("run_partial_telemetry", "telemetry", validBundle(), runDir))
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
	attempt := readAttemptRecords(t, runDir, run.RunID+"-inst-0001")[0]
	if attempt.Usage.InputTokens.Value == nil || *attempt.Usage.InputTokens.Value != 100 || attempt.Usage.InputTokens.Source != usage.SourceTrajectory {
		t.Fatalf("trajectory input precedence lost: %+v", attempt.Usage.InputTokens)
	}
	if attempt.Usage.OutputTokens.Value == nil || *attempt.Usage.OutputTokens.Value != 10 || attempt.Usage.OutputTokens.Source != usage.SourceFinalTelemetry {
		t.Fatalf("final output fallback lost: %+v", attempt.Usage.OutputTokens)
	}
	if attempt.Usage.CachedInputTokens.Value == nil || *attempt.Usage.CachedInputTokens.Value != 40 || attempt.Usage.CachedInputTokens.Source != usage.SourceLiveTelemetry {
		t.Fatalf("live cached fallback lost: %+v", attempt.Usage.CachedInputTokens)
	}
	if attempt.Usage.ReasoningOutputTokens.Value == nil || *attempt.Usage.ReasoningOutputTokens.Value != 5 || attempt.Usage.TotalTokens.Value == nil || *attempt.Usage.TotalTokens.Value != 110 || attempt.Usage.TotalTokens.Source != usage.SourceMixed {
		t.Fatalf("reasoning/total accounting mismatch: %+v", attempt.Usage)
	}
	summary := readResultsSummary(t, runDir)
	if summary.AllAttempts.TotalTokens.Value == nil || *summary.AllAttempts.TotalTokens.Value != 110 || summary.AllAttempts.TotalTokens.KnownAttempts != 1 {
		t.Fatalf("all-attempt total missing: %+v", summary.AllAttempts.TotalTokens)
	}
}
