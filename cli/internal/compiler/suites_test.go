package compiler

import (
	"path/filepath"
	"testing"

	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestPrepareSuitesKeepsDuplicateCaseIDsIndependent(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "a"), filepath.Join(root, "b")
	createSuiteWithCases(t, first, []string{"same-case"})
	createSuiteWithCases(t, second, []string{"same-case"})
	inputs := []SuiteInput{{Path: first}, {Path: second}}

	prepared, err := PrepareSuites(inputs, runbundle.ExecutionModeFull, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.Cases) != 2 {
		t.Fatalf("got %d cases", len(prepared.Cases))
	}
	if prepared.Cases[0].CaseID == prepared.Cases[1].CaseID {
		t.Fatal("different suites collided")
	}
	for _, c := range prepared.Cases {
		if c.OriginalCaseID != "same-case" || c.SuiteName == "" {
			t.Fatalf("lost case provenance: %#v", c)
		}
	}
	if prepared.Cases[0].SuiteName == prepared.Cases[1].SuiteName {
		t.Fatal("same-named suites are not distinguishable")
	}
	reversed, err := PrepareSuites([]SuiteInput{inputs[1], inputs[0]}, runbundle.ExecutionModeFull, nil)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Cases[0].CaseID != reversed.Cases[1].CaseID {
		t.Fatal("case identity depends on suite order")
	}
}

func TestCompilePreparedSuitesUsesOneConcurrencyBudget(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "a"), filepath.Join(root, "b")
	createSuiteWithCases(t, first, []string{"case-a"})
	createSuiteWithCases(t, second, []string{"case-b"})
	_, agent := createAgentDefinitionConfig(t, root, "shell", "[input]\ncommand = [\"true\"]\n")
	eval := filepath.Join(root, "eval.toml")
	writeFile(t, eval, "kind = \"eval_config\"\nname = \"batch\"\nmax_concurrency = 3\nsamples_per_case = 2\ninstance_timeout_seconds = 300\n")
	prepared, err := PrepareSuites([]SuiteInput{{Path: first}, {Path: second}}, runbundle.ExecutionModeFull, nil)
	if err != nil {
		t.Fatal(err)
	}

	bundle, err := Compile(CompileInput{AgentConfigPath: agent, EvalPath: eval, PreparedSuites: &prepared})
	if err != nil {
		t.Fatal(err)
	}
	if bundle.ResolvedSnapshot.Execution.MaxConcurrency != 3 {
		t.Fatal("lost shared concurrency budget")
	}
	if len(bundle.ResolvedSnapshot.Instances) != 4 || len(bundle.Source.Suites) != 2 {
		t.Fatal("batch or samples not preserved")
	}
	if err := runbundle.Validate(bundle); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareSuitesRejectsDuplicateSource(t *testing.T) {
	root := t.TempDir()
	createSuiteWithCases(t, root, []string{"one"})
	_, err := PrepareSuites([]SuiteInput{{Path: root}, {Path: root}}, runbundle.ExecutionModeFull, nil)
	if err == nil {
		t.Fatal("duplicate source accepted")
	}
}
