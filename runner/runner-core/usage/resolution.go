package usage

type Source string

const (
	SourceUnknown        Source = ""
	SourceTrajectory     Source = "trajectory"
	SourceFinalTelemetry Source = "final_telemetry"
	SourceLiveTelemetry  Source = "live_telemetry"
	SourceLegacyResult   Source = "legacy_result"
	SourceMixed          Source = "mixed"
)

type FieldSources struct {
	InputTokens       Source `json:"input_tokens,omitempty"`
	OutputTokens      Source `json:"output_tokens,omitempty"`
	CachedInputTokens Source `json:"cached_input_tokens,omitempty"`
	ToolCalls         Source `json:"tool_calls,omitempty"`
}

type Observations struct {
	Trajectory     *Metrics
	FinalTelemetry *Metrics
	LiveTelemetry  *Metrics
	LegacyResult   *Metrics
}

type Resolution struct {
	Metrics *Metrics
	Sources FieldSources
}

func Resolve(observations Observations) Resolution {
	metrics := &Metrics{}
	sources := FieldSources{}
	ordered := []struct {
		metrics *Metrics
		source  Source
	}{
		{metrics: observations.Trajectory, source: SourceTrajectory},
		{metrics: observations.FinalTelemetry, source: SourceFinalTelemetry},
		{metrics: observations.LiveTelemetry, source: SourceLiveTelemetry},
		{metrics: observations.LegacyResult, source: SourceLegacyResult},
	}
	for _, observation := range ordered {
		if observation.metrics == nil {
			continue
		}
		resolveField(&metrics.InputTokens, &sources.InputTokens, observation.metrics.InputTokens, observation.source)
		resolveField(&metrics.OutputTokens, &sources.OutputTokens, observation.metrics.OutputTokens, observation.source)
		resolveField(&metrics.CachedInputTokens, &sources.CachedInputTokens, observation.metrics.CachedInputTokens, observation.source)
		resolveField(&metrics.ToolCalls, &sources.ToolCalls, observation.metrics.ToolCalls, observation.source)
	}
	if metrics.InputTokens != nil && metrics.CachedInputTokens != nil && *metrics.CachedInputTokens > *metrics.InputTokens {
		*metrics.CachedInputTokens = *metrics.InputTokens
	}
	if !Known(metrics) {
		metrics = nil
	}
	return Resolution{Metrics: metrics, Sources: sources}
}

func resolveField(destination **int64, source *Source, candidate *int64, candidateSource Source) {
	if *destination != nil || candidate == nil || *candidate < 0 {
		return
	}
	value := *candidate
	*destination = &value
	*source = candidateSource
}
