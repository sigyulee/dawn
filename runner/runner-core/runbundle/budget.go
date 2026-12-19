package runbundle

import (
	"fmt"
	"math"
	"time"
)

// AgentBudget is an optional, per-attempt agent execution policy. Token limits
// are observed cumulative counters; polling can exceed a configured value.
// Cached input is included in input tokens and reasoning is included in output.
type AgentBudget struct {
	DeadlineSeconds      int   `json:"deadline_seconds,omitempty"`
	ObservedInputTokens  int64 `json:"observed_input_tokens,omitempty"`
	ObservedOutputTokens int64 `json:"observed_output_tokens,omitempty"`
	ObservedTotalTokens  int64 `json:"observed_total_tokens,omitempty"`
}

func validateAgentBudget(budget *AgentBudget) error {
	if budget == nil {
		return nil
	}
	if budget.DeadlineSeconds < 0 {
		return fmt.Errorf("deadline_seconds must be >= 0")
	}
	if int64(budget.DeadlineSeconds) > math.MaxInt64/int64(time.Second) {
		return fmt.Errorf("deadline_seconds exceeds time.Duration")
	}
	if budget.ObservedInputTokens < 0 {
		return fmt.Errorf("observed_input_tokens must be >= 0")
	}
	if budget.ObservedOutputTokens < 0 {
		return fmt.Errorf("observed_output_tokens must be >= 0")
	}
	if budget.ObservedTotalTokens < 0 {
		return fmt.Errorf("observed_total_tokens must be >= 0")
	}
	if budget.DeadlineSeconds == 0 && budget.ObservedInputTokens == 0 && budget.ObservedOutputTokens == 0 && budget.ObservedTotalTokens == 0 {
		return fmt.Errorf("at least one agent budget limit must be > 0")
	}
	return nil
}
