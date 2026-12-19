package missioncontrol

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/cli/internal/monitor"
	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	tea "github.com/charmbracelet/bubbletea"
)

func TestSuiteKeyboardFiltersWithoutChangingRunTotals(t *testing.T) {
	// Given
	m := newModel(context.Background(), Config{RunID: "run"})
	m.applySnapshot(runnerapi.RunSnapshot{Run: store.Run{Counts: domain.RunCounts{Running: 2}}, Instances: []runnerapi.InstanceSnapshot{
		{Instance: store.Instance{InstanceID: "one", Case: runbundle.Case{CaseID: "a/task", SuiteName: "a"}}},
		{Instance: store.Instance{InstanceID: "two", Case: runbundle.Case{CaseID: "b/task", SuiteName: "b"}}},
	}})
	// When
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("]")})
	// Then
	if m.selectedSuite != "a" || len(m.snapshot.Instances) != 1 || m.snapshot.Instances[0].Instance.InstanceID != "one" || len(m.allInstances) != 2 || m.snapshot.Run.Counts.Running != 2 {
		t.Fatalf("suite filtering lost run data: suite=%s instances=%+v", m.selectedSuite, m.snapshot.Instances)
	}
}

func TestReadTelemetryContinuesAfterRetry(t *testing.T) {
	// Given a previous final measurement but an instance that is running again.
	dir := t.TempDir()
	path := filepath.Join(dir, "instances", "one")
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	fresh := telemetry.Snapshot{Status: telemetry.StatusLive, Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(25)}}
	data, err := json.Marshal(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, telemetry.Filename), data, 0o600); err != nil {
		t.Fatal(err)
	}
	m := newModel(context.Background(), Config{RunDir: dir})
	m.allInstances = []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "one", State: domain.InstanceStateAgentRunning}}}
	m.telemetry["one"] = telemetry.Snapshot{Status: telemetry.StatusFinal}
	// When
	msg := m.readTelemetryCmd()().(telemetryLoadedMsg)
	// Then
	if msg.snapshots["one"].Tokens.InputTokens == nil || *msg.snapshots["one"].Tokens.InputTokens != 25 {
		t.Fatalf("retry telemetry ignored: %+v", msg.snapshots)
	}
}

func TestMonitoringTickStopsWithContext(t *testing.T) {
	// Given
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// When
	msg := monitoringTick(ctx, time.Hour, resourceTickMsg{})()
	// Then
	if msg != nil {
		t.Fatalf("canceled sampler scheduled %T", msg)
	}
}

func TestPopulatedDashboardFits80Columns(t *testing.T) {
	// Given live telemetry, both quota windows and host/suite resources.
	now := time.Unix(1000, 0)
	used, fiveHours, week := 20.0, int64(300), int64(10080)
	m := newModel(context.Background(), Config{RunID: "run"})
	m.now = func() time.Time { return now }
	m.applySnapshot(runnerapi.RunSnapshot{Run: store.Run{RunID: "run"}, Instances: []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "one", Case: runbundle.Case{CaseID: "한국어-test", SuiteName: "한국어-suite"}}}}})
	m.selectedSuite = "한국어-suite"
	m.telemetry["one"] = telemetry.Snapshot{Status: telemetry.StatusLive, ObservedAt: now, Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(123456789), OutputTokens: tokenPointer(123456), CachedInputTokens: tokenPointer(12345678)}, RateLimits: []telemetry.RateLimitWindow{{UsedPercent: &used, WindowDurationMins: &fiveHours, ResetsAt: &now}, {UsedPercent: &used, WindowDurationMins: &week, ResetsAt: &now}}}
	m.resources = monitor.Snapshot{ObservedAt: now, Host: &monitor.Resources{CPUPercent: 50, MemoryBytes: 8 << 30, MemoryLimitBytes: 16 << 30}, DockerAvailable: true}
	// When
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	got := m.View()
	// Then
	assertLinesWithinWidth(t, got, 80)
	assertHeightWithinLimit(t, got, 24)
	if m.computeScreenLayout().RightPane.LogRect.Height < 3 {
		t.Fatal("metrics consumed log viewport")
	}
}
