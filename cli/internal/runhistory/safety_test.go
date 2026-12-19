package runhistory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runresults"
	"dawn.local/dawn/runner/runner-core/store"
)

func Test_List_excludes_corrupt_run_and_reports_typed_failure(t *testing.T) {
	t.Parallel()

	// Given: one valid run and one truncated run under the same root.
	root := t.TempDir()
	writeFixtureRun(t, root, fixtureRun{ID: "run_valid", Name: "valid", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	corruptDir := writeFixtureRun(t, root, fixtureRun{ID: "run_corrupt", Name: "corrupt", CreatedAt: time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	if err := os.WriteFile(filepath.Join(corruptDir, "results.json"), []byte(`{"run_id":`), 0o600); err != nil {
		t.Fatal(err)
	}

	// When: history is listed.
	history, err := List(context.Background(), root)

	// Then: only the valid run is data and the corrupt path is a factual error.
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Runs) != 1 || history.Runs[0].ID != "run_valid" || len(history.Errors) != 1 || history.Errors[0].Path != corruptDir || history.Errors[0].Kind != ReadFailureInvalid {
		t.Fatalf("unexpected history: %#v", history)
	}
}

func Test_Read_rejects_unknown_bundle_schema(t *testing.T) {
	t.Parallel()

	// Given: an otherwise valid run with an unsupported bundle schema.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_schema", Name: "schema", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	path := filepath.Join(runDir, "internal", "bundle.json")
	var bundle runbundle.Bundle
	readFixtureJSON(t, path, &bundle)
	bundle.SchemaVersion = "99"
	writeFixtureJSON(t, path, bundle)

	// When: the run is read.
	_, err := Read(context.Background(), runDir)

	// Then: the caller can branch on unsupported schema.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureUnsupportedSchema {
		t.Fatalf("expected unsupported schema ReadError, got %v", err)
	}
}

func Test_Read_rejects_tampered_provenance_even_when_fingerprint_text_is_unchanged(t *testing.T) {
	t.Parallel()

	// Given: a run whose grader hash is changed without recomputing its task fingerprint.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_tampered", Name: "tampered", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	path := filepath.Join(runDir, "internal", "bundle.json")
	var bundle runbundle.Bundle
	readFixtureJSON(t, path, &bundle)
	bundle.ResolvedSnapshot.Cases[0].Provenance.GraderSHA256 = strings.Repeat("9", 64)
	writeFixtureJSON(t, path, bundle)

	// When: the run is read.
	_, err := Read(context.Background(), runDir)

	// Then: the stale fingerprint cannot make the tampered task comparable.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureInvalid {
		t.Fatalf("expected invalid provenance ReadError, got %v", err)
	}
}

func Test_Read_rejects_missing_scheduled_sample_instead_of_shrinking_denominator(t *testing.T) {
	t.Parallel()

	// Given: a bundle/result pair with one declared case but its only scheduled sample removed from both redundant lists.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_missing_sample", Name: "missing", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	bundlePath := filepath.Join(runDir, "internal", "bundle.json")
	var bundle runbundle.Bundle
	readFixtureJSON(t, bundlePath, &bundle)
	bundle.ResolvedSnapshot.Instances = nil
	writeFixtureJSON(t, bundlePath, bundle)
	resultsPath := filepath.Join(runDir, "results.json")
	var results runresults.Summary
	readFixtureJSON(t, resultsPath, &results)
	results.TotalInstances = 0
	results.Instances = nil
	writeFixtureJSON(t, resultsPath, results)

	// When: the historical run is read.
	_, err := Read(context.Background(), runDir)

	// Then: scheduled coverage cannot silently collapse from one to zero.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureInvalid {
		t.Fatalf("expected invalid denominator error, got %v", err)
	}
}

func Test_Read_rejects_symlinked_attempt_record(t *testing.T) {
	t.Parallel()

	// Given: the normalized attempt record is replaced by a symlink.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_link", Name: "link", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}, Attempts: []fixtureAttempt{{CaseID: "case-a", SampleIndex: 1, ID: "att_1", Kind: store.AttemptWorkCurrent}}})
	attemptPath := filepath.Join(runDir, "instances", "run_link-inst-case-a#1", "attempts", "att_1", "attempt.json")
	target := filepath.Join(t.TempDir(), "attempt.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(attemptPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, attemptPath); err != nil {
		t.Fatal(err)
	}

	// When: the run is read.
	_, err := Read(context.Background(), runDir)

	// Then: the record is rejected without following the link.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureUnsafe {
		t.Fatalf("expected unsafe ReadError, got %v", err)
	}
}

func Test_Read_reports_unknown_attempt_schema_separately_from_invalid_data(t *testing.T) {
	t.Parallel()

	// Given: a structurally valid normalized attempt with a future schema identifier.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_attempt_schema", Name: "schema", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}, Attempts: []fixtureAttempt{{CaseID: "case-a", SampleIndex: 1, ID: "att_1", Kind: store.AttemptWorkCurrent}}})
	path := filepath.Join(runDir, "instances", "run_attempt_schema-inst-case-a#1", "attempts", "att_1", "attempt.json")
	var attempt store.AttemptRecord
	readFixtureJSON(t, path, &attempt)
	attempt.SchemaVersion = "dawn.attempt/v99"
	writeFixtureJSON(t, path, attempt)

	// When: the run is read.
	_, err := Read(context.Background(), runDir)

	// Then: the caller gets an explicit unsupported-schema failure.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureUnsupportedSchema {
		t.Fatalf("expected unsupported schema ReadError, got %v", err)
	}
}

func Test_Read_rejects_oversized_attempt_record_before_decoding(t *testing.T) {
	t.Parallel()

	// Given: a sparse attempt record larger than the fixed read bound.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_large", Name: "large", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}, Attempts: []fixtureAttempt{{CaseID: "case-a", SampleIndex: 1, ID: "att_1", Kind: store.AttemptWorkCurrent}}})
	attemptPath := filepath.Join(runDir, "instances", "run_large-inst-case-a#1", "attempts", "att_1", "attempt.json")
	if err := os.Truncate(attemptPath, maxAttemptRecordBytes+1); err != nil {
		t.Fatal(err)
	}

	// When: the run is read.
	_, err := Read(context.Background(), runDir)

	// Then: the caller receives a bounded-read error, not zero accounting.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureTooLarge {
		t.Fatalf("expected too-large ReadError, got %v", err)
	}
}

func Test_Read_rejects_incomplete_attempt_directory_instead_of_reporting_missing_ledger(t *testing.T) {
	t.Parallel()

	// Given: a terminal run with an attempt directory but no immutable attempt.json.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_incomplete_attempt", Name: "incomplete", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	directory := filepath.Join(runDir, "instances", "run_incomplete_attempt-inst-case-a#1", "attempts", "att_missing")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}

	// When: the run is read.
	_, err := Read(context.Background(), runDir)

	// Then: incomplete normalized storage is a factual run error, not missing zero spend.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureInvalid {
		t.Fatalf("expected invalid incomplete-attempt error, got %v", err)
	}
}

func Test_Read_rejects_attempt_platform_that_conflicts_with_effective_protocol(t *testing.T) {
	t.Parallel()

	// Given: case provenance resolves ARM64 but its normalized attempt claims AMD64.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_platform_conflict", Name: "conflict", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", RequestedPlatform: platform.TargetAuto, SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), EffectivePlatform: platform.PlatformLinuxARM64, Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}, Attempts: []fixtureAttempt{{CaseID: "case-a", SampleIndex: 1, ID: "att_1", Kind: store.AttemptWorkCurrent, ActualPlatform: "linux/amd64"}}})

	// When: the run is read.
	_, err := Read(context.Background(), runDir)

	// Then: conflicting actual/effective architecture cannot become a comparable run.
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Kind != ReadFailureInvalid {
		t.Fatalf("expected invalid platform conflict, got %v", err)
	}
}

func Test_DefaultRunsRoot_preserves_saved_custom_output_root(t *testing.T) {
	// Given: setup's existing recent.json shape contains a custom output root.
	home := t.TempDir()
	t.Setenv("HOME", home)
	custom := filepath.Join(home, "custom-runs")
	writeFixtureJSON(t, filepath.Join(home, ".dawn", "recent.json"), struct {
		Draft struct {
			OutputRoot string
		}
	}{Draft: struct{ OutputRoot string }{OutputRoot: custom}})

	// When: the history default is resolved.
	got, err := DefaultRunsRoot()

	// Then: the saved setup root wins over the built-in fallback.
	if err != nil || got != custom {
		t.Fatalf("DefaultRunsRoot() = %q, %v; want %q", got, err, custom)
	}
}

func Test_Read_rejects_clean_profile_version_tag_or_range(t *testing.T) {
	t.Parallel()

	for _, version := range []string{"latest", "^0.154.0", "0.154"} {
		t.Run(version, func(t *testing.T) {
			// Given: clean execution requested with a non-exact npm selector.
			runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_clean_version", Name: "clean", CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Model: "m", ExecutionProfile: "clean", CodexVersion: version, SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})

			// When: the run is read for comparison.
			_, err := Read(context.Background(), runDir)

			// Then: tag/range selectors cannot masquerade as a pinned clean protocol.
			var readErr *ReadError
			if !errors.As(err, &readErr) || readErr.Kind != ReadFailureInvalid {
				t.Fatalf("version %q: expected invalid exact-version error, got %v", version, err)
			}
		})
	}
}

func readFixtureJSON(t *testing.T, path string, destination any) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, destination); err != nil {
		t.Fatal(err)
	}
}
