package runhistory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runresults"
	"dawn.local/dawn/runner/runner-core/store"
)

func Test_Read_rejects_attempt_source_identity_that_can_suppress_current_spend(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		source func(string, string) store.AttemptSource
	}{
		{name: "current with source", source: func(_, _ string) store.AttemptSource {
			return store.AttemptSource{Kind: store.AttemptWorkCurrent, RunID: "source-run", InstanceID: "source-instance", AttemptID: "att_1"}
		}},
		{name: "self carried", source: func(runID, instanceID string) store.AttemptSource {
			return store.AttemptSource{Kind: store.AttemptWorkCarried, RunID: runID, InstanceID: instanceID, AttemptID: "att_1"}
		}},
		{name: "carried wrong attempt", source: func(_, _ string) store.AttemptSource {
			return store.AttemptSource{Kind: store.AttemptWorkCarried, RunID: "source-run", InstanceID: "source-instance", AttemptID: "att_other"}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Given: a persisted attempt whose source identity contradicts its work kind.
			runDir := writeSelectionFixtureRun(t, "run_source", []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}, []fixtureAttempt{{CaseID: "case-a", SampleIndex: 1, ID: "att_1", Kind: store.AttemptWorkCurrent, Input: int64Pointer(10)}})
			path := filepath.Join(runDir, "instances", "run_source-inst-case-a#1", "attempts", "att_1", "attempt.json")
			var record store.AttemptRecord
			readFixtureJSON(t, path, &record)
			record.Source = tt.source(record.RunID, record.InstanceID)
			writeFixtureJSON(t, path, record)

			// When: the public persisted-run boundary reads the record.
			_, err := Read(context.Background(), runDir)

			// Then: malformed source context is a typed invalid run, never carried zero spend.
			var readErr *ReadError
			if !errors.As(err, &readErr) || readErr.Kind != ReadFailureInvalid {
				t.Fatalf("Read() error = %v, want invalid source identity", err)
			}
		})
	}
}

func Test_Read_rejects_results_that_do_not_bijectively_consume_bundle_instances(t *testing.T) {
	t.Parallel()

	// Given: two unique result IDs both claim the first bundle instance specification.
	cases := []fixtureCase{
		{ID: "case-a", Suite: "suite", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}},
		{ID: "case-b", Suite: "suite", TaskFingerprint: strings.Repeat("c", 64), ProtocolFingerprint: strings.Repeat("d", 64), Samples: []domain.InstanceState{domain.InstanceStateTestFailed}},
	}
	runDir := writeSelectionFixtureRun(t, "run_bijection", cases, nil)
	path := filepath.Join(runDir, "results.json")
	var results runresults.Summary
	readFixtureJSON(t, path, &results)
	duplicate := results.Instances[0]
	duplicate.InstanceID = results.Instances[1].InstanceID
	results.Instances[1] = duplicate
	writeFixtureJSON(t, path, results)

	// When: the public persisted-run boundary reads the run.
	_, err := Read(context.Background(), runDir)

	// Then: the duplicate mapping and omitted specification are rejected.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureInvalid {
		t.Fatalf("Read() error = %v, want invalid result/spec bijection", err)
	}
}

func Test_Read_accepts_current_clean_prerelease_version_without_substitution(t *testing.T) {
	t.Parallel()

	// Given: current producer-compatible requested and observed prerelease versions.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{
		ID: "run_prerelease", Name: "prerelease", CreatedAt: time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC),
		Model: "model", Effort: "high", ExecutionProfile: "clean", CodexVersion: "0.154.0-rc.1", ObservedVersion: "0.154.0-rc.1", SamplesPerCase: 1,
		Cases: []fixtureCase{{ID: "case-a", Suite: "suite", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}},
	})

	// When: the public persisted-run boundary reads the run.
	got, err := Read(context.Background(), runDir)

	// Then: requested and independently observed prerelease values remain distinct fields.
	if err != nil {
		t.Fatal(err)
	}
	if got.Requested.CLIVersion != "0.154.0-rc.1" || len(got.ObservedAgentVersions) != 1 || got.ObservedAgentVersions[0] != "0.154.0-rc.1" {
		t.Fatalf("prerelease projection = requested %q observed %#v", got.Requested.CLIVersion, got.ObservedAgentVersions)
	}
}

func Test_List_reports_manifest_only_Dawn_run_and_skips_unrelated_directory(t *testing.T) {
	t.Parallel()

	// Given: a valid run, a Dawn manifest-only partial run, and an unrelated directory.
	root := t.TempDir()
	writeFixtureRun(t, root, fixtureRun{ID: "run_valid", Name: "valid", CreatedAt: time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC), Model: "model", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	partial := filepath.Join(root, "run_partial")
	writeFixtureJSON(t, filepath.Join(partial, "internal", "manifest.json"), map[string]string{"run_id": "run_partial"})
	unrelated := filepath.Join(root, "notes", "internal")
	if err := os.MkdirAll(unrelated, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unrelated, "note.txt"), []byte("not a run"), 0o600); err != nil {
		t.Fatal(err)
	}

	// When: the public history root is listed.
	history, err := List(context.Background(), root)

	// Then: the partial Dawn run is a factual error and unrelated content is ignored.
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Runs) != 1 || len(history.Errors) != 1 || history.Errors[0].Path != partial {
		t.Fatalf("List() = runs %d errors %#v", len(history.Runs), history.Errors)
	}
}

func Test_List_keeps_lexical_first_copy_and_reports_duplicate_immutable_run_ID(t *testing.T) {
	t.Parallel()

	// Given: two physical directories containing the same immutable run ID, created in reverse lexical order.
	root := t.TempDir()
	fixture := fixtureRun{ID: "run_duplicate", Name: "duplicate", CreatedAt: time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC), Model: "model", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}}
	firstCreated := writeFixtureRun(t, root, fixture)
	noncanonical := filepath.Join(root, "z-copy")
	if err := os.Rename(firstCreated, noncanonical); err != nil {
		t.Fatal(err)
	}
	canonical := writeFixtureRun(t, root, fixture)

	// When: the public history root is listed.
	history, err := List(context.Background(), root)

	// Then: one lexical-first survivor remains and every later copy is an explicit conflict.
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Runs) != 1 || history.Runs[0].Path != canonical || len(history.Errors) != 1 || history.Errors[0].Path != noncanonical || history.Errors[0].Kind != ReadFailureInvalid || !strings.Contains(history.Errors[0].Message, fixture.ID) {
		runPaths := make([]string, 0, len(history.Runs))
		for _, run := range history.Runs {
			runPaths = append(runPaths, run.Path)
		}
		t.Fatalf("List() = run paths %q errors %#v", runPaths, history.Errors)
	}
}

func writeSelectionFixtureRun(t *testing.T, runID string, cases []fixtureCase, attempts []fixtureAttempt) string {
	t.Helper()
	return writeFixtureRun(t, t.TempDir(), fixtureRun{ID: runID, Name: runID, CreatedAt: time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC), Model: "model", SamplesPerCase: 1, Cases: cases, Attempts: attempts})
}
