package store

import "time"

const ErrorCodeAgentBudgetStop = "AGENT_BUDGET_STOP"

type AgentTerminationKind string

const (
	AgentTerminationObservedLimit AgentTerminationKind = "observed_limit"
	AgentTerminationDeadline      AgentTerminationKind = "deadline"
)

type AgentLimitField string

const (
	AgentLimitInputTokens  AgentLimitField = "input_tokens"
	AgentLimitOutputTokens AgentLimitField = "output_tokens"
	AgentLimitTotalTokens  AgentLimitField = "total_tokens"
)

type AgentTermination struct {
	Kind            AgentTerminationKind `json:"kind"`
	LimitField      AgentLimitField      `json:"limit_field,omitempty"`
	Limit           *int64               `json:"limit,omitempty"`
	Observed        *int64               `json:"observed,omitempty"`
	Overshoot       *int64               `json:"overshoot,omitempty"`
	DeadlineSeconds *int64               `json:"deadline_seconds,omitempty"`
	AgentElapsedMS  *int64               `json:"agent_elapsed_ms,omitempty"`
	ObservedAt      time.Time            `json:"observed_at"`
	StopEnforced    bool                 `json:"stop_enforced"`
}
