package runhistory

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/platform"
)

func Test_Compare_pairs_by_task_protocol_and_sample_ordinal(t *testing.T) {
	t.Parallel()

	// Given: two same-handle runs whose two sample outcomes are reversed by ordinal.
	root := t.TempDir()
	base := comparisonFixture("run_base", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded, domain.InstanceStateTestFailed})
	candidate := comparisonFixture("run_candidate", platform.Target(platform.PlatformLinuxARM64), []domain.InstanceState{domain.InstanceStateTestFailed, domain.InstanceStateSucceeded})
	basePath := writeFixtureRun(t, root, base)
	candidatePath := writeFixtureRun(t, root, candidate)

	// When: the explicit first run is compared with the second.
	got, err := Compare(context.Background(), []string{basePath, candidatePath})

	// Then: ordinal 1 is pass-to-fail and ordinal 2 is fail-to-pass, never favorably re-sorted.
	if err != nil {
		t.Fatal(err)
	}
	if got.BaselineRunID != "run_base" || len(got.Pairwise) != 1 {
		t.Fatalf("baseline order changed: %#v", got)
	}
	pairwise := got.Pairwise[0]
	if pairwise.MatchedSamples != 2 || pairwise.MatchedGraded != 2 || pairwise.Transitions.PassToFail != 1 || pairwise.Transitions.FailToPass != 1 || pairwise.PairedDelta == nil || *pairwise.PairedDelta != 0 {
		t.Fatalf("unexpected paired result: %#v", pairwise)
	}
	if len(pairwise.Pairs) != 2 || pairwise.Pairs[0].SampleIndex != 1 || pairwise.Pairs[0].BaselineGrade == nil || !*pairwise.Pairs[0].BaselineGrade || pairwise.Pairs[1].SampleIndex != 2 || pairwise.Pairs[1].BaselineGrade == nil || *pairwise.Pairs[1].BaselineGrade {
		t.Fatalf("sample ordinals were not preserved: %#v", pairwise.Pairs)
	}
	if pairwise.McNemar == nil || pairwise.McNemar.DiscordantPairs != 2 || pairwise.McNemar.Method != "exact_two_sided_binomial" {
		t.Fatalf("missing McNemar method metadata: %#v", pairwise.McNemar)
	}
}

func Test_Compare_matches_auto_and_explicit_arm64_but_exposes_requested_difference(t *testing.T) {
	t.Parallel()

	// Given: physically identical ARM64 protocols spelled auto and explicit.
	root := t.TempDir()
	basePath := writeFixtureRun(t, root, comparisonFixture("run_auto", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded, domain.InstanceStateSucceeded}))
	explicitPath := writeFixtureRun(t, root, comparisonFixture("run_explicit", platform.Target(platform.PlatformLinuxARM64), []domain.InstanceState{domain.InstanceStateSucceeded, domain.InstanceStateSucceeded}))

	// When: the runs are compared.
	got, err := Compare(context.Background(), []string{basePath, explicitPath})

	// Then: effective ARM64 pairs while the requested spelling remains a reported dimension.
	if err != nil {
		t.Fatal(err)
	}
	if got.Pairwise[0].MatchedGraded != 2 || got.Pairwise[0].BaselineOnly != 0 || got.Pairwise[0].CandidateOnly != 0 {
		t.Fatalf("physical ARM64 protocols did not pair: %#v", got.Pairwise[0])
	}
	if !hasDifference(got.Differences, "execution.requested_platform") {
		t.Fatalf("requested target difference missing: %#v", got.Differences)
	}
}

func Test_Compare_keeps_protocol_mismatch_unpaired_and_ungraded_counts_separate(t *testing.T) {
	t.Parallel()

	// Given: one common ungraded task plus one logical case whose protocol fingerprint differs.
	root := t.TempDir()
	base := comparisonFixture("run_base", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateInfraFailed})
	base.Cases = append(base.Cases, fixtureCase{ID: "case-b", Suite: "suite-a", TaskFingerprint: strings.Repeat("c", 64), ProtocolFingerprint: strings.Repeat("d", 64), EffectivePlatform: platform.PlatformLinuxARM64, Samples: []domain.InstanceState{domain.InstanceStateSucceeded}})
	base.SamplesPerCase = 1
	candidate := comparisonFixture("run_candidate", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded})
	candidate.Cases = append(candidate.Cases, fixtureCase{ID: "case-b", Suite: "suite-a", TaskFingerprint: strings.Repeat("c", 64), ProtocolFingerprint: strings.Repeat("e", 64), EffectivePlatform: platform.PlatformLinuxAMD64, Samples: []domain.InstanceState{domain.InstanceStateSucceeded}})
	candidate.SamplesPerCase = 1

	// When: the runs are compared.
	got, err := Compare(context.Background(), []string{writeFixtureRun(t, root, base), writeFixtureRun(t, root, candidate)})

	// Then: only the common task matches, its missing baseline grade is explicit, and mismatched protocol rows stay unpaired.
	if err != nil {
		t.Fatal(err)
	}
	pairwise := got.Pairwise[0]
	if pairwise.MatchedSamples != 1 || pairwise.MatchedGraded != 0 || pairwise.BaselineUngraded != 1 || pairwise.CandidateUngraded != 0 || pairwise.BaselineOnly != 1 || pairwise.CandidateOnly != 1 {
		t.Fatalf("unexpected missing/protocol accounting: %#v", pairwise)
	}
	if !hasDifference(got.Differences, "protocol_fingerprint") || !hasDifference(got.Differences, "protocol.effective_platform") {
		t.Fatalf("protocol differences were not exposed: %#v", got.Differences)
	}
}

func Test_Compare_repeat_summary_requires_same_membership_and_sample_policy(t *testing.T) {
	t.Parallel()

	// Given: three compatible repeats scoring 0, 0.5, and 1 plus a same-handle one-sample policy.
	root := t.TempDir()
	paths := []string{
		writeFixtureRun(t, root, comparisonFixture("run_zero", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateTestFailed, domain.InstanceStateTestFailed})),
		writeFixtureRun(t, root, comparisonFixture("run_half", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded, domain.InstanceStateTestFailed})),
		writeFixtureRun(t, root, comparisonFixture("run_all", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded, domain.InstanceStateSucceeded})),
		writeFixtureRun(t, root, comparisonFixture("run_other_policy", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded})),
	}

	// When: all four explicit runs are compared.
	got, err := Compare(context.Background(), paths)

	// Then: the three two-sample repeats have hand-checked distribution 0.5/0.5/0.5; one-sample stays separate.
	if err != nil {
		t.Fatal(err)
	}
	group := repeatGroupWithRuns(got.RepeatGroups, 3)
	if group == nil || group.Distribution.Mean == nil || math.Abs(*group.Distribution.Mean-0.5) > 1e-12 || group.Distribution.Median == nil || *group.Distribution.Median != 0.5 || group.Distribution.SampleStandardDeviation == nil || math.Abs(*group.Distribution.SampleStandardDeviation-0.5) > 1e-12 {
		t.Fatalf("unexpected repeat distribution: %#v", got.RepeatGroups)
	}
	if len(group.Scores) != 3 || group.Scores[0].Coverage.Graded != 2 || group.Scores[1].Coverage.Graded != 2 || group.Scores[2].Coverage.Graded != 2 {
		t.Fatalf("graded denominators were not retained: %#v", group.Scores)
	}
	singleton := repeatGroupWithRuns(got.RepeatGroups, 1)
	if singleton == nil || singleton.Distribution.SampleStandardDeviation != nil {
		t.Fatalf("single-policy run was pooled or gained standard deviation: %#v", got.RepeatGroups)
	}
}

func Test_Compare_does_not_pair_or_group_different_clean_profile_or_cli_pin(t *testing.T) {
	t.Parallel()

	// Given: identical tasks/model/platform but ordinary versus clean pinned execution protocols.
	root := t.TempDir()
	ordinary := comparisonFixture("run_ordinary", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded})
	ordinary.ExecutionProfile = "ordinary"
	ordinary.CodexVersion = "0.154.0"
	clean := comparisonFixture("run_clean", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded})
	clean.ExecutionProfile = "clean"
	clean.CodexVersion = "0.155.0"

	// When: the runs are compared.
	got, err := Compare(context.Background(), []string{writeFixtureRun(t, root, ordinary), writeFixtureRun(t, root, clean)})

	// Then: run-level agent protocol prevents pairing/grouping while both requested dimensions are exposed.
	if err != nil {
		t.Fatal(err)
	}
	if got.Pairwise[0].MatchedSamples != 0 || got.Pairwise[0].BaselineOnly != 1 || got.Pairwise[0].CandidateOnly != 1 || len(got.RepeatGroups) != 2 {
		t.Fatalf("incompatible execution profiles were pooled: %#v", got)
	}
	if !hasDifference(got.Differences, "requested.execution_profile") || !hasDifference(got.Differences, "requested.cli_version") {
		t.Fatalf("profile/version differences missing: %#v", got.Differences)
	}
}

func Test_Compare_rejects_duplicate_run_id_instead_of_counting_a_copy_as_repeat(t *testing.T) {
	t.Parallel()

	// Given: the exact same run path is supplied twice.
	runPath := writeFixtureRun(t, t.TempDir(), comparisonFixture("run_duplicate", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded}))

	// When: comparison is requested.
	_, err := Compare(context.Background(), []string{runPath, runPath})

	// Then: one run cannot become two observations merely by repeating its argument.
	if err == nil || !strings.Contains(err.Error(), "duplicate run_id") {
		t.Fatalf("expected duplicate run_id error, got %v", err)
	}
}

func Test_Compare_orders_double_digit_samples_by_ordinal(t *testing.T) {
	t.Parallel()

	// Given: ten explicit samples of one task in each run.
	states := make([]domain.InstanceState, 10)
	for index := range states {
		states[index] = domain.InstanceStateSucceeded
	}
	root := t.TempDir()
	baseline := writeFixtureRun(t, root, comparisonFixture("run_base_ten", platform.TargetAuto, states))
	candidate := writeFixtureRun(t, root, comparisonFixture("run_candidate_ten", platform.TargetAuto, states))

	// When: paired details are built.
	got, err := Compare(context.Background(), []string{baseline, candidate})

	// Then: sample 10 follows sample 9 rather than sample 1.
	if err != nil {
		t.Fatal(err)
	}
	for index, pair := range got.Pairwise[0].Pairs {
		if pair.SampleIndex != index+1 {
			t.Fatalf("pair %d has sample index %d", index, pair.SampleIndex)
		}
	}
}

func comparisonFixture(id string, target platform.Target, states []domain.InstanceState) fixtureRun {
	return fixtureRun{
		ID: id, Name: "same-handle repeat", CreatedAt: time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC),
		Model: "same-handle", Effort: "high", RequestedPlatform: target, SamplesPerCase: len(states),
		Cases: []fixtureCase{{ID: "case-a", Suite: "suite-a", TaskFingerprint: strings.Repeat("a", 64), ProtocolFingerprint: strings.Repeat("b", 64), EffectivePlatform: platform.PlatformLinuxARM64, Samples: states}},
	}
}

func hasDifference(differences []ParameterDifference, parameter string) bool {
	for _, difference := range differences {
		if difference.Parameter == parameter {
			return true
		}
	}
	return false
}

func repeatGroupWithRuns(groups []RepeatGroup, count int) *RepeatGroup {
	for index := range groups {
		if len(groups[index].Scores) == count {
			return &groups[index]
		}
	}
	return nil
}
