package localrunner

import (
	"fmt"
	"math"
	"strings"
	"time"

	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-core/usage"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func buildAttemptRecord(runDir string, instance store.Instance, attempt store.Attempt, result store.InstanceResult, artifacts []store.Artifact, endedAt time.Time, source store.AttemptSource) (store.AttemptRecord, error) {
	observations, err := telemetry.ReadObservations(runfs.AttemptDir(runDir, instance.InstanceID, attempt.AttemptID))
	if err != nil {
		return store.AttemptRecord{}, err
	}
	usageObservations := usage.Observations{FinalTelemetry: telemetryMetrics(observations.Final), LiveTelemetry: telemetryMetrics(observations.Live)}
	if err := addDeclaredResultUsage(&usageObservations, result.Usage, result.UsageSources); err != nil {
		return store.AttemptRecord{}, err
	}
	resolved := usage.Resolve(usageObservations)
	result.Usage = resolved.Metrics
	result.UsageSources = resolved.Sources
	if source.Kind == "" {
		source.Kind = store.AttemptWorkCurrent
	}
	if endedAt.IsZero() {
		return store.AttemptRecord{}, fmt.Errorf("attempt ended_at is required")
	}
	resolvedModel := cloneString(result.ResolvedProviderModel)
	if resolvedModel != nil {
		trimmed := strings.TrimSpace(*resolvedModel)
		resolvedModel = &trimmed
	}
	if (resolvedModel == nil && result.ResolvedProviderModelSource != "") || (resolvedModel != nil && (*resolvedModel == "" || result.ResolvedProviderModelSource != store.ProviderModelSourceResponse)) {
		return store.AttemptRecord{}, fmt.Errorf("resolved provider model requires provider_response provenance")
	}
	return store.AttemptRecord{
		SchemaVersion:               store.AttemptRecordSchemaVersion,
		RunID:                       instance.RunID,
		InstanceID:                  instance.InstanceID,
		AttemptID:                   attempt.AttemptID,
		Source:                      source,
		StartedAt:                   attempt.CreatedAt,
		EndedAt:                     endedAt,
		ResolvedImage:               strings.TrimSpace(instance.Case.Image),
		ResolvedContainerPlatform:   result.ResolvedContainerPlatform,
		ResolvedProviderModel:       resolvedModel,
		ResolvedProviderModelSource: result.ResolvedProviderModelSource,
		ObservationCoverage:         store.AttemptObservationCoverage{Trajectory: strings.TrimSpace(result.Trajectory) != "", FinalTelemetry: observations.Final != nil, LiveTelemetry: observations.Live != nil},
		Usage:                       buildAttemptUsage(resolved, observations),
		Timing:                      buildAttemptTiming(attempt.CreatedAt, endedAt, result),
		Termination:                 cloneTermination(result.Termination),
		Result:                      result,
		Artifacts:                   normalizeAttemptArtifacts(instance.RunID, instance.InstanceID, attempt.AttemptID, artifacts),
	}, nil
}

func addDeclaredResultUsage(observations *usage.Observations, metrics *usage.Metrics, sources usage.FieldSources) error {
	if metrics == nil {
		return nil
	}
	if err := addDeclaredUsageField(observations, metrics.InputTokens, sources.InputTokens, func(metrics *usage.Metrics) **int64 { return &metrics.InputTokens }); err != nil {
		return fmt.Errorf("input_tokens source: %w", err)
	}
	if err := addDeclaredUsageField(observations, metrics.OutputTokens, sources.OutputTokens, func(metrics *usage.Metrics) **int64 { return &metrics.OutputTokens }); err != nil {
		return fmt.Errorf("output_tokens source: %w", err)
	}
	if err := addDeclaredUsageField(observations, metrics.CachedInputTokens, sources.CachedInputTokens, func(metrics *usage.Metrics) **int64 { return &metrics.CachedInputTokens }); err != nil {
		return fmt.Errorf("cached_input_tokens source: %w", err)
	}
	if err := addDeclaredUsageField(observations, metrics.ToolCalls, sources.ToolCalls, func(metrics *usage.Metrics) **int64 { return &metrics.ToolCalls }); err != nil {
		return fmt.Errorf("tool_calls source: %w", err)
	}
	return nil
}

func addDeclaredUsageField(observations *usage.Observations, value *int64, source usage.Source, field func(*usage.Metrics) **int64) error {
	if value == nil {
		return nil
	}
	if source == usage.SourceUnknown {
		source = usage.SourceLegacyResult
	}
	var metrics **usage.Metrics
	switch source {
	case usage.SourceTrajectory:
		metrics = &observations.Trajectory
	case usage.SourceFinalTelemetry:
		metrics = &observations.FinalTelemetry
	case usage.SourceLiveTelemetry:
		metrics = &observations.LiveTelemetry
	case usage.SourceLegacyResult:
		metrics = &observations.LegacyResult
	default:
		return fmt.Errorf("unsupported usage source %q", source)
	}
	if *metrics == nil {
		*metrics = &usage.Metrics{}
	}
	destination := field(*metrics)
	if *destination == nil || **destination < 0 {
		*destination = cloneInt64(value)
	}
	return nil
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneTermination(value *store.AgentTermination) *store.AgentTermination {
	if value == nil {
		return nil
	}
	copy := *value
	copy.Limit = cloneInt64(value.Limit)
	copy.Observed = cloneInt64(value.Observed)
	copy.Overshoot = cloneInt64(value.Overshoot)
	copy.DeadlineSeconds = cloneInt64(value.DeadlineSeconds)
	copy.AgentElapsedMS = cloneInt64(value.AgentElapsedMS)
	return &copy
}

func telemetryMetrics(snapshot *telemetry.Snapshot) *usage.Metrics {
	if snapshot == nil {
		return nil
	}
	return usage.Clone(&usage.Metrics{InputTokens: snapshot.Tokens.InputTokens, OutputTokens: snapshot.Tokens.OutputTokens, CachedInputTokens: snapshot.Tokens.CachedInputTokens})
}

func buildAttemptUsage(resolved usage.Resolution, observations telemetry.Observations) store.AttemptUsage {
	result := store.AttemptUsage{}
	if resolved.Metrics != nil {
		result.InputTokens = store.AttemptUsageField{Value: cloneInt64(resolved.Metrics.InputTokens), Source: resolved.Sources.InputTokens}
		result.OutputTokens = store.AttemptUsageField{Value: cloneInt64(resolved.Metrics.OutputTokens), Source: resolved.Sources.OutputTokens}
		result.CachedInputTokens = store.AttemptUsageField{Value: cloneInt64(resolved.Metrics.CachedInputTokens), Source: resolved.Sources.CachedInputTokens}
		result.ToolCalls = store.AttemptUsageField{Value: cloneInt64(resolved.Metrics.ToolCalls), Source: resolved.Sources.ToolCalls}
		if resolved.Metrics.InputTokens != nil && resolved.Metrics.OutputTokens != nil {
			total := *resolved.Metrics.InputTokens + *resolved.Metrics.OutputTokens
			if *resolved.Metrics.InputTokens > math.MaxInt64-*resolved.Metrics.OutputTokens {
				total = math.MaxInt64
			}
			totalSource := resolved.Sources.InputTokens
			if totalSource != resolved.Sources.OutputTokens {
				totalSource = usage.SourceMixed
			}
			result.TotalTokens = store.AttemptUsageField{Value: &total, Source: totalSource}
		}
	}
	if observations.Final != nil && observations.Final.Tokens.ReasoningOutputTokens != nil {
		result.ReasoningOutputTokens = store.AttemptUsageField{Value: cloneInt64(observations.Final.Tokens.ReasoningOutputTokens), Source: usage.SourceFinalTelemetry}
	} else if observations.Live != nil && observations.Live.Tokens.ReasoningOutputTokens != nil {
		result.ReasoningOutputTokens = store.AttemptUsageField{Value: cloneInt64(observations.Live.Tokens.ReasoningOutputTokens), Source: usage.SourceLiveTelemetry}
	}
	return result
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func buildAttemptTiming(startedAt, endedAt time.Time, result store.InstanceResult) store.AttemptTiming {
	graderStart := result.OracleStartedAt
	if graderStart == nil {
		graderStart = result.TestStartedAt
	}
	graderEnd := result.TestEndedAt
	if graderEnd == nil {
		graderEnd = result.OracleEndedAt
	}
	return store.AttemptTiming{Provisioning: buildAttemptSpan(timePointer(startedAt), result.ProvisionedAt), Agent: buildAttemptSpan(result.AgentStartedAt, result.AgentEndedAt), Grader: buildAttemptSpan(graderStart, graderEnd)}
}

func buildAttemptSpan(startedAt, endedAt *time.Time) store.AttemptSpan {
	span := store.AttemptSpan{StartedAt: startedAt, EndedAt: endedAt}
	if startedAt != nil && endedAt != nil && !endedAt.Before(*startedAt) {
		duration := endedAt.Sub(*startedAt).Milliseconds()
		span.DurationMS = &duration
	}
	return span
}

func timePointer(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	copy := value
	return &copy
}

func normalizeAttemptArtifacts(runID, instanceID, attemptID string, artifacts []store.Artifact) []store.Artifact {
	if len(artifacts) == 0 {
		return nil
	}
	result := make([]store.Artifact, len(artifacts))
	for index, artifact := range artifacts {
		artifact.RunID = runID
		artifact.InstanceID = instanceID
		artifact.AttemptID = attemptID
		result[index] = artifact
	}
	return result
}
