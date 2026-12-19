package localrunner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/runresults"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-core/trajectory"
	"dawn.local/dawn/runner/runner-core/usage"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func TestResumedResultKeepsCachedTokensWithoutTelemetryFile(t *testing.T) {
	root := t.TempDir()
	sourceDir, targetDir := testRunDir(root, "source"), testRunDir(root, "target")
	measured := trajectory.ExtractUsageMetrics(trajectory.Trajectory{FinalMetrics: &trajectory.FinalMetrics{TotalPromptTokens: int64Ptr(100), TotalCompletionTokens: int64Ptr(20), TotalCachedTokens: int64Ptr(40)}})
	first, err := NewService(Config{Executor: fakeExecutor{result: store.InstanceResult{FinalState: domain.InstanceStateSucceeded, Usage: measured}}, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatal(err)
	}
	source, err := first.SubmitRun(context.Background(), freshSubmitInput("source", "source", validBundle(), sourceDir))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	first.Start(ctx)
	if _, err := first.WaitForTerminalRun(ctx, source.RunID, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	second, err := NewService(Config{Executor: fakeExecutor{onExecute: func() { t.Error("carried result executed again") }}, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatal(err)
	}
	target, err := second.SubmitRun(ctx, resumeSubmitInput("target", "target", validBundle(), targetDir, sourceDir, runnerapi.ResumeModeResume, runnerapi.ResumeBundlePolicyExact))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := second.GetRunSnapshot(ctx, target.RunID, runnerapi.SnapshotOptions{IncludeInstanceResults: true, IncludeResultsSummary: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Instances) != 1 || snapshot.Instances[0].Result == nil || snapshot.Instances[0].Result.Usage == nil || snapshot.Instances[0].Result.Usage.CachedInputTokens == nil || *snapshot.Instances[0].Result.Usage.CachedInputTokens != 40 {
		t.Fatal("cached usage did not survive resume from disk")
	}
	instanceID := snapshot.Instances[0].Instance.InstanceID
	if _, err := os.Stat(filepath.Join(runfs.InstanceDir(targetDir, instanceID), telemetry.Filename)); !os.IsNotExist(err) {
		t.Fatalf("test unexpectedly has telemetry file: %v", err)
	}
	body, err := os.ReadFile(runfs.ResultsPath(targetDir))
	if err != nil {
		t.Fatal(err)
	}
	var summary runresults.Summary
	if err := json.Unmarshal(body, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Usage.CachedInputTokens != 40 || summary.Usage.InstancesWithCachedInputTokens != 1 {
		t.Fatal("persisted resumed summary lost cached usage")
	}
	body, err = os.ReadFile(runfs.InstanceResultPath(targetDir, instanceID))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Usage *usage.Metrics `json:"usage"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if result.Usage == nil || result.Usage.CachedInputTokens == nil || *result.Usage.CachedInputTokens != 40 {
		t.Fatal("resumed result.json lost cached usage")
	}
}
