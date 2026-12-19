package runhistory

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/store"
)

func Test_List_keeps_distinct_runs_when_requested_handle_matches(t *testing.T) {
	t.Parallel()

	// Given: two independent run directories with the same requested handle.
	root := t.TempDir()
	base := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	for index, id := range []string{"run_first", "run_second"} {
		writeFixtureRun(t, root, fixtureRun{ID: id, Name: "repeat", CreatedAt: base.Add(time.Duration(index) * time.Minute), Model: "same-handle", Effort: "high", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), EffectivePlatform: platform.PlatformLinuxARM64, Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	}

	// When: history is listed.
	history, err := List(context.Background(), root)

	// Then: both immutable IDs remain separate and newest is first.
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Runs) != 2 || history.Runs[0].ID != "run_second" || history.Runs[1].ID != "run_first" {
		t.Fatalf("unexpected history identities: %#v", history.Runs)
	}
	if history.Runs[0].Requested.Model != "same-handle" || history.Runs[1].Requested.Model != "same-handle" {
		t.Fatalf("requested handle missing: %#v", history.Runs)
	}
}

func Test_Read_reports_hand_checked_grade_attempt_and_cache_coverage(t *testing.T) {
	t.Parallel()

	// Given: four scheduled samples, two actual grades, a retry, and one carried attempt.
	root := t.TempDir()
	runDir := writeFixtureRun(t, root, fixtureRun{
		ID: "run_accounting", Name: "accounting", CreatedAt: time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC), Model: "same-handle", Effort: "high", RequestedPlatform: platform.TargetAuto, SamplesPerCase: 2,
		Cases: []fixtureCase{
			{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), EffectivePlatform: platform.PlatformLinuxARM64, Samples: []domain.InstanceState{domain.InstanceStateSucceeded, domain.InstanceStateTestFailed}},
			{ID: "case-b", Suite: "suite-a", TaskFingerprint: strings.Repeat("c", 64), ProtocolFingerprint: strings.Repeat("d", 64), EffectivePlatform: platform.PlatformLinuxARM64, Samples: []domain.InstanceState{domain.InstanceStateInfraFailed, domain.InstanceStateCanceled}},
		},
		Attempts: []fixtureAttempt{
			{CaseID: "case-a", SampleIndex: 1, ID: "att_1", Kind: store.AttemptWorkCurrent, Input: int64Pointer(10), Output: int64Pointer(5), Cached: int64Pointer(4), Total: int64Pointer(15), ToolCalls: int64Pointer(1), Provisioning: int64Pointer(100), Agent: int64Pointer(200), Grader: int64Pointer(300), ActualPlatform: "linux/arm64"},
			{CaseID: "case-a", SampleIndex: 1, ID: "att_2", Kind: store.AttemptWorkCurrent, Input: int64Pointer(20), Output: int64Pointer(6), Total: int64Pointer(26), ToolCalls: int64Pointer(2), Provisioning: int64Pointer(110), Agent: int64Pointer(210), Grader: int64Pointer(310), ActualPlatform: "linux/arm64"},
			{CaseID: "case-a", SampleIndex: 2, ID: "att_carried", Kind: store.AttemptWorkCarried, Input: int64Pointer(999), Output: int64Pointer(999), Cached: int64Pointer(999), Total: int64Pointer(1998), ToolCalls: int64Pointer(99), ActualPlatform: "linux/arm64"},
		},
	})

	// When: the on-disk run is read.
	got, err := Read(context.Background(), runDir)

	// Then: denominators, spend, timing, and cache coverage match literal arithmetic.
	if err != nil {
		t.Fatal(err)
	}
	if got.Grades.Scheduled != 4 || got.Grades.Graded != 2 || got.Grades.Ungraded != 2 || got.Success.Proportion == nil || *got.Success.Proportion != 0.5 {
		t.Fatalf("unexpected grade coverage: grades=%#v success=%#v", got.Grades, got.Success)
	}
	if len(got.Suites) != 1 || got.Suites[0].Scheduled != 4 || got.Suites[0].Graded != 2 || got.Suites[0].Success.Successes != 1 {
		t.Fatalf("unexpected suite summary: %#v", got.Suites)
	}
	if got.Attempts.CurrentAttempts != 2 || got.Attempts.CarriedAttempts != 1 || got.Attempts.InputTokens.Value == nil || *got.Attempts.InputTokens.Value != 30 || got.Attempts.CachedInputTokens.Value == nil || *got.Attempts.CachedInputTokens.Value != 4 {
		t.Fatalf("unexpected attempt accounting: %#v", got.Attempts)
	}
	if got.Attempts.CachedInputTokens.ObservedAttempts != 1 || got.Attempts.CachedInputTokens.MissingAttempts != 1 || got.Attempts.Cache.Percentage == nil || math.Abs(*got.Attempts.Cache.Percentage-40) > 1e-12 || got.Attempts.Cache.ObservedAttempts != 1 || got.Attempts.Cache.MissingAttempts != 1 {
		t.Fatalf("unexpected cache coverage: %#v", got.Attempts.Cache)
	}
	if got.Attempts.Timings.Agent.Value == nil || *got.Attempts.Timings.Agent.Value != 410 || got.Attempts.Coverage != AttemptCoveragePartial {
		t.Fatalf("unexpected timing/coverage: %#v", got.Attempts)
	}
	if len(got.Attempts.Records) != 3 || got.Attempts.Records[2].Kind != "carried" || got.Attempts.Records[2].Source == nil || got.Attempts.Records[2].Source.RunID != "source-run" || got.Attempts.Records[2].Source.AttemptID != "att_carried" {
		t.Fatalf("carried attempt identity is not traceable: %#v", got.Attempts.Records)
	}
	if len(got.Cases) != 2 || len(got.Cases[0].Samples) != 2 || got.Cases[0].Samples[0].SampleIndex != 1 || got.Cases[0].Samples[1].SampleIndex != 2 {
		t.Fatalf("samples were not kept explicit: %#v", got.Cases)
	}
}

func Test_Read_saturates_attempt_totals_instead_of_wrapping_negative(t *testing.T) {
	t.Parallel()

	// Given: two normalized current attempts whose observed input total exceeds int64.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{
		ID: "run_saturating", Name: "saturating", CreatedAt: time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1,
		Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}},
		Attempts: []fixtureAttempt{
			{CaseID: "case-a", SampleIndex: 1, ID: "att_1", Kind: store.AttemptWorkCurrent, Input: int64Pointer(math.MaxInt64)},
			{CaseID: "case-a", SampleIndex: 1, ID: "att_2", Kind: store.AttemptWorkCurrent, Input: int64Pointer(1)},
		},
	})

	// When: all-attempt spend is aggregated.
	got, err := Read(context.Background(), runDir)

	// Then: the bounded total saturates rather than becoming a negative spend.
	if err != nil {
		t.Fatal(err)
	}
	if got.Attempts.InputTokens.Value == nil || *got.Attempts.InputTokens.Value != math.MaxInt64 {
		t.Fatalf("input total = %v, want MaxInt64", got.Attempts.InputTokens.Value)
	}
}

func Test_Read_keeps_old_run_attempt_accounting_missing_instead_of_zero(t *testing.T) {
	t.Parallel()

	// Given: a valid historical run with no attempt ledger.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_old", Name: "old", CreatedAt: time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC), Model: "legacy", Effort: "", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})

	// When: the run is read.
	got, err := Read(context.Background(), runDir)

	// Then: absent normalized attempts stay missing with nullable totals.
	if err != nil {
		t.Fatal(err)
	}
	if got.Attempts.Coverage != AttemptCoverageMissing || got.Attempts.InputTokens.Value != nil || got.Attempts.Timings.Agent.Value != nil {
		t.Fatalf("legacy accounting became fabricated zeros: %#v", got.Attempts)
	}
	if got.ObservedAgentVersionCoverage.Observed != 0 || got.ObservedAgentVersionCoverage.Missing != 1 || len(got.ObservedAgentVersions) != 0 {
		t.Fatalf("missing observed agent version was not explicit: %#v", got.ObservedAgentVersionCoverage)
	}
}

func Test_Read_includes_current_run_preparation_sidecar_when_present(t *testing.T) {
	t.Parallel()

	// Given: a current run with explicitly measured source and image preparation spans.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_preparation", Name: "preparation", CreatedAt: time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC), Model: "m", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})
	writeFixtureJSON(t, filepath.Join(runDir, "internal", "preparation.json"), struct {
		SchemaVersion string `json:"schema_version"`
		SourceMS      int64  `json:"source_milliseconds"`
		ImageMS       int64  `json:"image_milliseconds"`
	}{SchemaVersion: "dawn.preparation/v1", SourceMS: 12, ImageMS: 34})

	// When: this run directory is read.
	got, err := Read(context.Background(), runDir)

	// Then: only this sidecar's measured values are reported as preparation timing.
	if err != nil {
		t.Fatal(err)
	}
	if got.Timing.Preparation.SourceMS == nil || *got.Timing.Preparation.SourceMS != 12 || got.Timing.Preparation.ImageMS == nil || *got.Timing.Preparation.ImageMS != 34 {
		t.Fatalf("unexpected preparation timing: %#v", got.Timing.Preparation)
	}
}

func Test_Read_exports_only_allowlisted_metadata_and_safe_artifact_references(t *testing.T) {
	t.Parallel()

	// Given: bundle secrets and an attempt containing safe, outside-root, and symlinked artifact refs.
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	safeRef := filepath.ToSlash(filepath.Join("instances", "run_safe-inst-case-a#1", "attempts", "att_1", "test", "out.txt"))
	runDir := writeFixtureRun(t, root, fixtureRun{ID: "run_safe", Name: "=formula,name\nline", CreatedAt: time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC), Model: "safe-model", Effort: "high", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}, Attempts: []fixtureAttempt{{CaseID: "case-a", SampleIndex: 1, ID: "att_1", Kind: store.AttemptWorkCurrent, Artifacts: []store.Artifact{{Role: "test_stdout", StoreKey: safeRef}, {Role: "outside", StoreKey: "../../outside.txt"}}}}})
	instanceID := "run_safe-inst-case-a#1"
	safePath := filepath.Join(runDir, "instances", instanceID, "attempts", "att_1", "test", "out.txt")
	if err := os.MkdirAll(filepath.Dir(safePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(safePath, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkPath := filepath.Join(runDir, "instances", instanceID, "attempts", "att_1", "test", "link.txt")
	if err := os.Symlink(outside, symlinkPath); err != nil {
		t.Fatal(err)
	}
	attemptPath := filepath.Join(runDir, "instances", instanceID, "attempts", "att_1", "attempt.json")
	var attempt store.AttemptRecord
	body, err := os.ReadFile(attemptPath)
	if err != nil || json.Unmarshal(body, &attempt) != nil {
		t.Fatalf("read fixture attempt: %v", err)
	}
	attempt.Artifacts = append(attempt.Artifacts, store.Artifact{Role: "symlink", StoreKey: filepath.ToSlash(strings.TrimPrefix(symlinkPath, runDir+string(os.PathSeparator)))})
	writeFixtureJSON(t, attemptPath, attempt)

	// When: the run is projected to its public JSON form.
	got, err := Read(context.Background(), runDir)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}

	// Then: secrets/outside refs are absent, the raw JSON label remains, and only the safe relative ref survives.
	text := string(encoded)
	if strings.Contains(text, "FIXTURE_SECRET") || strings.Contains(text, "FIXTURE_ENV_SECRET") || strings.Contains(text, "outside.txt") || strings.Contains(text, "link.txt") {
		t.Fatalf("unsafe metadata leaked: %s", text)
	}
	if got.Name != "=formula,name\nline" || len(got.Artifacts) != 1 || got.Artifacts[0].Path != safeRef {
		t.Fatalf("unexpected safe projection: name=%q artifacts=%#v", got.Name, got.Artifacts)
	}
}

func Test_Read_allowlists_clean_profile_and_versions_without_substituting_observed(t *testing.T) {
	t.Parallel()

	// Given: requested clean-profile settings, a separately observed version, and unrelated secret input.
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_clean", Name: "clean", CreatedAt: time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC), Model: "model", Effort: "high", ExecutionProfile: "clean", CodexVersion: "0.154.0", ObservedVersion: "0.154.1", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})

	// When: public history metadata is read and encoded.
	got, err := Read(context.Background(), runDir)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}

	// Then: requested and observed values stay distinct, and arbitrary input remains absent.
	if got.Requested.ExecutionProfile != "clean" || got.Requested.CLIVersion != "0.154.0" || got.Cases[0].Samples[0].ObservedAgentVersion == nil || *got.Cases[0].Samples[0].ObservedAgentVersion != "0.154.1" {
		t.Fatalf("requested/observed versions were lost or substituted: %#v", got)
	}
	if len(got.ObservedAgentVersions) != 1 || got.ObservedAgentVersions[0] != "0.154.1" || got.ObservedAgentVersionCoverage.Observed != 1 || got.ObservedAgentVersionCoverage.Missing != 0 {
		t.Fatalf("observed version coverage is wrong: versions=%#v coverage=%#v", got.ObservedAgentVersions, got.ObservedAgentVersionCoverage)
	}
	if strings.Contains(string(body), "FIXTURE_SECRET") || strings.Contains(string(body), "api_key") {
		t.Fatalf("arbitrary agent input leaked: %s", body)
	}
}

func Test_Read_does_not_treat_latest_label_as_observed_exact_version(t *testing.T) {
	t.Parallel()

	// Given: an ordinary run requested/reported with the mutable label "latest".
	runDir := writeFixtureRun(t, t.TempDir(), fixtureRun{ID: "run_latest", Name: "latest", CreatedAt: time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC), Model: "model", CodexVersion: "latest", ObservedVersion: "latest", SamplesPerCase: 1, Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), Samples: []domain.InstanceState{domain.InstanceStateSucceeded}}}})

	// When: metadata is projected.
	got, err := Read(context.Background(), runDir)

	// Then: the requested label remains visible but observed exact-version coverage is missing.
	if err != nil {
		t.Fatal(err)
	}
	if got.Requested.CLIVersion != "latest" || got.Cases[0].Samples[0].ObservedAgentVersion != nil || len(got.ObservedAgentVersions) != 0 || got.ObservedAgentVersionCoverage.Missing != 1 {
		t.Fatalf("latest was treated as an observed exact version: %#v", got)
	}
}
