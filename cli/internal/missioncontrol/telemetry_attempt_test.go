package missioncontrol

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-core/usage"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func TestFailedRetryRejectsPreviousFinalTelemetryWithoutIntermediatePoll(t *testing.T) {
	first, second := time.Unix(100, 0), time.Unix(200, 0)
	instances := []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "one", State: domain.InstanceStateInfraFailed}, Events: []store.InstanceEvent{{ToState: domain.InstanceStateProvisioning, CreatedAt: first}, {ToState: domain.InstanceStateProvisioning, CreatedAt: second}}}}
	old := telemetry.Snapshot{AttemptStartedAt: first, ObservedAt: first.Add(time.Second), Status: telemetry.StatusFinal, Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(100), CachedInputTokens: tokenPointer(40)}}
	got := aggregateTokens(instances, map[string]telemetry.Snapshot{"one": old}, second.Add(time.Second))
	if got.InputKnown != 0 || got.CachedKnown != 0 || got.AllFinal {
		t.Fatalf("retry displayed previous final usage: %+v", got)
	}
}

func TestTerminalTelemetryReadInvalidatesMissingOrOlderFile(t *testing.T) {
	for _, exists := range []bool{false, true} {
		root := t.TempDir()
		first, second := time.Unix(100, 0), time.Unix(200, 0)
		old := telemetry.Snapshot{AttemptStartedAt: first, ObservedAt: first.Add(time.Second), Status: telemetry.StatusFinal, Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(100)}}
		m := newModel(context.Background(), Config{RunID: "run", RunDir: root})
		m.allInstances = []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "one", State: domain.InstanceStateInfraFailed}, Events: []store.InstanceEvent{{ToState: domain.InstanceStateProvisioning, CreatedAt: second}}}}
		m.telemetry["one"] = old
		if exists {
			path := filepath.Join(runfs.InstanceDir(root, "one"), telemetry.Filename)
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(old)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
		}
		msg := m.readTelemetryCmd()()
		m.Update(msg)
		if got := m.telemetry["one"]; got.Status == telemetry.StatusFinal || got.Tokens.InputTokens != nil {
			t.Fatalf("cached old telemetry survived read (file=%t): %+v", exists, got)
		}
	}
}

func TestFinalCachedUsageReplacesIncompleteLiveCounter(t *testing.T) {
	instances := []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "one"}, Result: &store.StoredInstanceResult{Usage: &usage.Metrics{InputTokens: tokenPointer(200), OutputTokens: tokenPointer(50), CachedInputTokens: tokenPointer(120)}}}}
	live := map[string]telemetry.Snapshot{"one": {Status: telemetry.StatusStale, Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(100), CachedInputTokens: tokenPointer(20)}}}
	got := aggregateTokens(instances, live, time.Now())
	if got.Cached != 120 || got.CacheMatched != 120 || got.CacheInput != 200 {
		t.Fatalf("final cached usage was replaced by stale telemetry: %+v", got)
	}
}

func TestCurrentAttemptTelemetrySurvivesLaterStateTimestamps(t *testing.T) {
	at := time.Unix(200, 0)
	instance := runnerapi.InstanceSnapshot{Instance: store.Instance{InstanceID: "one", State: domain.InstanceStateInfraFailed, UpdatedAt: at.Add(time.Minute)}, Events: []store.InstanceEvent{{ToState: domain.InstanceStateProvisioning, CreatedAt: at}, {ToState: domain.InstanceStateAgentRunning, CreatedAt: at.Add(time.Second)}}}
	live := map[string]telemetry.Snapshot{"one": {AttemptStartedAt: at, ObservedAt: at.Add(30 * time.Second), Status: telemetry.StatusFinal, Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(30)}}}
	got := aggregateTokens([]runnerapi.InstanceSnapshot{instance}, live, at.Add(time.Minute))
	if got.Input != 30 || got.InputKnown != 1 {
		t.Fatal("later stage timestamp invalidated current attempt")
	}
}

func TestStableFinalAndNeverClaimedPendingInstancesSkipTelemetryReads(t *testing.T) {
	at := time.Unix(100, 0)
	m := newModel(context.Background(), Config{RunID: "run", RunDir: t.TempDir()})
	m.allInstances = []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "done", State: domain.InstanceStateSucceeded}, Events: []store.InstanceEvent{{ToState: domain.InstanceStateProvisioning, CreatedAt: at}}}, {Instance: store.Instance{InstanceID: "pending", State: domain.InstanceStatePending}}}
	m.telemetry["done"] = telemetry.Snapshot{AttemptStartedAt: at, Status: telemetry.StatusFinal, Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(30)}}
	msg := m.readTelemetryCmd()().(telemetryLoadedMsg)
	if len(msg.snapshots) != 0 {
		t.Fatalf("stable/pending instances were scheduled for reads: %v", msg.snapshots)
	}
}

func TestTelemetryReadsHaveGlobalBoundAndVisitEveryActiveInstance(t *testing.T) {
	m := newModel(context.Background(), Config{RunID: "run", RunDir: t.TempDir()})
	for i := 0; i < 150; i++ {
		m.allInstances = append(m.allInstances, runnerapi.InstanceSnapshot{Instance: store.Instance{InstanceID: fmt.Sprintf("active-%d", i), State: domain.InstanceStateProvisioning, UpdatedAt: time.Unix(100, 0)}})
	}
	seen := make(map[string]bool)
	for range 3 {
		msg := m.readTelemetryCmd()().(telemetryLoadedMsg)
		if len(msg.snapshots) > 64 {
			t.Fatalf("poll exceeded file budget: %d", len(msg.snapshots))
		}
		for id := range msg.snapshots {
			seen[id] = true
		}
		m.Update(msg)
	}
	if len(seen) != 150 {
		t.Fatalf("bounded polling starved active instances: %d visited", len(seen))
	}
}
