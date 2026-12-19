package runbundle

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestValidate_accepts_disabled_and_positive_agent_budget(t *testing.T) {
	// Given
	disabled := validBundle()
	configured := validBundle()
	configured.ResolvedSnapshot.Execution.AgentBudget = &AgentBudget{
		DeadlineSeconds:     60,
		ObservedInputTokens: 8_000,
	}

	// When
	disabledErr := Validate(disabled)
	configuredErr := Validate(configured)

	// Then
	if disabledErr != nil || configuredErr != nil {
		t.Fatalf("valid budgets rejected: disabled=%v configured=%v", disabledErr, configuredErr)
	}
}

func TestValidate_rejects_agent_budget_without_positive_limit(t *testing.T) {
	// Given
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.AgentBudget = &AgentBudget{}

	// When
	err := Validate(bundle)

	// Then
	if err == nil || !strings.Contains(err.Error(), "agent_budget") {
		t.Fatalf("expected agent_budget error, got %v", err)
	}
}

func TestValidate_rejects_negative_agent_budget_limit(t *testing.T) {
	// Given
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.AgentBudget = &AgentBudget{ObservedOutputTokens: -1}

	// When
	err := Validate(bundle)

	// Then
	if err == nil || !strings.Contains(err.Error(), "observed_output_tokens") {
		t.Fatalf("expected observed_output_tokens error, got %v", err)
	}
}

func TestValidate_rejects_agent_deadline_that_overflows_duration(t *testing.T) {
	// Given
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.AgentBudget = &AgentBudget{DeadlineSeconds: int(math.MaxInt64/int64(time.Second)) + 1}

	// When
	err := Validate(bundle)

	// Then
	if err == nil || !strings.Contains(err.Error(), "deadline_seconds") {
		t.Fatalf("expected deadline overflow error, got %v", err)
	}
}

func TestCloneForRerunExact_deep_copies_agent_budget(t *testing.T) {
	// Given
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.AgentBudget = &AgentBudget{ObservedTotalTokens: 30_000}

	// When
	clone := CloneForRerunExact(bundle, "bun_new", time.Unix(100, 0).UTC(), "run_source")
	bundle.ResolvedSnapshot.Execution.AgentBudget.ObservedTotalTokens = 1

	// Then
	if clone.ResolvedSnapshot.Execution.AgentBudget == nil || clone.ResolvedSnapshot.Execution.AgentBudget.ObservedTotalTokens != 30_000 {
		t.Fatalf("agent budget was not independently cloned: %#v", clone.ResolvedSnapshot.Execution.AgentBudget)
	}
}
