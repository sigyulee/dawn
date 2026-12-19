package localrunner

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-core/usage"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func TestBuildAttemptRecord_resolves_each_declared_usage_field_at_its_actual_precedence(t *testing.T) {
	// Given
	runDir := t.TempDir()
	root := runfs.AttemptDir(runDir, "instance", "attempt")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("create attempt directory: %v", err)
	}
	if err := telemetry.Write(root, telemetry.Snapshot{Status: telemetry.StatusLive, Tokens: telemetry.TokenUsage{
		InputTokens:       int64Ptr(7),
		OutputTokens:      int64Ptr(9),
		CachedInputTokens: int64Ptr(5),
	}}); err != nil {
		t.Fatalf("write live telemetry: %v", err)
	}
	if err := telemetry.Write(root, telemetry.Snapshot{Status: telemetry.StatusFinal, Tokens: telemetry.TokenUsage{
		InputTokens:       int64Ptr(99),
		CachedInputTokens: int64Ptr(10),
	}}); err != nil {
		t.Fatalf("write final telemetry: %v", err)
	}
	startedAt := time.Unix(10, 0).UTC()
	result := store.InstanceResult{
		FinalState: domain.InstanceStateSucceeded,
		Trajectory: "trajectory.json",
		Usage: &usage.Metrics{
			InputTokens:  int64Ptr(7),
			OutputTokens: int64Ptr(40),
			ToolCalls:    int64Ptr(3),
		},
		UsageSources: usage.FieldSources{
			InputTokens:       usage.SourceLiveTelemetry,
			OutputTokens:      usage.SourceTrajectory,
			CachedInputTokens: usage.SourceTrajectory,
			ToolCalls:         usage.SourceLegacyResult,
		},
	}

	// When
	record, err := buildAttemptRecord(
		runDir,
		store.Instance{RunID: "run", InstanceID: "instance"},
		store.Attempt{AttemptID: "attempt", CreatedAt: startedAt},
		result,
		nil,
		startedAt.Add(time.Second),
		store.AttemptSource{Kind: store.AttemptWorkCurrent},
	)

	// Then
	if err != nil {
		t.Fatalf("build attempt record: %v", err)
	}
	assertAttemptUsageField(t, record.Usage.InputTokens, 99, usage.SourceFinalTelemetry)
	assertAttemptUsageField(t, record.Usage.OutputTokens, 40, usage.SourceTrajectory)
	assertAttemptUsageField(t, record.Usage.CachedInputTokens, 10, usage.SourceFinalTelemetry)
	assertAttemptUsageField(t, record.Usage.ToolCalls, 3, usage.SourceLegacyResult)
	if record.Result.Usage == nil || record.Result.Usage.InputTokens == nil || *record.Result.Usage.InputTokens != 99 || record.Result.UsageSources.InputTokens != usage.SourceFinalTelemetry || record.Result.UsageSources.OutputTokens != usage.SourceTrajectory || record.Result.UsageSources.CachedInputTokens != usage.SourceFinalTelemetry || record.Result.UsageSources.ToolCalls != usage.SourceLegacyResult {
		t.Fatalf("normalized result usage disagrees with attempt usage: metrics=%+v sources=%+v", record.Result.Usage, record.Result.UsageSources)
	}
}

func TestBuildAttemptRecord_uses_unattributed_legacy_usage_only_after_persisted_telemetry(t *testing.T) {
	// Given
	runDir := t.TempDir()
	root := runfs.AttemptDir(runDir, "instance", "attempt")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("create attempt directory: %v", err)
	}
	if err := telemetry.Write(root, telemetry.Snapshot{Status: telemetry.StatusFinal, Tokens: telemetry.TokenUsage{InputTokens: int64Ptr(99)}}); err != nil {
		t.Fatalf("write final telemetry: %v", err)
	}
	startedAt := time.Unix(20, 0).UTC()
	result := store.InstanceResult{
		FinalState: domain.InstanceStateSucceeded,
		Usage:      &usage.Metrics{InputTokens: int64Ptr(11), OutputTokens: int64Ptr(4)},
	}

	// When
	record, err := buildAttemptRecord(
		runDir,
		store.Instance{RunID: "run", InstanceID: "instance"},
		store.Attempt{AttemptID: "attempt", CreatedAt: startedAt},
		result,
		nil,
		startedAt.Add(time.Second),
		store.AttemptSource{Kind: store.AttemptWorkCurrent},
	)

	// Then
	if err != nil {
		t.Fatalf("build attempt record: %v", err)
	}
	assertAttemptUsageField(t, record.Usage.InputTokens, 99, usage.SourceFinalTelemetry)
	assertAttemptUsageField(t, record.Usage.OutputTokens, 4, usage.SourceLegacyResult)
	if record.ObservationCoverage.Trajectory {
		t.Fatal("legacy result without a trajectory was reported as trajectory coverage")
	}
}

func TestBuildAttemptRecord_does_not_infer_unknown_usage_from_a_trajectory_reference(t *testing.T) {
	// Given
	runDir := t.TempDir()
	root := runfs.AttemptDir(runDir, "instance", "attempt")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("create attempt directory: %v", err)
	}
	if err := telemetry.Write(root, telemetry.Snapshot{Status: telemetry.StatusFinal, Tokens: telemetry.TokenUsage{InputTokens: int64Ptr(99)}}); err != nil {
		t.Fatalf("write final telemetry: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "trajectory-with-different-usage.json"), []byte(`{"final_metrics":{"total_prompt_tokens":888,"total_completion_tokens":777}}`), 0o600); err != nil {
		t.Fatalf("write unrelated trajectory usage: %v", err)
	}
	startedAt := time.Unix(30, 0).UTC()
	result := store.InstanceResult{
		FinalState: domain.InstanceStateSucceeded,
		Trajectory: "trajectory-with-different-usage.json",
		Usage:      &usage.Metrics{InputTokens: int64Ptr(11), OutputTokens: int64Ptr(4)},
	}

	// When
	record, err := buildAttemptRecord(
		runDir,
		store.Instance{RunID: "run", InstanceID: "instance"},
		store.Attempt{AttemptID: "attempt", CreatedAt: startedAt},
		result,
		nil,
		startedAt.Add(time.Second),
		store.AttemptSource{Kind: store.AttemptWorkCurrent},
	)

	// Then
	if err != nil {
		t.Fatalf("build attempt record: %v", err)
	}
	assertAttemptUsageField(t, record.Usage.InputTokens, 99, usage.SourceFinalTelemetry)
	assertAttemptUsageField(t, record.Usage.OutputTokens, 4, usage.SourceLegacyResult)
	if !record.ObservationCoverage.Trajectory {
		t.Fatal("trajectory artifact coverage was lost")
	}
}

func TestBuildAttemptUsage_total_saturates_instead_of_overflowing(t *testing.T) {
	// Given
	resolution := usage.Resolution{
		Metrics: &usage.Metrics{InputTokens: int64Ptr(math.MaxInt64), OutputTokens: int64Ptr(1)},
		Sources: usage.FieldSources{InputTokens: usage.SourceTrajectory, OutputTokens: usage.SourceTrajectory},
	}

	// When
	result := buildAttemptUsage(resolution, telemetry.Observations{})

	// Then
	if result.TotalTokens.Value == nil || *result.TotalTokens.Value != math.MaxInt64 {
		t.Fatalf("attempt total overflowed: %+v", result.TotalTokens)
	}
}

func assertAttemptUsageField(t *testing.T, field store.AttemptUsageField, want int64, source usage.Source) {
	t.Helper()
	if field.Value == nil || *field.Value != want || field.Source != source {
		t.Fatalf("usage field = %+v, want value=%d source=%q", field, want, source)
	}
}
