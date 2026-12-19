package store

import (
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/usage"
)

const AttemptRecordSchemaVersion = "dawn.attempt/v1"

type ProviderModelSource string

const ProviderModelSourceResponse ProviderModelSource = "provider_response"

type ContainerPlatform string

type AttemptWorkKind string

const (
	AttemptWorkCurrent AttemptWorkKind = "current"
	AttemptWorkCarried AttemptWorkKind = "carried"
)

type AttemptSource struct {
	Kind       AttemptWorkKind `json:"kind"`
	RunID      string          `json:"run_id,omitempty"`
	InstanceID string          `json:"instance_id,omitempty"`
	AttemptID  string          `json:"attempt_id,omitempty"`
}

type AttemptUsageField struct {
	Value  *int64       `json:"value,omitempty"`
	Source usage.Source `json:"source,omitempty"`
}

type AttemptUsage struct {
	InputTokens           AttemptUsageField `json:"input_tokens"`
	OutputTokens          AttemptUsageField `json:"output_tokens"`
	CachedInputTokens     AttemptUsageField `json:"cached_input_tokens"`
	TotalTokens           AttemptUsageField `json:"total_tokens"`
	ToolCalls             AttemptUsageField `json:"tool_calls"`
	ReasoningOutputTokens AttemptUsageField `json:"reasoning_output_tokens"`
}

type AttemptSpan struct {
	StartedAt  *time.Time `json:"started_at,omitempty"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	DurationMS *int64     `json:"duration_ms,omitempty"`
}

type AttemptTiming struct {
	Provisioning AttemptSpan `json:"provisioning"`
	Agent        AttemptSpan `json:"agent"`
	Grader       AttemptSpan `json:"grader"`
}

type AttemptObservationCoverage struct {
	Trajectory     bool `json:"trajectory"`
	FinalTelemetry bool `json:"final_telemetry"`
	LiveTelemetry  bool `json:"live_telemetry"`
}

type AttemptLiveRecord struct {
	SchemaVersion string               `json:"schema_version"`
	RunID         string               `json:"run_id"`
	InstanceID    string               `json:"instance_id"`
	AttemptID     string               `json:"attempt_id"`
	StartedAt     time.Time            `json:"started_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
	State         domain.InstanceState `json:"state"`
	ResolvedImage string               `json:"resolved_image,omitempty"`
}

type AttemptRecord struct {
	SchemaVersion               string                     `json:"schema_version"`
	RunID                       string                     `json:"run_id"`
	InstanceID                  string                     `json:"instance_id"`
	AttemptID                   string                     `json:"attempt_id"`
	Source                      AttemptSource              `json:"source"`
	StartedAt                   time.Time                  `json:"started_at"`
	EndedAt                     time.Time                  `json:"ended_at"`
	ResolvedImage               string                     `json:"resolved_image,omitempty"`
	ResolvedContainerPlatform   ContainerPlatform          `json:"resolved_container_platform,omitempty"`
	ResolvedProviderModel       *string                    `json:"resolved_provider_model,omitempty"`
	ResolvedProviderModelSource ProviderModelSource        `json:"resolved_provider_model_source,omitempty"`
	ObservationCoverage         AttemptObservationCoverage `json:"observation_coverage"`
	Usage                       AttemptUsage               `json:"usage"`
	Timing                      AttemptTiming              `json:"timing"`
	Termination                 *AgentTermination          `json:"termination,omitempty"`
	Result                      InstanceResult             `json:"result"`
	Artifacts                   []Artifact                 `json:"artifacts,omitempty"`
}
