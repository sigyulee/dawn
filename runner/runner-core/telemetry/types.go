// Package telemetry describes credential-free, best-effort live agent measurements.
package telemetry

import "time"

type Status string

const (
	StatusLive        Status = "live"
	StatusStale       Status = "stale"
	StatusUnavailable Status = "unavailable"
	StatusFinal       Status = "final"
)

type TokenUsage struct {
	InputTokens           *int64 `json:"input_tokens,omitempty"`
	OutputTokens          *int64 `json:"output_tokens,omitempty"`
	CachedInputTokens     *int64 `json:"cached_input_tokens,omitempty"`
	ReasoningOutputTokens *int64 `json:"reasoning_output_tokens,omitempty"`
	TotalTokens           *int64 `json:"total_tokens,omitempty"`
}

type ContextUsage struct {
	InputTokens  *int64 `json:"input_tokens,omitempty"`
	WindowTokens *int64 `json:"window_tokens,omitempty"`
}

type RateLimitWindow struct {
	Name               string     `json:"name"`
	UsedPercent        *float64   `json:"used_percent,omitempty"`
	WindowDurationMins *int64     `json:"window_duration_mins,omitempty"`
	ResetsAt           *time.Time `json:"resets_at,omitempty"`
}

type Snapshot struct {
	RunID            string            `json:"run_id,omitempty"`
	AttemptStartedAt time.Time         `json:"attempt_started_at"`
	ObservedAt       time.Time         `json:"observed_at"`
	Status           Status            `json:"status"`
	Source           string            `json:"source"`
	Tokens           TokenUsage        `json:"tokens"`
	Context          ContextUsage      `json:"context"`
	RateLimits       []RateLimitWindow `json:"rate_limits,omitempty"`
}

const (
	Filename      = "telemetry.json"
	LiveFilename  = "telemetry-live.json"
	FinalFilename = "telemetry-final.json"
)
