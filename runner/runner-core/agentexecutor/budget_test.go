package agentexecutor

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-core/usage"
)

func TestExecuteInstance_stops_agent_on_observed_input_limit_without_infra_failure(t *testing.T) {
	// Given
	var mutex sync.Mutex
	deleteCalls := 0
	trajectoryCalls := 0
	telemetryCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/v1/state":
			_ = json.NewEncoder(w).Encode(map[string]any{"paths": map[string]any{"root": "/dawn"}})
		case request.Method == http.MethodPut && request.URL.Path == "/v1/agent-definition":
			w.WriteHeader(http.StatusCreated)
		case request.Method == http.MethodPut && request.URL.Path == "/v1/agent-config":
			w.WriteHeader(http.StatusCreated)
		case request.Method == http.MethodPost && request.URL.Path == "/v1/agent/install":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "installed"})
		case request.Method == http.MethodPost && request.URL.Path == "/v1/run":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"run_id": "agent-run", "state": "running"})
		case request.Method == http.MethodGet && request.URL.Path == "/v1/run":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "running"})
		case request.Method == http.MethodGet && request.URL.Path == "/v1/run/telemetry":
			mutex.Lock()
			telemetryCalls++
			inputTokens := 105
			if telemetryCalls > 1 {
				inputTokens = 112
			}
			mutex.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"run_id": "agent-run",
				"status": "live",
				"source": "synthetic",
				"tokens": map[string]any{"input_tokens": inputTokens, "output_tokens": 12, "cached_input_tokens": 80, "reasoning_output_tokens": 7},
			})
		case request.Method == http.MethodGet && request.URL.Path == "/v1/run/trajectory":
			mutex.Lock()
			trajectoryCalls++
			mutex.Unlock()
			http.Error(w, "no complete trajectory", http.StatusConflict)
		case request.Method == http.MethodDelete && request.URL.Path == "/v1/run":
			mutex.Lock()
			deleteCalls++
			mutex.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "idle"})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.AgentBudget = &runbundle.AgentBudget{ObservedInputTokens: 100}
	executor, err := New(Config{BaseURL: server.URL, ArtifactRoot: t.TempDir(), PollInterval: 5 * time.Millisecond})
	if err != nil {
		t.Fatalf("new executor: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	// When
	result, _, err := executor.ExecuteInstance(ctx, store.Run{RunID: "run", Bundle: bundle}, store.Instance{InstanceID: "instance", Case: bundle.ResolvedSnapshot.Cases[0]}, func(domain.InstanceState) error { return nil })

	// Then
	if err != nil {
		t.Fatalf("budget stop returned infrastructure error: %v", err)
	}
	if result.Termination == nil || result.Termination.Kind != store.AgentTerminationObservedLimit || result.Termination.LimitField != store.AgentLimitInputTokens || result.Termination.Observed == nil || *result.Termination.Observed != 112 || result.Termination.Overshoot == nil || *result.Termination.Overshoot != 12 {
		t.Fatalf("budget termination metadata mismatch: %+v", result.Termination)
	}
	if result.FinalState.IsTerminal() {
		t.Fatalf("budget stop preempted grader result with %s", result.FinalState)
	}
	if result.Usage == nil || result.Usage.InputTokens == nil || *result.Usage.InputTokens != 112 || result.Usage.OutputTokens == nil || *result.Usage.OutputTokens != 12 {
		t.Fatalf("observed usage not retained: %+v", result.Usage)
	}
	if result.UsageSources.InputTokens != usage.SourceLiveTelemetry || result.UsageSources.OutputTokens != usage.SourceLiveTelemetry {
		t.Fatalf("usage provenance mismatch: %+v", result.UsageSources)
	}
	if result.AgentEndedAt == nil || result.AgentEndedAt.Before(result.Termination.ObservedAt) {
		t.Fatalf("agent end timestamp precedes final budget observation: ended=%v observed=%v", result.AgentEndedAt, result.Termination.ObservedAt)
	}
	mutex.Lock()
	defer mutex.Unlock()
	if deleteCalls < 2 || trajectoryCalls != 0 {
		t.Fatalf("agent was not stopped cleanly before grading: delete=%d trajectory=%d", deleteCalls, trajectoryCalls)
	}
}

func TestWaitForExitWithBudget_surfaces_telemetry_persistence_failure_with_observed_stop(t *testing.T) {
	// Given
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1/run":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "running"})
		case "/v1/run/telemetry":
			_ = json.NewEncoder(w).Encode(map[string]any{"run_id": "agent-run", "status": "live", "tokens": map[string]any{"input_tokens": 101}})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()
	executor, err := New(Config{BaseURL: server.URL, ArtifactRoot: t.TempDir(), PollInterval: 5 * time.Millisecond})
	if err != nil {
		t.Fatalf("new executor: %v", err)
	}
	executor.artifactRoot = filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(executor.artifactRoot, []byte("occupied"), 0o600); err != nil {
		t.Fatalf("create invalid artifact root: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	// When
	_, _, termination, err := executor.waitForExitWithBudget(ctx, "agent-run", time.Now().UTC(), time.Now().UTC(), runbundle.AgentBudget{ObservedInputTokens: 100})

	// Then
	var persistenceErr *TelemetryPersistenceError
	if termination == nil || termination.Kind != store.AgentTerminationObservedLimit || !errors.As(err, &persistenceErr) {
		t.Fatalf("observed stop/persistence error lost: termination=%+v err=%T %v", termination, err, err)
	}
}

func TestExecuteInstance_parent_cancellation_retains_observed_stop_and_returns_cancellation(t *testing.T) {
	// Given
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/v1/state":
			_ = json.NewEncoder(w).Encode(map[string]any{"paths": map[string]any{"root": "/dawn"}})
		case request.Method == http.MethodPut && request.URL.Path == "/v1/agent-definition":
			w.WriteHeader(http.StatusCreated)
		case request.Method == http.MethodPut && request.URL.Path == "/v1/agent-config":
			w.WriteHeader(http.StatusCreated)
		case request.Method == http.MethodPost && request.URL.Path == "/v1/agent/install":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "installed"})
		case request.Method == http.MethodPost && request.URL.Path == "/v1/run":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"run_id": "agent-run", "state": "running"})
		case request.Method == http.MethodGet && request.URL.Path == "/v1/run":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "running"})
		case request.Method == http.MethodGet && request.URL.Path == "/v1/run/telemetry":
			_ = json.NewEncoder(w).Encode(map[string]any{"run_id": "agent-run", "status": "live", "tokens": map[string]any{"input_tokens": 101}})
		case request.Method == http.MethodDelete && request.URL.Path == "/v1/run":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "idle"})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.AgentBudget = &runbundle.AgentBudget{ObservedInputTokens: 100}
	executor, err := New(Config{BaseURL: server.URL, ArtifactRoot: t.TempDir(), PollInterval: 5 * time.Millisecond})
	if err != nil {
		t.Fatalf("new executor: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// When
	result, _, err := executor.ExecuteInstance(ctx, store.Run{RunID: "run", Bundle: bundle}, store.Instance{InstanceID: "instance", Case: bundle.ResolvedSnapshot.Cases[0]}, func(state domain.InstanceState) error {
		if state == domain.InstanceStateAgentCollecting {
			cancel()
			return context.Canceled
		}
		return nil
	})

	// Then
	if !errors.Is(err, context.Canceled) || result.Termination == nil || result.Termination.Kind != store.AgentTerminationObservedLimit {
		t.Fatalf("parent cancellation or observed stop lost: result=%+v err=%v", result, err)
	}
}

func TestObservedTermination_total_is_input_plus_output_only(t *testing.T) {
	// Given
	snapshot := telemetry.Snapshot{
		ObservedAt: time.Unix(100, 0).UTC(),
		Tokens: telemetry.TokenUsage{
			InputTokens:           budgetInt64Pointer(80),
			OutputTokens:          budgetInt64Pointer(30),
			CachedInputTokens:     budgetInt64Pointer(70),
			ReasoningOutputTokens: budgetInt64Pointer(25),
			TotalTokens:           budgetInt64Pointer(205),
		},
	}

	// When
	termination := observedTermination(snapshot, runbundle.AgentBudget{ObservedTotalTokens: 100})

	// Then
	if termination == nil || termination.Observed == nil || *termination.Observed != 110 || termination.Overshoot == nil || *termination.Overshoot != 10 {
		t.Fatalf("cached/reasoning tokens were double counted: %+v", termination)
	}
}

func TestObservedTermination_total_saturates_instead_of_overflowing(t *testing.T) {
	// Given
	snapshot := telemetry.Snapshot{Tokens: telemetry.TokenUsage{InputTokens: budgetInt64Pointer(math.MaxInt64), OutputTokens: budgetInt64Pointer(1)}}

	// When
	termination := observedTermination(snapshot, runbundle.AgentBudget{ObservedTotalTokens: math.MaxInt64})

	// Then
	if termination == nil || termination.Observed == nil || *termination.Observed != math.MaxInt64 || termination.Overshoot == nil || *termination.Overshoot != 0 {
		t.Fatalf("total token overflow bypassed observed stop: %+v", termination)
	}
}

func TestWaitForExitWithBudget_marks_expired_agent_deadline(t *testing.T) {
	// Given
	executor, err := New(Config{BaseURL: "http://127.0.0.1:1", ArtifactRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("new executor: %v", err)
	}
	startedAt := time.Now().UTC().Add(-2 * time.Second)

	// When
	_, _, termination, err := executor.waitForExitWithBudget(context.Background(), "agent-run", startedAt, startedAt, runbundle.AgentBudget{DeadlineSeconds: 1})

	// Then
	if err != nil || termination == nil || termination.Kind != store.AgentTerminationDeadline || termination.DeadlineSeconds == nil || *termination.DeadlineSeconds != 1 || termination.AgentElapsedMS == nil || *termination.AgentElapsedMS < 1_000 {
		t.Fatalf("deadline not classified: termination=%+v err=%v", termination, err)
	}
}

func budgetInt64Pointer(value int64) *int64 {
	return &value
}
