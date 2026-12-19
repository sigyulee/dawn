//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/runresults"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/testfixture"
	"dawn.local/dawn/runner/runner-local/localexecutor"
	"dawn.local/dawn/runner/runner-local/localrunner"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func TestRunnerLocalWithFakeAgentServer(t *testing.T) {
	ensureIntegrationEnv(t)
	ensureFakeImageBuilt(t)
	agentServerBinary := ensureFakeAgentServerBinaryBuilt(t)

	runDir := filepath.Join(t.TempDir(), "run")
	executor, err := localexecutor.New(localexecutor.Config{
		AgentServerBinary: agentServerBinary,
		AgentPollInterval: 250 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new executor: %v", err)
	}
	svc, err := localrunner.NewService(localrunner.Config{
		Executor: executor,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	svc.Start(ctx)

	run, err := svc.SubmitRun(context.Background(), runnerapi.SubmitInput{
		RunID:         "run_fake_success",
		OutputDir:     runDir,
		ProjectID:     "proj_local",
		CreatedByUser: "user_local",
		Name:          "local-fake-success",
		Bundle:        bundleWithCaseImage(bundleWithFakeEval(buildBundleWithAgent("fake local run [FAKE_RUN_MS=120]", testfixture.MinimalAgent())), fakeImageTag),
	})
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}
	finalRun, err := svc.WaitForTerminalRun(ctx, run.RunID, 150*time.Millisecond)
	if err != nil {
		t.Fatalf("wait for run: %v", err)
	}
	if finalRun.State != "completed" {
		t.Fatalf("expected completed run, got %s", finalRun.State)
	}

	for _, full := range []string{
		runfs.BundlePath(runDir),
		runfs.ManifestPath(runDir),
		runfs.ResultsPath(runDir),
		runfs.EventsPath(runDir),
		runfs.ArtifactsIndexPath(runDir),
	} {
		if _, err := os.Stat(full); err != nil {
			t.Fatalf("expected %s: %v", full, err)
		}
	}
	resultsPath := runfs.ResultsPath(runDir)
	raw, err := os.ReadFile(resultsPath)
	if err != nil {
		t.Fatalf("read results.json: %v", err)
	}
	var summary runresults.Summary
	if err := json.Unmarshal(raw, &summary); err != nil {
		t.Fatalf("unmarshal results.json: %v", err)
	}
	if summary.Status.Succeeded.Count != 1 || summary.Status.Succeeded.Percentage != 100 {
		t.Fatalf("unexpected succeeded summary: %+v", summary.Status.Succeeded)
	}
	if summary.Usage.InputTokens != 12 || summary.Usage.OutputTokens != 5 || summary.Usage.ToolCalls != 1 {
		t.Fatalf("unexpected usage summary: %+v", summary.Usage)
	}
	artifactsIndexPath := runfs.ArtifactsIndexPath(runDir)
	artifactsRaw, err := os.ReadFile(artifactsIndexPath)
	if err != nil {
		t.Fatalf("read artifacts metadata: %v", err)
	}
	var artifacts []store.Artifact
	if err := json.Unmarshal(artifactsRaw, &artifacts); err != nil {
		t.Fatalf("unmarshal artifacts metadata: %v", err)
	}
	foundTrajectory := false
	for _, artifact := range artifacts {
		if artifact.Role == store.ArtifactRoleTrajectory {
			foundTrajectory = true
			break
		}
	}
	if !foundTrajectory {
		t.Fatalf("expected trajectory artifact metadata in %s", artifactsIndexPath)
	}
}

func TestRunnerLocalAgentDeadlineStopsAgentThenGradesRetainedWorkspace(t *testing.T) {
	// Given
	ensureIntegrationEnv(t)
	ensureFakeImageBuilt(t)
	agentServerBinary := ensureFakeAgentServerBinaryBuilt(t)
	runDir := filepath.Join(t.TempDir(), "deadline-run")
	executor, err := localexecutor.New(localexecutor.Config{AgentServerBinary: agentServerBinary, AgentPollInterval: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("new executor: %v", err)
	}
	service, err := localrunner.NewService(localrunner.Config{Executor: executor})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	service.Start(ctx)
	defer func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		if lifecycle, ok := service.(localrunner.Lifecycle); ok {
			_ = lifecycle.Shutdown(shutdownCtx)
		}
	}()
	bundle := bundleWithCaseImage(bundleWithFakeEval(buildBundleWithAgent("budgeted fake run [FAKE_RUN_MS=5000]", testfixture.MinimalAgent())), fakeImageTag)
	bundle.ResolvedSnapshot.Execution.AgentBudget = &runbundle.AgentBudget{DeadlineSeconds: 1}
	run, err := service.SubmitRun(context.Background(), runnerapi.SubmitInput{
		RunID:         "run_fake_deadline",
		OutputDir:     runDir,
		ProjectID:     "proj_local",
		CreatedByUser: "user_local",
		Name:          "local-fake-deadline",
		Bundle:        bundle,
	})
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}

	// When
	finalRun, err := service.WaitForTerminalRun(ctx, run.RunID, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("wait for run: %v", err)
	}

	// Then
	if finalRun.State != "completed" {
		t.Fatalf("grader result was not retained after agent deadline: %s", finalRun.State)
	}
	attemptsDir := runfs.AttemptsDir(runDir, run.RunID+"-inst-0001")
	entries, err := os.ReadDir(attemptsDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("attempt directory mismatch: entries=%d err=%v", len(entries), err)
	}
	attemptBody, err := os.ReadFile(runfs.AttemptResultPath(runDir, run.RunID+"-inst-0001", entries[0].Name()))
	if err != nil {
		t.Fatalf("read attempt record: %v", err)
	}
	var attempt store.AttemptRecord
	if err := json.Unmarshal(attemptBody, &attempt); err != nil {
		t.Fatalf("decode attempt record: %v", err)
	}
	if attempt.Termination == nil || attempt.Termination.Kind != store.AgentTerminationDeadline || !attempt.Termination.StopEnforced || attempt.Result.FinalState != "succeeded" {
		t.Fatalf("deadline/grader metadata mismatch: %+v", attempt)
	}
	if attempt.Timing.Agent.DurationMS == nil || attempt.Timing.Grader.DurationMS == nil || attempt.ResolvedImage == "" || attempt.ResolvedContainerPlatform == "" {
		t.Fatalf("attempt timing/image coverage missing: %+v", attempt)
	}
	for _, artifact := range attempt.Artifacts {
		if artifact.StoreKey != "" && !strings.Contains(artifact.StoreKey, "/attempts/"+attempt.AttemptID+"/") {
			t.Fatalf("artifact escaped attempt directory: %+v", artifact)
		}
	}
	leftovers, err := exec.Command("docker", "ps", "-q", "--filter", "label=dawn.run_id="+run.RunID).CombinedOutput()
	if err != nil {
		t.Fatalf("inspect Docker cleanup: %v: %s", err, leftovers)
	}
	if strings.TrimSpace(string(leftovers)) != "" {
		t.Fatalf("deadline run leaked containers: %s", leftovers)
	}
}

func TestRunnerLocalWithFakeAgentServerFailure(t *testing.T) {
	ensureIntegrationEnv(t)
	ensureFakeImageBuilt(t)
	agentServerBinary := ensureFakeAgentServerBinaryBuilt(t)

	executor, err := localexecutor.New(localexecutor.Config{
		AgentServerBinary: agentServerBinary,
		AgentPollInterval: 250 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new executor: %v", err)
	}
	svc, err := localrunner.NewService(localrunner.Config{
		Executor: executor,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	svc.Start(ctx)

	run, err := svc.SubmitRun(context.Background(), runnerapi.SubmitInput{
		RunID:         "run_fake_failure",
		OutputDir:     filepath.Join(t.TempDir(), "failed-run"),
		ProjectID:     "proj_local",
		CreatedByUser: "user_local",
		Name:          "local-fake-failure",
		Bundle:        bundleWithCaseImage(bundleWithFakeEval(buildBundleWithAgent("fake local run failure [FAKE_TEST_FAIL]", testfixture.MinimalAgent())), fakeImageTag),
	})
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}
	finalRun, err := svc.WaitForTerminalRun(ctx, run.RunID, 150*time.Millisecond)
	if err != nil {
		t.Fatalf("wait for run: %v", err)
	}
	if finalRun.State != "failed" {
		t.Fatalf("expected failed run, got %s", finalRun.State)
	}
}

func TestRunnerLocalWithFakeAgentServerDryRun(t *testing.T) {
	ensureIntegrationEnv(t)
	ensureFakeImageBuilt(t)
	agentServerBinary := ensureFakeAgentServerBinaryBuilt(t)

	runDir := filepath.Join(t.TempDir(), "run")
	executor, err := localexecutor.New(localexecutor.Config{
		AgentServerBinary: agentServerBinary,
		AgentPollInterval: 250 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new executor: %v", err)
	}
	svc, err := localrunner.NewService(localrunner.Config{
		Executor: executor,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	svc.Start(ctx)

	bundle := bundleWithCaseImage(buildBundleWithAgent("fake local dry run", testfixture.MinimalAgent()), fakeImageTag)
	bundle.ResolvedSnapshot.Execution.Mode = runbundle.ExecutionModeDryRun
	run, err := svc.SubmitRun(context.Background(), runnerapi.SubmitInput{
		RunID:         "run_fake_dry_run",
		OutputDir:     runDir,
		ProjectID:     "proj_local",
		CreatedByUser: "user_local",
		Name:          "local-fake-dry-run",
		Bundle:        bundle,
	})
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}
	finalRun, err := svc.WaitForTerminalRun(ctx, run.RunID, 150*time.Millisecond)
	if err != nil {
		t.Fatalf("wait for run: %v", err)
	}
	if finalRun.State != "completed" {
		t.Fatalf("expected completed run, got %s", finalRun.State)
	}

	resultsPath := runfs.ResultsPath(runDir)
	raw, err := os.ReadFile(resultsPath)
	if err != nil {
		t.Fatalf("read results.json: %v", err)
	}
	var summary runresults.Summary
	if err := json.Unmarshal(raw, &summary); err != nil {
		t.Fatalf("unmarshal results.json: %v", err)
	}
	if summary.Status.Succeeded.Count != 1 || summary.Status.Succeeded.Percentage != 100 {
		t.Fatalf("unexpected succeeded summary: %+v", summary.Status.Succeeded)
	}
	if summary.Usage.InputTokens != 0 || summary.Usage.OutputTokens != 0 || summary.Usage.ToolCalls != 0 {
		t.Fatalf("unexpected usage summary: %+v", summary.Usage)
	}
	if summary.Usage.InstancesWithUsage != 0 || summary.Usage.InstancesWithoutUsage != 1 {
		t.Fatalf("unexpected usage coverage: %+v", summary.Usage)
	}
	if len(summary.Instances) != 1 || summary.Instances[0].FinalState != "succeeded" {
		t.Fatalf("unexpected instance summaries: %+v", summary.Instances)
	}

	metadataPath := runfs.ArtifactsIndexPath(runDir)
	metadataRaw, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("read artifacts metadata: %v", err)
	}
	var artifacts []store.Artifact
	if err := json.Unmarshal(metadataRaw, &artifacts); err != nil {
		t.Fatalf("unmarshal artifacts metadata: %v", err)
	}
	for _, artifact := range artifacts {
		switch artifact.Role {
		case store.ArtifactRoleTrajectory:
			t.Fatalf("unexpected dry-run artifact role %q in metadata", artifact.Role)
		}
	}

}
