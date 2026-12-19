package app

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/scaffold"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func newControlSuite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "suite")
	if err := scaffold.InitSuite(path, "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := scaffold.InitCase(path, "entry"); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUsageDocumentsSelectionPlatformBudgetAndCleanControls(t *testing.T) {
	var output bytes.Buffer
	New(&output, &output).printUsage()
	usage := output.String()
	for _, flag := range []string{"--selection", "--set", "--target-platform", "--agent-deadline-seconds", "--observed-input-tokens", "--observed-output-tokens", "--observed-total-tokens", "--execution-profile", "--codex-version"} {
		if !strings.Contains(usage, flag) {
			t.Fatalf("usage omitted %s", flag)
		}
	}
}

func TestRunCarriesTargetBudgetProfileAndVersionThroughNormalBoundary(t *testing.T) {
	captured := captureRunEngine(t)
	root := t.TempDir()
	suite := newControlSuite(t)
	agent, err := filepath.Abs("../../../configs/example-agent-configs/codex-default")
	if err != nil {
		t.Fatal(err)
	}
	evaluation, err := filepath.Abs("../../../configs/example-eval-configs/default.toml")
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	err = New(&output, &output).Run(context.Background(), []string{
		"run", "--suite", suite, "--agent-config", agent, "--eval", evaluation,
		"--agent-server-binary", "fixture-agent-server", "--output", filepath.Join(root, "run"),
		"--target-platform", "linux/arm64",
		"--agent-deadline-seconds", "45",
		"--observed-input-tokens", "1000",
		"--observed-output-tokens", "200",
		"--observed-total-tokens", "1100",
		"--execution-profile", "ordinary", "--codex-version", "0.154.0",
	})
	if err != nil {
		t.Fatal(err)
	}

	execution := captured.source.submitInput.Bundle.ResolvedSnapshot.Execution
	wantTarget := platform.Target(platform.PlatformLinuxARM64)
	if execution.TargetPlatform != wantTarget || captured.executor.TargetPlatform != wantTarget {
		t.Fatalf("target bundle=%q executor=%q", execution.TargetPlatform, captured.executor.TargetPlatform)
	}
	wantBudget := runbundle.AgentBudget{DeadlineSeconds: 45, ObservedInputTokens: 1000, ObservedOutputTokens: 200, ObservedTotalTokens: 1100}
	if execution.AgentBudget == nil || *execution.AgentBudget != wantBudget {
		t.Fatalf("budget = %#v", execution.AgentBudget)
	}
	input := captured.source.submitInput.Bundle.ResolvedSnapshot.Agent.Config.Input
	if input["execution_profile"] != "ordinary" || input["codex_version"] != "0.154.0" {
		t.Fatalf("Codex controls = %#v", input)
	}
}

func TestRunCleanProfileRejectsActualCustomBindBeforeExecutor(t *testing.T) {
	captured := captureRunEngine(t)
	root := t.TempDir()
	suite := newControlSuite(t)
	agent, _ := filepath.Abs("../../../configs/example-agent-configs/codex-default")
	evaluation, _ := filepath.Abs("../../../configs/example-eval-configs/default.toml")
	var output bytes.Buffer
	err := New(&output, &output).Run(context.Background(), []string{
		"run", "--suite", suite, "--agent-config", agent, "--eval", evaluation,
		"--agent-server-binary", "fixture-agent-server", "--output", filepath.Join(root, "run"),
		"--execution-profile", "clean", "--codex-version", "0.154.0",
		"--auth-mode", "auth_json", "--auth-file-path", filepath.Join(root, "auth.json"),
		"--agent-bind", filepath.Join(root, "host") + "=/workspace/custom",
	})
	if err == nil || !strings.Contains(err.Error(), "requires zero custom agent binds") {
		t.Fatalf("clean custom bind error = %v", err)
	}
	if captured.services != 0 {
		t.Fatal("clean custom bind reached executor/service construction")
	}
}

func TestExactResumeRejectsExplicitBundleControlOverride(t *testing.T) {
	err := validateExactResumeControlOverrides(runSourceModeResumeExact, map[string]bool{"target-platform": true})
	if err == nil || !strings.Contains(err.Error(), "current --suite, --agent-config, and --eval") {
		t.Fatalf("exact resume override error = %v", err)
	}
	if err := validateExactResumeControlOverrides(runSourceModeResumeExact, nil); err != nil {
		t.Fatalf("unmodified exact resume error = %v", err)
	}
}
