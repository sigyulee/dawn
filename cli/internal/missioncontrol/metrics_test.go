package missioncontrol

import (
	"context"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/cli/internal/monitor"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-core/usage"
	tea "github.com/charmbracelet/bubbletea"
)

func tokenPointer(v int64) *int64 { return &v }

func TestSmallContainerMemoryUsesVisibleMiB(t *testing.T) {
	got := resourceText(&monitor.Resources{MemoryBytes: 64 << 20})
	if !strings.Contains(got, "64.0 MiB") {
		t.Fatalf("small memory rounded away: %s", got)
	}
	large := resourceText(&monitor.Resources{MemoryBytes: 2 << 30})
	if !strings.Contains(large, "2.0 GiB") {
		t.Fatalf("large memory unit changed: %s", large)
	}
}

func TestTokenTotalsReplaceLiveWithFinal(t *testing.T) {
	// Given
	instances := []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "one"}, Result: &store.StoredInstanceResult{Usage: &usage.Metrics{InputTokens: tokenPointer(200), OutputTokens: tokenPointer(30)}}}}
	live := map[string]telemetry.Snapshot{"one": {Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(100), OutputTokens: tokenPointer(10)}}}
	// When
	got := aggregateTokens(instances, live, time.Now())
	// Then
	if got.Input != 200 || got.Output != 30 || got.CachedKnown != 0 {
		t.Fatalf("totals = %+v", got)
	}
}

func TestCacheRatioRequiresCompleteMatchingCounters(t *testing.T) {
	for _, test := range []struct {
		input, cached *int64
		want          string
	}{{tokenPointer(200), tokenPointer(50), "25.0%"}, {tokenPointer(0), tokenPointer(0), "N/A"}, {tokenPointer(200), nil, "N/A"}, {tokenPointer(10), tokenPointer(20), "N/A"}} {
		// When
		got := cacheRatio(test.input, test.cached)
		// Then
		if got != test.want {
			t.Fatalf("ratio = %s, want %s", got, test.want)
		}
	}
}

func TestTelemetryAgeDistinguishesMissingStaleAndFinal(t *testing.T) {
	// Given
	now := time.Unix(100, 0)
	for _, test := range []struct {
		snapshot telemetry.Snapshot
		want     string
	}{{telemetry.Snapshot{}, "N/A"}, {telemetry.Snapshot{ObservedAt: now.Add(-time.Minute), Status: telemetry.StatusLive}, "stale"}, {telemetry.Snapshot{ObservedAt: now.Add(-time.Hour), Status: telemetry.StatusFinal}, "final"}} {
		// When
		got := telemetryAge(test.snapshot, now)
		// Then
		if !strings.Contains(got, test.want) {
			t.Fatalf("age = %s, want %s", got, test.want)
		}
	}
}

func TestDashboardFitsNarrowTerminal(t *testing.T) {
	// Given
	m := newModel(context.Background(), Config{RunID: "long-한국어-run-name"})
	m.applySnapshot(runnerapi.RunSnapshot{Run: store.Run{RunID: "long-한국어-run-name"}})
	// When
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	got := m.View()
	// Then
	assertLinesWithinWidth(t, got, 80)
	assertHeightWithinLimit(t, got, 24)
}

func TestMissingQuotaResetDoesNotInventWindow(t *testing.T) {
	// Given
	now, used, minutes := time.Unix(100, 0), 42.0, int64(300)
	m := newModel(context.Background(), Config{})
	m.telemetry["one"] = telemetry.Snapshot{ObservedAt: now, RateLimits: []telemetry.RateLimitWindow{{UsedPercent: &used, WindowDurationMins: &minutes}}}
	// When
	got := m.renderQuotaLine()
	// Then
	if strings.Contains(got, "5h") || !strings.Contains(got, "N/A") {
		t.Fatalf("invented quota: %s", got)
	}
}

func TestStaleContributorMakesAggregateStale(t *testing.T) {
	// Given
	now := time.Unix(100, 0)
	instances := []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "old"}}, {Instance: store.Instance{InstanceID: "fresh"}}}
	live := map[string]telemetry.Snapshot{"old": {ObservedAt: now.Add(-time.Minute), Status: telemetry.StatusLive}, "fresh": {ObservedAt: now, Status: telemetry.StatusLive}}
	// When
	got := aggregateTokens(instances, live, now)
	// Then
	if !got.Stale {
		t.Fatal("fresh contributor hid stale measurement")
	}
}

func TestLiveCacheRatioIsAvailableWhileOtherCasesArePending(t *testing.T) {
	m := newModel(context.Background(), Config{})
	m.allInstances = []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "active"}}, {Instance: store.Instance{InstanceID: "pending"}}}
	m.telemetry["active"] = telemetry.Snapshot{ObservedAt: time.Now(), Status: telemetry.StatusLive, Tokens: telemetry.TokenUsage{InputTokens: tokenPointer(400), CachedInputTokens: tokenPointer(100)}}
	line := m.renderTokenLine()
	if !strings.Contains(line, "25.0%") || !strings.Contains(line, "partial") {
		t.Fatalf("live cache ratio is hidden or mislabeled: %s", line)
	}
}
