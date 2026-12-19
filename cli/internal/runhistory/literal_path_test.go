package runhistory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
)

func TestReadPreservesLiteralRunPathBoundaryWhitespace(t *testing.T) {
	root := t.TempDir()
	originalRunDir := writeFixtureRun(t, root, fixtureRun{
		ID: "run_literal", Name: "literal", CreatedAt: time.Date(2026, 9, 12, 1, 2, 3, 0, time.UTC), Model: "model", SamplesPerCase: 1,
		Cases: []fixtureCase{{ID: "case", Suite: "suite", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}},
	})
	runDir := originalRunDir + "\t "
	if err := os.Rename(originalRunDir, runDir); err != nil {
		t.Fatal(err)
	}
	run, err := Read(context.Background(), runDir)
	if err != nil {
		t.Fatal(err)
	}
	absolute, err := filepath.Abs(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if run.Path != absolute {
		t.Fatalf("run path = %q, want literal %q", run.Path, absolute)
	}
}

func TestDefaultRunsRootPreservesSavedLiteralBoundaryWhitespace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	outputRoot := filepath.Join(home, "saved runs \t\n")
	settings := map[string]any{"draft": map[string]any{"OutputRoot": outputRoot}}
	body, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".dawn"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".dawn", "recent.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := DefaultRunsRoot()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs(outputRoot)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("DefaultRunsRoot() = %q, want %q", got, want)
	}
}
