package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/cli/internal/runhistory"
	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runresults"
)

func Test_runHistory_reads_explicit_root_as_json(t *testing.T) {
	// Given: an explicit history root with two same-handle runs.
	root := t.TempDir()
	writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_one", Name: "first"})
	writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_two", Name: "second"})
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr)

	// When: the unpublished handler is called with flags.
	err := application.runHistory(context.Background(), []string{"--json", "--root", root})

	// Then: both immutable run IDs are present in typed JSON and stderr is empty.
	if err != nil {
		t.Fatal(err)
	}
	var history runhistory.History
	if err := json.Unmarshal(stdout.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history.Runs) != 2 || history.Runs[0].ID == history.Runs[1].ID || stderr.Len() != 0 {
		t.Fatalf("unexpected handler output: history=%#v stderr=%q", history, stderr.String())
	}
}

func Test_App_routes_history_compare_and_help(t *testing.T) {
	root := t.TempDir()
	first := writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_one", Name: "first"})
	second := writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_two", Name: "second"})
	var historyOutput bytes.Buffer
	if err := New(&historyOutput, &bytes.Buffer{}).Run(context.Background(), []string{"history", "--json", "--root", root}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(historyOutput.String(), "run_one") || !strings.Contains(historyOutput.String(), "run_two") {
		t.Fatalf("routed history output = %s", historyOutput.String())
	}
	var compareOutput bytes.Buffer
	if err := New(&compareOutput, &bytes.Buffer{}).Run(context.Background(), []string{"compare", first, second, "--format", "json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(compareOutput.String(), `"baseline_run_id": "run_one"`) {
		t.Fatalf("routed compare output = %s", compareOutput.String())
	}
	var help bytes.Buffer
	if err := New(&help, &bytes.Buffer{}).Run(context.Background(), []string{"help"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(help.String(), "dawn history") || !strings.Contains(help.String(), "dawn compare") {
		t.Fatalf("help omitted history/compare: %s", help.String())
	}
}

func Test_runHistory_preserves_literal_root_boundary_whitespace(t *testing.T) {
	root := filepath.Join(t.TempDir(), "runs \t\n")
	writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_literal", Name: "literal"})
	var stdout bytes.Buffer
	if err := New(&stdout, &bytes.Buffer{}).runHistory(context.Background(), []string{"--json", "--root", root}); err != nil {
		t.Fatal(err)
	}
	var history runhistory.History
	if err := json.Unmarshal(stdout.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	if history.Root != absolute || len(history.Runs) != 1 || history.Runs[0].ID != "run_literal" {
		t.Fatalf("literal root changed: %#v", history)
	}
}

func Test_runHistory_plain_output_includes_factual_corrupt_record(t *testing.T) {
	// Given: one valid run and one run with truncated results.
	root := t.TempDir()
	writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_valid", Name: "valid"})
	corrupt := writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_corrupt", Name: "corrupt"})
	if err := os.WriteFile(filepath.Join(corrupt, "results.json"), []byte(`{"run_id":`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr)

	// When: plain history is rendered.
	err := application.runHistory(context.Background(), []string{"--root=" + root})

	// Then: valid data and explicit invalid status are both visible without failing the whole list.
	if err != nil {
		t.Fatal(err)
	}
	if output := stdout.String(); !strings.Contains(output, "run_valid") || !strings.Contains(output, "invalid") || !strings.Contains(output, corrupt) {
		t.Fatalf("plain history omitted data/error: %s", output)
	}
}

func Test_runHistory_rejects_missing_explicit_root_but_allows_empty_default_root(t *testing.T) {
	// Given: neither the explicit path nor a fresh HOME's configured default exists.
	home := t.TempDir()
	t.Setenv("HOME", home)
	missing := filepath.Join(home, "missing-explicit")

	// When: the missing path is explicitly selected.
	var explicitOutput bytes.Buffer
	explicitErr := New(&explicitOutput, &bytes.Buffer{}).runHistory(context.Background(), []string{"--root", missing, "--json"})

	// Then: the typo is actionable, while the absent first-use default is an empty valid history.
	if explicitErr == nil {
		t.Fatal("missing explicit history root unexpectedly succeeded")
	}
	var defaultOutput bytes.Buffer
	if err := New(&defaultOutput, &bytes.Buffer{}).runHistory(context.Background(), []string{"--json"}); err != nil {
		t.Fatal(err)
	}
	var history runhistory.History
	if err := json.Unmarshal(defaultOutput.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history.Runs) != 0 || len(history.Errors) != 0 || history.Root != filepath.Join(home, ".dawn", "runs") {
		t.Fatalf("unexpected empty default history: %#v", history)
	}
}

type appHistoryFixture struct {
	ID   string
	Name string
}

func writeAppHistoryFixture(t *testing.T, root string, fixture appHistoryFixture) string {
	t.Helper()
	id, name := fixture.ID, fixture.Name
	runPath := filepath.Join(root, id)
	created := time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)
	started, ended := created.Add(time.Second), created.Add(2*time.Second)
	bundleCase := runbundle.Case{
		CaseID: "case", SuiteName: "suite", OriginalCaseID: "case", Image: "sha256:" + strings.Repeat("5", 64),
		PreparedImageID: "sha256:" + strings.Repeat("6", 64), ResolvedImageDigest: "sha256:" + strings.Repeat("5", 64),
		TargetPlatform: platform.TargetAuto, ImagePlatform: platform.PlatformLinuxARM64, InitialPrompt: "fixture prompt",
		AgentCwd: "/workspace", TestCommand: []string{"sh", "test.sh"}, TestCwd: "/workspace", TestTimeoutSecond: 60,
		TestAssets: runbundle.TestAssets{ArchiveTGZSHA256: strings.Repeat("2", 64)},
	}
	provenance, err := runbundle.NewCaseProvenance(runbundle.CaseProvenanceInput{Case: bundleCase, Source: runbundle.SourceProvenance{Kind: runbundle.SourceProvenanceLocal, ContentSHA256: strings.Repeat("a", 64)}, OriginalSuite: "suite", OriginalCaseID: "case", AdapterVersion: "fixture-v1"})
	if err != nil {
		t.Fatal(err)
	}
	bundleCase.Provenance = &provenance
	bundle := runbundle.Bundle{
		SchemaVersion: runbundle.SchemaVersionV1, BundleID: "bundle-" + id, CreatedAt: created, Source: runbundle.Source{Kind: runbundle.SourceKindLocalFiles},
		ResolvedSnapshot: runbundle.ResolvedSnapshot{
			Name: name, Execution: runbundle.Execution{Mode: runbundle.ExecutionModeFull, MaxConcurrency: 1, RetryCount: 1, InstanceTimeoutSecond: 60, SamplesPerCase: 1, TargetPlatform: platform.TargetAuto},
			Agent:     runbundle.Agent{Config: agentdef.ConfigSpec{Name: "agent", Mode: agentdef.ConfigModeUnified, Unified: &agentdef.UnifiedSpec{Model: "same-handle", ReasoningLevel: "high"}}},
			Cases:     []runbundle.Case{bundleCase},
			Instances: []runbundle.InstanceSpec{{InstanceKey: "case#1", CaseID: "case", SampleIndex: 1, SampleCount: 1}},
		},
	}
	manifest := struct {
		RunID     string          `json:"run_id"`
		State     domain.RunState `json:"state"`
		CreatedAt time.Time       `json:"created_at"`
		StartedAt *time.Time      `json:"started_at"`
		EndedAt   *time.Time      `json:"ended_at"`
	}{id, domain.RunStateCompleted, created, &started, &ended}
	results := runresults.Summary{RunID: id, State: domain.RunStateCompleted, TotalCases: 1, TotalInstances: 1, SamplesPerCase: 1, Instances: []runresults.InstanceSummary{{InstanceID: id + "-instance", InstanceKey: "case#1", CaseID: "case", SampleIndex: 1, SampleCount: 1, FinalState: domain.InstanceStateSucceeded}}}
	writeAppJSON(t, filepath.Join(runPath, "internal", "bundle.json"), bundle)
	writeAppJSON(t, filepath.Join(runPath, "internal", "manifest.json"), manifest)
	writeAppJSON(t, filepath.Join(runPath, "results.json"), results)
	return runPath
}

func writeAppJSON(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}
