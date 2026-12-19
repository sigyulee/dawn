package runhistory

import (
	"math"
	"sort"

	"dawn.local/dawn/runner/runner-core/store"
)

type attemptProjection struct {
	Summary          AttemptSummary
	Models           []string
	Platforms        []string
	Artifacts        []ArtifactReference
	ActualByInstance map[string]string
}

func summarizeAttempts(runPath string, records []store.AttemptRecord) attemptProjection {
	projection := attemptProjection{
		Summary: AttemptSummary{Coverage: AttemptCoverageMissing, Records: []AttemptRecordSummary{}},
		Models:  []string{}, Platforms: []string{}, Artifacts: []ArtifactReference{},
		ActualByInstance: make(map[string]string),
	}
	if len(records) == 0 {
		return projection
	}
	projection.Summary.Coverage = AttemptCoverageComplete
	models := make(map[string]struct{})
	platforms := make(map[string]struct{})
	for _, record := range records {
		projection.Summary.Records = append(projection.Summary.Records, projectAttemptRecord(record))
		if record.ResolvedProviderModel != nil {
			models[*record.ResolvedProviderModel] = struct{}{}
		}
		if record.ResolvedContainerPlatform != "" {
			value := string(record.ResolvedContainerPlatform)
			platforms[value] = struct{}{}
			projection.ActualByInstance[record.InstanceID] = value
		}
		projection.Artifacts = append(projection.Artifacts, safeArtifactReferences(runPath, record)...)
		if record.Source.Kind == store.AttemptWorkCarried {
			projection.Summary.CarriedAttempts++
			continue
		}
		projection.Summary.CurrentAttempts++
		addObserved(&projection.Summary.InputTokens, record.Usage.InputTokens.Value)
		addObserved(&projection.Summary.OutputTokens, record.Usage.OutputTokens.Value)
		addObserved(&projection.Summary.CachedInputTokens, record.Usage.CachedInputTokens.Value)
		addObserved(&projection.Summary.TotalTokens, record.Usage.TotalTokens.Value)
		addObserved(&projection.Summary.ToolCalls, record.Usage.ToolCalls.Value)
		addObserved(&projection.Summary.ReasoningOutputTokens, record.Usage.ReasoningOutputTokens.Value)
		addObserved(&projection.Summary.Timings.Provisioning, record.Timing.Provisioning.DurationMS)
		addObserved(&projection.Summary.Timings.Agent, record.Timing.Agent.DurationMS)
		addObserved(&projection.Summary.Timings.Grader, record.Timing.Grader.DurationMS)
		addCacheObservation(&projection.Summary.Cache, record.Usage.InputTokens.Value, record.Usage.CachedInputTokens.Value)
	}
	if attemptSummaryHasMissing(projection.Summary) {
		projection.Summary.Coverage = AttemptCoveragePartial
	}
	if projection.Summary.Cache.ObservedInputTokens != nil && *projection.Summary.Cache.ObservedInputTokens > 0 {
		percentage := float64(*projection.Summary.Cache.ObservedCachedTokens) / float64(*projection.Summary.Cache.ObservedInputTokens) * 100
		projection.Summary.Cache.Percentage = &percentage
	}
	projection.Models = sortedSet(models)
	projection.Platforms = sortedSet(platforms)
	sort.Slice(projection.Artifacts, func(i, j int) bool {
		left, right := projection.Artifacts[i], projection.Artifacts[j]
		if left.InstanceID != right.InstanceID {
			return left.InstanceID < right.InstanceID
		}
		if left.AttemptID != right.AttemptID {
			return left.AttemptID < right.AttemptID
		}
		if left.Role != right.Role {
			return left.Role < right.Role
		}
		return left.Path < right.Path
	})
	return projection
}

func addObserved(total *ObservedTotal, value *int64) {
	if value == nil {
		total.MissingAttempts++
		return
	}
	total.ObservedAttempts++
	if total.Value == nil {
		zero := int64(0)
		total.Value = &zero
	}
	*total.Value = saturatingAdd(*total.Value, *value)
}

func addCacheObservation(cache *CachePercentage, input, cached *int64) {
	if input == nil || cached == nil {
		cache.MissingAttempts++
		return
	}
	cache.ObservedAttempts++
	if cache.ObservedInputTokens == nil {
		inputZero, cachedZero := int64(0), int64(0)
		cache.ObservedInputTokens = &inputZero
		cache.ObservedCachedTokens = &cachedZero
	}
	*cache.ObservedInputTokens = saturatingAdd(*cache.ObservedInputTokens, *input)
	*cache.ObservedCachedTokens = saturatingAdd(*cache.ObservedCachedTokens, *cached)
}

func attemptSummaryHasMissing(summary AttemptSummary) bool {
	fields := []ObservedTotal{summary.InputTokens, summary.OutputTokens, summary.CachedInputTokens, summary.TotalTokens, summary.ToolCalls, summary.Timings.Provisioning, summary.Timings.Agent, summary.Timings.Grader}
	for _, field := range fields {
		if field.MissingAttempts > 0 {
			return true
		}
	}
	return false
}

func sortedSet(values map[string]struct{}) []string {
	items := make([]string, 0, len(values))
	for value := range values {
		items = append(items, value)
	}
	sort.Strings(items)
	return items
}

func saturatingAdd(left, right int64) int64 {
	if right > 0 && left > math.MaxInt64-right {
		return math.MaxInt64
	}
	return left + right
}
