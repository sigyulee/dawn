package runhistory

import (
	"sort"
	"strings"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func projectIdentity(item runbundle.Case) CaseIdentity {
	provenance := item.Provenance
	if provenance == nil {
		return CaseIdentity{OriginalSuite: suiteName(item), OriginalCaseID: originalCaseID(item), Protocol: ProtocolParameters{TestCommand: []string{}}}
	}
	effective := string(provenance.Protocol.ImagePlatform)
	if effective == "" {
		effective = string(item.ImagePlatform)
	}
	return CaseIdentity{
		Available:           provenance.TaskContentFingerprintSHA256 != "" && provenance.ProtocolFingerprintSHA256 != "",
		TaskFingerprint:     provenance.TaskContentFingerprintSHA256,
		ProtocolFingerprint: provenance.ProtocolFingerprintSHA256,
		OriginalSuite:       provenance.OriginalSuite,
		OriginalCaseID:      provenance.OriginalCaseID,
		AdapterVersion:      provenance.AdapterVersion,
		Source: SourceIdentity{
			Kind: string(provenance.Source.Kind), RepositoryURL: provenance.Source.RepositoryURL,
			Revision: provenance.Source.Revision, DatasetRevision: provenance.Source.DatasetRevision,
			ContentSHA256: provenance.Source.ContentSHA256,
		},
		Content: ContentIdentity{
			PromptSHA256: provenance.PromptSHA256, TestsSHA256: provenance.TestsSHA256,
			GraderSHA256: provenance.GraderSHA256, EnvironmentSHA256: provenance.EnvironmentSHA256,
			ImageDigest: provenance.ImageDigest,
		},
		Protocol: ProtocolParameters{
			TestCommand: append([]string(nil), provenance.Protocol.TestCommand...), AgentCwd: provenance.Protocol.AgentCwd,
			TestCwd: provenance.Protocol.TestCwd, TestTimeoutSeconds: provenance.Protocol.TestTimeoutSeconds,
			EffectivePlatform: stringPointer(effective), ResolvedImageDigest: provenance.Protocol.ResolvedImageDigest,
		},
	}
}

func suiteName(item runbundle.Case) string {
	if item.Provenance != nil && strings.TrimSpace(item.Provenance.OriginalSuite) != "" {
		return strings.TrimSpace(item.Provenance.OriginalSuite)
	}
	if strings.TrimSpace(item.SuiteName) != "" {
		return strings.TrimSpace(item.SuiteName)
	}
	return "unknown"
}

func originalCaseID(item runbundle.Case) string {
	if strings.TrimSpace(item.OriginalCaseID) != "" {
		return strings.TrimSpace(item.OriginalCaseID)
	}
	return strings.TrimSpace(item.CaseID)
}

func projectBudget(budget *runbundle.AgentBudget) *AgentBudget {
	if budget == nil {
		return nil
	}
	return &AgentBudget{
		DeadlineSeconds: budget.DeadlineSeconds, ObservedInputTokens: budget.ObservedInputTokens,
		ObservedOutputTokens: budget.ObservedOutputTokens, ObservedTotalTokens: budget.ObservedTotalTokens,
	}
}

func gradeForState(state domain.InstanceState) *bool {
	switch state {
	case domain.InstanceStateSucceeded:
		value := true
		return &value
	case domain.InstanceStateTestFailed:
		value := false
		return &value
	default:
		return nil
	}
}

func successRate(successes, total int) SuccessRate {
	rate := SuccessRate{Successes: successes, Total: total, Wilson95: wilson95(successes, total)}
	if total > 0 {
		proportion := float64(successes) / float64(total)
		rate.Proportion = &proportion
	}
	return rate
}

func sortedStateCounts(counts map[domain.InstanceState]int) []StateCount {
	states := make([]string, 0, len(counts))
	for state := range counts {
		states = append(states, string(state))
	}
	sort.Strings(states)
	result := make([]StateCount, 0, len(states))
	for _, raw := range states {
		state := domain.InstanceState(raw)
		result = append(result, StateCount{State: state, Count: counts[state]})
	}
	return result
}

func durationBetween(start, end *time.Time) *int64 {
	if start == nil || end == nil {
		return nil
	}
	milliseconds := end.Sub(*start).Milliseconds()
	return &milliseconds
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func stringPointer(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	copy := value
	return &copy
}
