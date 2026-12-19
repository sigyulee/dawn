package usage

import "testing"

func TestResolve_uses_fieldwise_precedence_without_summing_sources(t *testing.T) {
	// Given
	trajectory := &Metrics{InputTokens: int64Pointer(100)}
	finalTelemetry := &Metrics{
		InputTokens:       int64Pointer(90),
		OutputTokens:      int64Pointer(20),
		CachedInputTokens: int64Pointer(40),
	}
	liveTelemetry := &Metrics{
		OutputTokens: int64Pointer(15),
		ToolCalls:    int64Pointer(2),
	}

	// When
	resolved := Resolve(Observations{
		Trajectory:     trajectory,
		FinalTelemetry: finalTelemetry,
		LiveTelemetry:  liveTelemetry,
	})

	// Then
	if resolved.Metrics == nil || *resolved.Metrics.InputTokens != 100 || *resolved.Metrics.OutputTokens != 20 || *resolved.Metrics.CachedInputTokens != 40 || *resolved.Metrics.ToolCalls != 2 {
		t.Fatalf("unexpected resolved metrics: %#v", resolved.Metrics)
	}
	if resolved.Sources.InputTokens != SourceTrajectory || resolved.Sources.OutputTokens != SourceFinalTelemetry || resolved.Sources.CachedInputTokens != SourceFinalTelemetry || resolved.Sources.ToolCalls != SourceLiveTelemetry {
		t.Fatalf("unexpected field sources: %+v", resolved.Sources)
	}
}

func TestResolve_preserves_unknown_fields_and_cached_input_subset(t *testing.T) {
	// Given
	finalTelemetry := &Metrics{InputTokens: int64Pointer(10), CachedInputTokens: int64Pointer(99)}

	// When
	resolved := Resolve(Observations{FinalTelemetry: finalTelemetry})

	// Then
	if resolved.Metrics == nil || resolved.Metrics.OutputTokens != nil || *resolved.Metrics.CachedInputTokens != 10 {
		t.Fatalf("unknown output or cached subset contract lost: %#v", resolved.Metrics)
	}
	if resolved.Sources.OutputTokens != SourceUnknown || resolved.Sources.CachedInputTokens != SourceFinalTelemetry {
		t.Fatalf("unexpected field sources: %+v", resolved.Sources)
	}
}

func TestResolve_ignores_negative_higher_precedence_observation(t *testing.T) {
	// Given
	trajectory := &Metrics{InputTokens: int64Pointer(-1)}
	finalTelemetry := &Metrics{InputTokens: int64Pointer(10)}

	// When
	resolved := Resolve(Observations{Trajectory: trajectory, FinalTelemetry: finalTelemetry})

	// Then
	if resolved.Metrics == nil || resolved.Metrics.InputTokens == nil || *resolved.Metrics.InputTokens != 10 || resolved.Sources.InputTokens != SourceFinalTelemetry {
		t.Fatalf("negative observation blocked valid fallback: %+v", resolved)
	}
}

func TestResolve_uses_legacy_result_only_after_live_telemetry(t *testing.T) {
	// Given
	liveTelemetry := &Metrics{InputTokens: int64Pointer(12)}
	legacyResult := &Metrics{InputTokens: int64Pointer(7), OutputTokens: int64Pointer(4)}

	// When
	resolved := Resolve(Observations{LiveTelemetry: liveTelemetry, LegacyResult: legacyResult})

	// Then
	if resolved.Metrics == nil || resolved.Metrics.InputTokens == nil || *resolved.Metrics.InputTokens != 12 || resolved.Sources.InputTokens != SourceLiveTelemetry {
		t.Fatalf("legacy result outranked live telemetry: %+v", resolved)
	}
	if resolved.Metrics.OutputTokens == nil || *resolved.Metrics.OutputTokens != 4 || resolved.Sources.OutputTokens != SourceLegacyResult {
		t.Fatalf("missing field did not fall back to legacy result: %+v", resolved)
	}
}

func int64Pointer(value int64) *int64 {
	return &value
}
