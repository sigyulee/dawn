package runhistory

import (
	"sort"
	"strings"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runresults"
)

func projectRun(records loadedRunRecords) Run {
	attemptProjection := summarizeAttempts(records.Path, records.Attempts)
	createdAt := records.Bundle.CreatedAt
	if records.Manifest.CreatedAt != nil && !records.Manifest.CreatedAt.IsZero() {
		createdAt = *records.Manifest.CreatedAt
	}
	cases := projectCases(records.Bundle, records.Results, attemptProjection.ActualByInstance)
	observedVersions, observedVersionCoverage := projectObservedVersions(records.Results)
	scheduled, graded, successes := 0, 0, 0
	for _, item := range cases {
		scheduled += item.Scheduled
		graded += item.Graded
		successes += item.Success.Successes
	}
	name := strings.TrimSpace(records.Bundle.ResolvedSnapshot.Name)
	if name == "" {
		name = records.Results.RunID
	}
	execution := records.Bundle.ResolvedSnapshot.Execution
	return Run{
		SchemaVersion: ReportSchemaVersion,
		ID:            records.Results.RunID,
		Path:          records.Path,
		Name:          name,
		CreatedAt:     createdAt.UTC(),
		StartedAt:     cloneTime(records.Manifest.StartedAt),
		EndedAt:       cloneTime(records.Manifest.EndedAt),
		State:         records.Manifest.State,
		Requested:     requestedConfiguration(records.Bundle.ResolvedSnapshot.Agent),
		Execution: ExecutionParameters{
			Mode: string(execution.Mode), MaxConcurrency: execution.MaxConcurrency, FailFast: execution.FailFast,
			RetryCount: execution.RetryCount, InstanceTimeoutSeconds: execution.InstanceTimeoutSecond,
			SamplesPerCase: execution.SamplesPerCase, AgentBudget: projectBudget(execution.AgentBudget),
			RequestedPlatform: string(execution.TargetPlatform),
		},
		Grades:                       GradeCoverage{Scheduled: scheduled, Graded: graded, Ungraded: scheduled - graded},
		Success:                      successRate(successes, graded),
		Suites:                       projectSuites(cases),
		Cases:                        cases,
		Attempts:                     attemptProjection.Summary,
		Timing:                       RunTiming{WallMS: durationBetween(records.Manifest.StartedAt, records.Manifest.EndedAt), Preparation: records.Preparation},
		ResolvedModels:               attemptProjection.Models,
		ResolvedPlatforms:            attemptProjection.Platforms,
		ObservedAgentVersions:        observedVersions,
		ObservedAgentVersionCoverage: observedVersionCoverage,
		Artifacts:                    attemptProjection.Artifacts,
	}
}

func projectCases(bundle runbundle.Bundle, results runresults.Summary, actualByInstance map[string]string) []CaseSummary {
	caseByID := make(map[string]runbundle.Case, len(bundle.ResolvedSnapshot.Cases))
	for _, item := range bundle.ResolvedSnapshot.Cases {
		caseByID[item.CaseID] = item
	}
	instances := append([]runresults.InstanceSummary(nil), results.Instances...)
	sort.Slice(instances, func(i, j int) bool {
		if instances[i].CaseOrdinal == instances[j].CaseOrdinal {
			return instances[i].SampleIndex < instances[j].SampleIndex
		}
		return instances[i].CaseOrdinal < instances[j].CaseOrdinal
	})
	indexes := make(map[string]int, len(caseByID))
	cases := make([]CaseSummary, 0, len(caseByID))
	for _, instance := range instances {
		bundleCase := caseByID[instance.CaseID]
		index, exists := indexes[instance.CaseID]
		if !exists {
			index = len(cases)
			indexes[instance.CaseID] = index
			cases = append(cases, CaseSummary{CaseID: instance.CaseID, Suite: suiteName(bundleCase), Identity: projectIdentity(bundleCase), Samples: []Sample{}})
		}
		grade := gradeForState(instance.FinalState)
		actualPlatform := stringPointer(actualByInstance[instance.InstanceID])
		cases[index].Samples = append(cases[index].Samples, Sample{
			InstanceID: instance.InstanceID, InstanceKey: instance.InstanceKey, SampleIndex: instance.SampleIndex,
			State: instance.FinalState, Grade: grade, InfraFailureReason: cloneString(instance.InfraFailureReason),
			RuntimeMS: instance.RuntimeMS, ActualPlatform: actualPlatform, ObservedAgentVersion: observedExactVersion(instance.InstalledVersion),
		})
	}
	for index := range cases {
		finalizeCase(&cases[index])
	}
	return cases
}

func projectObservedVersions(results runresults.Summary) ([]string, FieldCoverage) {
	versions := make(map[string]struct{})
	coverage := FieldCoverage{}
	for _, instance := range results.Instances {
		version := observedExactVersion(instance.InstalledVersion)
		if version == nil {
			coverage.Missing++
			continue
		}
		coverage.Observed++
		versions[*version] = struct{}{}
	}
	return sortedSet(versions), coverage
}

func observedExactVersion(value string) *string {
	if !exactNumericVersion(value) {
		return nil
	}
	return stringPointer(strings.TrimSpace(value))
}

func finalizeCase(item *CaseSummary) {
	states := make(map[domain.InstanceState]int)
	successes := 0
	for _, sample := range item.Samples {
		states[sample.State]++
		if sample.Grade != nil {
			item.Graded++
			if *sample.Grade {
				successes++
			}
		}
	}
	item.Scheduled = len(item.Samples)
	item.Ungraded = item.Scheduled - item.Graded
	item.States = sortedStateCounts(states)
	item.Success = successRate(successes, item.Graded)
}

func projectSuites(cases []CaseSummary) []SuiteSummary {
	byName := make(map[string]*SuiteSummary)
	for _, item := range cases {
		suite, exists := byName[item.Suite]
		if !exists {
			suite = &SuiteSummary{Name: item.Suite}
			byName[item.Suite] = suite
		}
		suite.Scheduled += item.Scheduled
		suite.Graded += item.Graded
		suite.Ungraded += item.Ungraded
		suite.Success.Successes += item.Success.Successes
		suite.Success.Total += item.Success.Total
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]SuiteSummary, 0, len(names))
	for _, name := range names {
		item := *byName[name]
		states := make(map[domain.InstanceState]int)
		for _, c := range cases {
			if c.Suite == name {
				for _, state := range c.States {
					states[state.State] += state.Count
				}
			}
		}
		item.States = sortedStateCounts(states)
		item.Success = successRate(item.Success.Successes, item.Success.Total)
		result = append(result, item)
	}
	return result
}
