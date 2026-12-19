package localrunner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/runresults"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-core/usage"
	"dawn.local/dawn/runner/runner-local/runfs"
)

type attemptScriptExecutor struct {
	mu      sync.Mutex
	results []store.InstanceResult
	errors  []error
	calls   int
	started chan struct{}
}

func (e *attemptScriptExecutor) ExecuteInstance(_ context.Context, _ store.Run, _ store.Instance, _ func(domain.InstanceState) error, _ func(string) error) (store.InstanceResult, []store.Artifact, error) {
	return store.InstanceResult{}, nil, context.Canceled
}

func (e *attemptScriptExecutor) ExecuteAttempt(ctx context.Context, _ store.Run, _ store.Instance, _ engine.AttemptExecution, updateState func(domain.InstanceState) error, updateResolvedImage func(string) error) (store.InstanceResult, []store.Artifact, error) {
	e.mu.Lock()
	index := e.calls
	e.calls++
	e.mu.Unlock()
	if len(e.results) == 0 {
		if err := updateResolvedImage("ghcr.io/acme/resolved@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err != nil {
			return store.InstanceResult{}, nil, err
		}
		if e.started != nil {
			e.started <- struct{}{}
		}
		<-ctx.Done()
		return store.InstanceResult{Usage: &usage.Metrics{InputTokens: int64Ptr(70), OutputTokens: int64Ptr(3)}}, nil, ctx.Err()
	}
	for _, state := range []domain.InstanceState{domain.InstanceStateAgentServerInstalling, domain.InstanceStateBooting, domain.InstanceStateAgentConfiguring, domain.InstanceStateAgentInstalling, domain.InstanceStateAgentRunning, domain.InstanceStateAgentCollecting, domain.InstanceStateTesting, domain.InstanceStateCollecting} {
		if err := updateState(state); err != nil {
			return store.InstanceResult{}, nil, err
		}
	}
	var err error
	if index < len(e.errors) {
		err = e.errors[index]
	}
	return e.results[index], nil, err
}

type partialTelemetryExecutor struct{ runDir string }

func (e partialTelemetryExecutor) ExecuteInstance(_ context.Context, _ store.Run, _ store.Instance, _ func(domain.InstanceState) error, _ func(string) error) (store.InstanceResult, []store.Artifact, error) {
	return store.InstanceResult{}, nil, context.Canceled
}

func (e partialTelemetryExecutor) ExecuteAttempt(_ context.Context, _ store.Run, instance store.Instance, attempt engine.AttemptExecution, updateState func(domain.InstanceState) error, _ func(string) error) (store.InstanceResult, []store.Artifact, error) {
	root := runfs.AttemptDir(e.runDir, instance.InstanceID, attempt.AttemptID)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return store.InstanceResult{}, nil, err
	}
	if err := telemetry.Write(root, telemetry.Snapshot{Status: telemetry.StatusLive, Tokens: telemetry.TokenUsage{InputTokens: int64Ptr(90), OutputTokens: int64Ptr(9), CachedInputTokens: int64Ptr(40), ReasoningOutputTokens: int64Ptr(5)}}); err != nil {
		return store.InstanceResult{}, nil, err
	}
	if err := telemetry.Write(root, telemetry.Snapshot{Status: telemetry.StatusFinal, Tokens: telemetry.TokenUsage{OutputTokens: int64Ptr(10)}}); err != nil {
		return store.InstanceResult{}, nil, err
	}
	for _, state := range []domain.InstanceState{domain.InstanceStateAgentServerInstalling, domain.InstanceStateBooting, domain.InstanceStateAgentConfiguring, domain.InstanceStateAgentInstalling, domain.InstanceStateAgentRunning, domain.InstanceStateAgentCollecting, domain.InstanceStateTesting, domain.InstanceStateCollecting} {
		if err := updateState(state); err != nil {
			return store.InstanceResult{}, nil, err
		}
	}
	return store.InstanceResult{FinalState: domain.InstanceStateSucceeded, Trajectory: "trajectory.json", Usage: &usage.Metrics{InputTokens: int64Ptr(100), ToolCalls: int64Ptr(2)}, UsageSources: usage.FieldSources{InputTokens: usage.SourceTrajectory, ToolCalls: usage.SourceTrajectory}}, nil, nil
}

func readAttemptRecords(t *testing.T, runDir, instanceID string) []store.AttemptRecord {
	t.Helper()
	entries, err := os.ReadDir(runfs.AttemptsDir(runDir, instanceID))
	if err != nil {
		t.Fatalf("read attempts dir: %v", err)
	}
	records := make([]store.AttemptRecord, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		body, err := os.ReadFile(filepath.Join(runfs.AttemptsDir(runDir, instanceID), entry.Name(), "attempt.json"))
		if err != nil {
			t.Fatalf("read attempt %s: %v", entry.Name(), err)
		}
		var record store.AttemptRecord
		if err := json.Unmarshal(body, &record); err != nil {
			t.Fatalf("decode attempt %s: %v", entry.Name(), err)
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].StartedAt.Before(records[j].StartedAt) })
	return records
}

func readResultsSummary(t *testing.T, runDir string) runresults.Summary {
	t.Helper()
	body, err := os.ReadFile(runfs.ResultsPath(runDir))
	if err != nil {
		t.Fatalf("read results: %v", err)
	}
	var summary runresults.Summary
	if err := json.Unmarshal(body, &summary); err != nil {
		t.Fatalf("decode results: %v", err)
	}
	return summary
}

func shutdownAttemptTestService(service interface{ Start(context.Context) }) {
	lifecycle, ok := service.(Lifecycle)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = lifecycle.Shutdown(ctx)
}
