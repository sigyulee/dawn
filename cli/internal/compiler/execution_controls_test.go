package compiler

import (
	"path/filepath"
	"testing"

	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestCompileCarriesTypedExecutionControlsToEveryCase(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	suitePath := filepath.Join(root, "suite")
	createSuiteWithCases(t, suitePath, []string{"one", "two"})
	_, configPath := createAgentDefinitionConfig(t, root, "shell-agent", `[input]
command = ["sh", "-c", "true"]
`)
	evalPath := filepath.Join(root, "eval.toml")
	writeFile(t, evalPath, `kind = "eval_config"
name = "controls"
max_concurrency = 2
instance_timeout_seconds = 60
`)
	budget := &runbundle.AgentBudget{
		DeadlineSeconds:      45,
		ObservedInputTokens:  1_000,
		ObservedOutputTokens: 200,
		ObservedTotalTokens:  1_100,
	}

	bundle, err := Compile(CompileInput{
		SuitePath:       suitePath,
		AgentConfigPath: configPath,
		EvalPath:        evalPath,
		TargetPlatform:  platform.Target(platform.PlatformLinuxARM64),
		AgentBudget:     budget,
	})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}

	execution := bundle.ResolvedSnapshot.Execution
	if execution.TargetPlatform != platform.Target(platform.PlatformLinuxARM64) {
		t.Fatalf("execution target = %q", execution.TargetPlatform)
	}
	if execution.AgentBudget == nil || *execution.AgentBudget != *budget {
		t.Fatalf("execution budget = %#v, want %#v", execution.AgentBudget, budget)
	}
	for index, testCase := range bundle.ResolvedSnapshot.Cases {
		if testCase.TargetPlatform != execution.TargetPlatform {
			t.Fatalf("case[%d] target = %q, execution = %q", index, testCase.TargetPlatform, execution.TargetPlatform)
		}
	}
	budget.ObservedTotalTokens = 9
	if execution.AgentBudget.ObservedTotalTokens != 1_100 {
		t.Fatal("compiled budget aliases caller memory")
	}
}
