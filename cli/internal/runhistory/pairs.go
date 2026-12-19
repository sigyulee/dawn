package runhistory

import (
	"fmt"
	"sort"

	"dawn.local/dawn/runner/runner-core/domain"
)

type comparableSample struct {
	Case   CaseSummary
	Sample Sample
}

type pairProtocol struct {
	AgentDefinition       string       `json:"agent_definition"`
	AgentConfig           string       `json:"agent_config"`
	ExecutionProfile      string       `json:"execution_profile"`
	CLIVersion            string       `json:"cli_version"`
	Mode                  string       `json:"mode"`
	MaxConcurrency        int          `json:"max_concurrency"`
	FailFast              bool         `json:"fail_fast"`
	RetryCount            int          `json:"retry_count"`
	InstanceTimeoutSecond int          `json:"instance_timeout_seconds"`
	SamplesPerCase        int          `json:"samples_per_case"`
	AgentBudget           *AgentBudget `json:"agent_budget"`
}

func comparePair(baseline, candidate Run) (PairwiseComparison, error) {
	result := PairwiseComparison{BaselineRunID: baseline.ID, CandidateRunID: candidate.ID, StateTransitions: []StateTransition{}, Pairs: []SamplePair{}}
	baselineIndex, baselineMissing, err := indexComparableSamples(baseline)
	if err != nil {
		return PairwiseComparison{}, err
	}
	candidateIndex, candidateMissing, err := indexComparableSamples(candidate)
	if err != nil {
		return PairwiseComparison{}, err
	}
	result.BaselineIdentityMissing = baselineMissing
	result.CandidateIdentityMissing = candidateMissing
	keys := sortedSampleKeys(baselineIndex)
	stateCounts := make(map[string]int)
	var deltaSum float64
	for _, key := range keys {
		base := baselineIndex[key]
		other, exists := candidateIndex[key]
		if !exists {
			result.BaselineOnly++
			continue
		}
		delete(candidateIndex, key)
		result.MatchedSamples++
		stateCounts[string(base.Sample.State)+"\x00"+string(other.Sample.State)]++
		pair := samplePair(base, other)
		result.Pairs = append(result.Pairs, pair)
		switch {
		case base.Sample.Grade == nil && other.Sample.Grade == nil:
			result.BothUngraded++
		case base.Sample.Grade == nil:
			result.BaselineUngraded++
		case other.Sample.Grade == nil:
			result.CandidateUngraded++
		default:
			result.MatchedGraded++
			deltaSum += *pair.Delta
			addGradeTransition(&result.Transitions, *base.Sample.Grade, *other.Sample.Grade)
		}
	}
	result.CandidateOnly = len(candidateIndex)
	result.StateTransitions = projectStateTransitions(stateCounts)
	if result.MatchedGraded > 0 {
		delta := deltaSum / float64(result.MatchedGraded)
		result.PairedDelta = &delta
		mcnemar := exactMcNemar(result.Transitions.PassToFail, result.Transitions.FailToPass)
		result.McNemar = &mcnemar
	}
	return result, nil
}

func indexComparableSamples(run Run) (map[string]comparableSample, int, error) {
	index := make(map[string]comparableSample)
	missing := 0
	protocol := pairProtocolFingerprint(run)
	for _, item := range run.Cases {
		for _, sample := range item.Samples {
			key, ok := comparableSampleKey(protocol, item, sample)
			if !ok {
				missing++
				continue
			}
			if _, exists := index[key]; exists {
				return nil, 0, fmt.Errorf("run %q has duplicate comparable task/protocol/sample identity", run.ID)
			}
			index[key] = comparableSample{Case: item, Sample: sample}
		}
	}
	return index, missing, nil
}

func comparableSampleKey(runProtocol string, item CaseSummary, sample Sample) (string, bool) {
	if runProtocol == "" || !item.Identity.Available {
		return "", false
	}
	platform := ""
	if item.Identity.Protocol.EffectivePlatform != nil {
		platform = *item.Identity.Protocol.EffectivePlatform
	} else if sample.ActualPlatform != nil {
		platform = *sample.ActualPlatform
	}
	observedVersion := ""
	if sample.ObservedAgentVersion != nil {
		observedVersion = *sample.ObservedAgentVersion
	}
	return runProtocol + "\x00" + item.Identity.TaskFingerprint + "\x00" + item.Identity.ProtocolFingerprint + "\x00" + platform + "\x00" + observedVersion + "\x00" + fmt.Sprintf("%09d", sample.SampleIndex), true
}

func pairProtocolFingerprint(run Run) string {
	return canonicalFingerprint(pairProtocol{
		AgentDefinition: run.Requested.AgentDefinition, AgentConfig: run.Requested.AgentConfig,
		ExecutionProfile: run.Requested.ExecutionProfile, CLIVersion: run.Requested.CLIVersion,
		Mode: run.Execution.Mode, MaxConcurrency: run.Execution.MaxConcurrency, FailFast: run.Execution.FailFast,
		RetryCount: run.Execution.RetryCount, InstanceTimeoutSecond: run.Execution.InstanceTimeoutSeconds,
		SamplesPerCase: run.Execution.SamplesPerCase, AgentBudget: run.Execution.AgentBudget,
	})
}

func samplePair(baseline, candidate comparableSample) SamplePair {
	pair := SamplePair{
		TaskFingerprint: baseline.Case.Identity.TaskFingerprint, ProtocolFingerprint: baseline.Case.Identity.ProtocolFingerprint,
		Suite: baseline.Case.Identity.OriginalSuite, OriginalCaseID: baseline.Case.Identity.OriginalCaseID,
		SampleIndex: baseline.Sample.SampleIndex, BaselineState: baseline.Sample.State, CandidateState: candidate.Sample.State,
		BaselineGrade: cloneBool(baseline.Sample.Grade), CandidateGrade: cloneBool(candidate.Sample.Grade),
	}
	if baseline.Sample.Grade != nil && candidate.Sample.Grade != nil {
		delta := boolScore(*candidate.Sample.Grade) - boolScore(*baseline.Sample.Grade)
		pair.Delta = &delta
	}
	return pair
}

func addGradeTransition(counts *GradeTransitions, baseline, candidate bool) {
	switch {
	case baseline && candidate:
		counts.PassToPass++
	case baseline:
		counts.PassToFail++
	case candidate:
		counts.FailToPass++
	default:
		counts.FailToFail++
	}
}

func projectStateTransitions(counts map[string]int) []StateTransition {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]StateTransition, 0, len(keys))
	for _, key := range keys {
		separator := 0
		for separator < len(key) && key[separator] != 0 {
			separator++
		}
		result = append(result, StateTransition{Baseline: domain.InstanceState(key[:separator]), Candidate: domain.InstanceState(key[separator+1:]), Count: counts[key]})
	}
	return result
}

func sortedSampleKeys(index map[string]comparableSample) []string {
	keys := make([]string, 0, len(index))
	for key := range index {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func cloneBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func boolScore(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
