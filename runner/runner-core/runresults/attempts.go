package runresults

import (
	"math"
	"reflect"

	"dawn.local/dawn/runner/runner-core/store"
)

type AttemptCoverage string

const (
	AttemptCoverageMissing  AttemptCoverage = "missing"
	AttemptCoveragePartial  AttemptCoverage = "partial"
	AttemptCoverageComplete AttemptCoverage = "complete"
)

type AttemptUsageField struct {
	Value           *int64 `json:"value,omitempty"`
	KnownAttempts   int    `json:"known_attempts"`
	MissingAttempts int    `json:"missing_attempts"`
}

type AllAttemptUsage struct {
	Coverage          AttemptCoverage   `json:"coverage"`
	CurrentAttempts   int               `json:"current_attempts"`
	CarriedAttempts   int               `json:"carried_attempts"`
	Conflicts         []AttemptIdentity `json:"conflicts,omitempty"`
	InputTokens       AttemptUsageField `json:"input_tokens"`
	OutputTokens      AttemptUsageField `json:"output_tokens"`
	CachedInputTokens AttemptUsageField `json:"cached_input_tokens"`
	TotalTokens       AttemptUsageField `json:"total_tokens"`
	ToolCalls         AttemptUsageField `json:"tool_calls"`
	Timings           AllAttemptTimings `json:"timings"`
}

type AttemptIdentity struct {
	RunID      string `json:"run_id"`
	InstanceID string `json:"instance_id"`
	AttemptID  string `json:"attempt_id"`
}

type AttemptIdentityConflictError struct {
	RunID      string
	InstanceID string
	AttemptID  string
}

func (e *AttemptIdentityConflictError) Error() string {
	return "conflicting immutable attempt records for " + e.RunID + "/" + e.InstanceID + "/" + e.AttemptID
}

type AttemptDurationField struct {
	TotalMS         *int64 `json:"total_ms,omitempty"`
	KnownAttempts   int    `json:"known_attempts"`
	MissingAttempts int    `json:"missing_attempts"`
}

type AllAttemptTimings struct {
	Provisioning AttemptDurationField `json:"provisioning"`
	Agent        AttemptDurationField `json:"agent"`
	Grader       AttemptDurationField `json:"grader"`
}

func aggregateAttemptsChecked(attempts []store.AttemptRecord) (AllAttemptUsage, error) {
	aggregate := AllAttemptUsage{Coverage: AttemptCoverageMissing}
	if len(attempts) == 0 {
		return aggregate, nil
	}
	aggregate.Coverage = AttemptCoverageComplete
	unique, conflicted := uniqueAttemptRecords(attempts)
	for _, attempt := range unique {
		identity := attemptIdentity(attempt)
		if _, conflict := conflicted[identity]; conflict {
			aggregate.Conflicts = append(aggregate.Conflicts, identity)
			continue
		}
		if attempt.Source.Kind == store.AttemptWorkCarried {
			aggregate.CarriedAttempts++
			continue
		}
		aggregate.CurrentAttempts++
		addAttemptUsageField(&aggregate.InputTokens, attempt.Usage.InputTokens.Value)
		addAttemptUsageField(&aggregate.OutputTokens, attempt.Usage.OutputTokens.Value)
		addAttemptUsageField(&aggregate.CachedInputTokens, attempt.Usage.CachedInputTokens.Value)
		addAttemptUsageField(&aggregate.TotalTokens, attempt.Usage.TotalTokens.Value)
		addAttemptUsageField(&aggregate.ToolCalls, attempt.Usage.ToolCalls.Value)
		addAttemptDurationField(&aggregate.Timings.Provisioning, attempt.Timing.Provisioning.DurationMS)
		addAttemptDurationField(&aggregate.Timings.Agent, attempt.Timing.Agent.DurationMS)
		addAttemptDurationField(&aggregate.Timings.Grader, attempt.Timing.Grader.DurationMS)
	}
	if aggregate.InputTokens.MissingAttempts > 0 || aggregate.OutputTokens.MissingAttempts > 0 || aggregate.CachedInputTokens.MissingAttempts > 0 || aggregate.TotalTokens.MissingAttempts > 0 || aggregate.ToolCalls.MissingAttempts > 0 || aggregate.Timings.Provisioning.MissingAttempts > 0 || aggregate.Timings.Agent.MissingAttempts > 0 || aggregate.Timings.Grader.MissingAttempts > 0 {
		aggregate.Coverage = AttemptCoveragePartial
	}
	if len(aggregate.Conflicts) == 0 {
		return aggregate, nil
	}
	aggregate.Coverage = AttemptCoveragePartial
	first := aggregate.Conflicts[0]
	return aggregate, &AttemptIdentityConflictError{RunID: first.RunID, InstanceID: first.InstanceID, AttemptID: first.AttemptID}
}

func uniqueAttemptRecords(attempts []store.AttemptRecord) ([]store.AttemptRecord, map[AttemptIdentity]struct{}) {
	unique := make([]store.AttemptRecord, 0, len(attempts))
	indexByIdentity := make(map[AttemptIdentity]int, len(attempts))
	conflicted := make(map[AttemptIdentity]struct{})
	for _, attempt := range attempts {
		identity := attemptIdentity(attempt)
		index, seen := indexByIdentity[identity]
		if !seen {
			indexByIdentity[identity] = len(unique)
			unique = append(unique, attempt)
			continue
		}
		if reflect.DeepEqual(unique[index], attempt) {
			continue
		}
		if _, alreadyConflicted := conflicted[identity]; alreadyConflicted {
			continue
		}
		conflicted[identity] = struct{}{}
	}
	return unique, conflicted
}

func attemptIdentity(attempt store.AttemptRecord) AttemptIdentity {
	return AttemptIdentity{RunID: attempt.RunID, InstanceID: attempt.InstanceID, AttemptID: attempt.AttemptID}
}

func addAttemptDurationField(field *AttemptDurationField, value *int64) {
	if value == nil {
		field.MissingAttempts++
		return
	}
	field.KnownAttempts++
	if field.TotalMS == nil {
		field.TotalMS = aggregateInt64Ptr(0)
	}
	*field.TotalMS = saturatingAdd(*field.TotalMS, *value)
}

func addAttemptUsageField(field *AttemptUsageField, value *int64) {
	if value == nil {
		field.MissingAttempts++
		return
	}
	field.KnownAttempts++
	if field.Value == nil {
		field.Value = aggregateInt64Ptr(0)
	}
	*field.Value = saturatingAdd(*field.Value, *value)
}

func saturatingAdd(left, right int64) int64 {
	if right > 0 && left > math.MaxInt64-right {
		return math.MaxInt64
	}
	return left + right
}

func aggregateInt64Ptr(value int64) *int64 {
	return &value
}
