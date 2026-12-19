package runhistory

import (
	"sort"
	"strconv"
	"strings"
)

type repeatMembership struct {
	TaskFingerprint     string `json:"task_fingerprint"`
	ProtocolFingerprint string `json:"protocol_fingerprint"`
	EffectivePlatform   string `json:"effective_platform"`
	Samples             int    `json:"samples"`
}

type repeatPolicy struct {
	Requested               RequestedConfiguration `json:"requested"`
	Mode                    string                 `json:"mode"`
	MaxConcurrency          int                    `json:"max_concurrency"`
	FailFast                bool                   `json:"fail_fast"`
	RetryCount              int                    `json:"retry_count"`
	InstanceTimeoutSecond   int                    `json:"instance_timeout_seconds"`
	SamplesPerCase          int                    `json:"samples_per_case"`
	AgentBudget             *AgentBudget           `json:"agent_budget"`
	ObservedAgentVersions   []string               `json:"observed_agent_versions"`
	ObservedVersionCoverage FieldCoverage          `json:"observed_version_coverage"`
	Membership              []repeatMembership     `json:"membership"`
}

func buildRepeatGroups(runs []Run) []RepeatGroup {
	groups := make(map[string]*RepeatGroup)
	for _, run := range runs {
		fingerprint := repeatPolicyFingerprint(run)
		group, exists := groups[fingerprint]
		if !exists {
			group = &RepeatGroup{PolicyFingerprint: fingerprint, Requested: run.Requested, Scores: []RepeatRunScore{}}
			groups[fingerprint] = group
		}
		group.Scores = append(group.Scores, RepeatRunScore{RunID: run.ID, Path: run.Path, Coverage: run.Grades, Proportion: cloneFloat(run.Success.Proportion)})
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]RepeatGroup, 0, len(keys))
	for _, key := range keys {
		group := groups[key]
		values := make([]float64, 0, len(group.Scores))
		missing := 0
		for _, score := range group.Scores {
			if score.Proportion == nil {
				missing++
				continue
			}
			values = append(values, *score.Proportion)
		}
		group.Distribution = summarize(values, missing)
		result = append(result, *group)
	}
	return result
}

func repeatPolicyFingerprint(run Run) string {
	membership := make([]repeatMembership, 0, len(run.Cases))
	for _, item := range run.Cases {
		if !item.Identity.Available {
			return "missing-identity:" + run.ID + ":" + run.Path
		}
		platform := ""
		if item.Identity.Protocol.EffectivePlatform != nil {
			platform = *item.Identity.Protocol.EffectivePlatform
		} else {
			platform = samplePlatforms(item.Samples)
		}
		membership = append(membership, repeatMembership{
			TaskFingerprint: item.Identity.TaskFingerprint, ProtocolFingerprint: item.Identity.ProtocolFingerprint,
			EffectivePlatform: platform, Samples: item.Scheduled,
		})
	}
	sort.Slice(membership, func(i, j int) bool {
		left := membership[i].TaskFingerprint + membership[i].ProtocolFingerprint + membership[i].EffectivePlatform + strconv.Itoa(membership[i].Samples)
		right := membership[j].TaskFingerprint + membership[j].ProtocolFingerprint + membership[j].EffectivePlatform + strconv.Itoa(membership[j].Samples)
		return left < right
	})
	payload := repeatPolicy{
		Requested: run.Requested, Mode: run.Execution.Mode, MaxConcurrency: run.Execution.MaxConcurrency,
		FailFast: run.Execution.FailFast, RetryCount: run.Execution.RetryCount,
		InstanceTimeoutSecond: run.Execution.InstanceTimeoutSeconds, SamplesPerCase: run.Execution.SamplesPerCase,
		AgentBudget: run.Execution.AgentBudget, ObservedAgentVersions: run.ObservedAgentVersions,
		ObservedVersionCoverage: run.ObservedAgentVersionCoverage, Membership: membership,
	}
	fingerprint := canonicalFingerprint(payload)
	if fingerprint == "" {
		return "unavailable:" + run.ID + ":" + run.Path
	}
	return fingerprint
}

func samplePlatforms(samples []Sample) string {
	values := make(map[string]struct{})
	for _, sample := range samples {
		if sample.ActualPlatform != nil {
			values[*sample.ActualPlatform] = struct{}{}
		}
	}
	return strings.Join(sortedSet(values), ",")
}

func cloneFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
