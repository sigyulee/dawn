package app

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestRunSelectionShorthandUsesLiteralPackPathAndPluralPreparedInput(t *testing.T) {
	captured := captureRunEngine(t)
	originalCompile, originalMaterialize, originalPrepare := compileBundle, materializeRunSelection, prepareRunSuiteInputs
	t.Cleanup(func() {
		compileBundle, materializeRunSelection, prepareRunSuiteInputs = originalCompile, originalMaterialize, originalPrepare
	})
	packPath := filepath.Join(t.TempDir(), "selection pack ")
	wantSource := "selection::" + packPath + "#small"
	lock := runbundle.SelectionLock{SetName: "small"}
	materializeRunSelection = func(_ context.Context, input selections.MaterializeInput) (selections.MaterializedSelection, error) {
		if input.Source != wantSource {
			t.Fatalf("materialize source = %q, want literal %q", input.Source, wantSource)
		}
		return selections.MaterializedSelection{
			Root: "/materialized/root", Lock: lock,
			Suites: []selections.MaterializedSuite{{Name: "one", Path: "/materialized/one"}, {Name: "two", Path: "/materialized/two"}},
		}, nil
	}
	prepareRunSuiteInputs = func(inputs []compiler.SuiteInput, _ runbundle.ExecutionMode, _ compiler.CompileProgressFunc) (compiler.PreparedSuites, error) {
		if len(inputs) != 2 || inputs[0].Selection == nil || inputs[1].Selection == nil || inputs[0].SelectionRoot != "/materialized/root" {
			t.Fatalf("prepared selection inputs = %#v", inputs)
		}
		return compiler.PreparedSuites{Name: "selected", Selections: []runbundle.SelectionLock{lock}}, nil
	}
	compileBundle = func(in compiler.CompileInput) (runbundle.Bundle, error) {
		if in.PreparedSuites == nil || len(in.PreparedSuites.Selections) != 1 {
			t.Fatalf("compiled prepared suites = %#v", in.PreparedSuites)
		}
		return validRemoteSuiteRunBundle(t), nil
	}
	var output bytes.Buffer
	err := New(&output, &output).Run(context.Background(), []string{
		"run", "--selection", packPath, "--set", "small", "--agent-config", "agent", "--eval", "eval", "--agent-server-binary", "fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	if captured.services != 1 {
		t.Fatalf("services = %d", captured.services)
	}
}

func TestSelectionShorthandRejectsMissingPairAndRepeatedFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing set", args: []string{"--selection", "/pack"}, want: "requires --set"},
		{name: "missing selection", args: []string{"--set", "small"}, want: "requires --selection"},
		{name: "repeated selection", args: []string{"--selection", "/one", "--selection", "/two", "--set", "small"}, want: "may be specified once"},
		{name: "repeated set", args: []string{"--selection", "/one", "--set", "small", "--set", "other"}, want: "may be specified once"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			err := New(&output, &output).runRun(context.Background(), test.args)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("runRun() error = %v, want %q", err, test.want)
			}
		})
	}
}
