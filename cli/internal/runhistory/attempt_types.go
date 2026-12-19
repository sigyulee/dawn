package runhistory

import (
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
)

type AttemptCoverage string

const (
	AttemptCoverageMissing  AttemptCoverage = "missing"
	AttemptCoveragePartial  AttemptCoverage = "partial"
	AttemptCoverageComplete AttemptCoverage = "complete"
)

type AttemptSummary struct {
	Coverage              AttemptCoverage        `json:"coverage"`
	CurrentAttempts       int                    `json:"current_attempts"`
	CarriedAttempts       int                    `json:"carried_attempts"`
	InputTokens           ObservedTotal          `json:"input_tokens"`
	OutputTokens          ObservedTotal          `json:"output_tokens"`
	CachedInputTokens     ObservedTotal          `json:"cached_input_tokens"`
	TotalTokens           ObservedTotal          `json:"total_tokens"`
	ToolCalls             ObservedTotal          `json:"tool_calls"`
	ReasoningOutputTokens ObservedTotal          `json:"reasoning_output_tokens"`
	Cache                 CachePercentage        `json:"cache"`
	Timings               AttemptTimings         `json:"timings"`
	Records               []AttemptRecordSummary `json:"records"`
}

type ObservedTotal struct {
	Value            *int64 `json:"value"`
	ObservedAttempts int    `json:"observed_attempts"`
	MissingAttempts  int    `json:"missing_attempts"`
}

type CachePercentage struct {
	Percentage           *float64 `json:"percentage"`
	ObservedInputTokens  *int64   `json:"observed_input_tokens"`
	ObservedCachedTokens *int64   `json:"observed_cached_tokens"`
	ObservedAttempts     int      `json:"observed_attempts"`
	MissingAttempts      int      `json:"missing_attempts"`
}

type AttemptTimings struct {
	Provisioning ObservedTotal `json:"provisioning_ms"`
	Agent        ObservedTotal `json:"agent_ms"`
	Grader       ObservedTotal `json:"grader_ms"`
}

type ArtifactReference struct {
	InstanceID string `json:"instance_id"`
	AttemptID  string `json:"attempt_id"`
	Role       string `json:"role"`
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	ByteSize   int64  `json:"byte_size"`
}

type AttemptRecordSummary struct {
	RunID                 string                  `json:"run_id"`
	InstanceID            string                  `json:"instance_id"`
	AttemptID             string                  `json:"attempt_id"`
	Kind                  string                  `json:"kind"`
	Source                *AttemptSourceReference `json:"source"`
	StartedAt             time.Time               `json:"started_at"`
	EndedAt               time.Time               `json:"ended_at"`
	FinalState            domain.InstanceState    `json:"final_state"`
	ResolvedProviderModel *string                 `json:"resolved_provider_model"`
	ActualPlatform        *string                 `json:"actual_platform"`
	Usage                 AttemptUsageValues      `json:"usage"`
	Timing                AttemptTimingValues     `json:"timing"`
	Termination           *TerminationSummary     `json:"termination"`
}

type AttemptSourceReference struct {
	RunID      string `json:"run_id"`
	InstanceID string `json:"instance_id"`
	AttemptID  string `json:"attempt_id"`
}

type AttemptUsageValues struct {
	InputTokens           *int64 `json:"input_tokens"`
	OutputTokens          *int64 `json:"output_tokens"`
	CachedInputTokens     *int64 `json:"cached_input_tokens"`
	TotalTokens           *int64 `json:"total_tokens"`
	ToolCalls             *int64 `json:"tool_calls"`
	ReasoningOutputTokens *int64 `json:"reasoning_output_tokens"`
}

type AttemptTimingValues struct {
	ProvisioningMS *int64 `json:"provisioning_ms"`
	AgentMS        *int64 `json:"agent_ms"`
	GraderMS       *int64 `json:"grader_ms"`
}

type TerminationSummary struct {
	Kind            string     `json:"kind"`
	LimitField      string     `json:"limit_field"`
	Limit           *int64     `json:"limit"`
	Observed        *int64     `json:"observed"`
	Overshoot       *int64     `json:"overshoot"`
	DeadlineSeconds *int64     `json:"deadline_seconds"`
	AgentElapsedMS  *int64     `json:"agent_elapsed_ms"`
	ObservedAt      *time.Time `json:"observed_at"`
	StopEnforced    bool       `json:"stop_enforced"`
}
