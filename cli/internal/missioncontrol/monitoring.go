package missioncontrol

import (
	"context"
	"encoding/json"
	"path/filepath"
	"time"

	"dawn.local/dawn/cli/internal/monitor"
	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-local/runfs"
	tea "github.com/charmbracelet/bubbletea"
)

type resourcesLoadedMsg struct{ snapshot monitor.Snapshot }
type resourceTickMsg struct{}
type telemetryLoadedMsg struct{ snapshots map[string]telemetry.Snapshot }
type telemetryTickMsg struct{}

const telemetryReadBatchSize = 64

type telemetryReadTarget struct {
	id        string
	startedAt time.Time
}

func (m *model) sampleResourcesCmd() tea.Cmd {
	if m.resourceSampler == nil {
		return nil
	}
	ctx, sampler, runID := m.ctx, m.resourceSampler, m.runID
	return func() tea.Msg { return resourcesLoadedMsg{snapshot: sampler.Sample(ctx, runID)} }
}

func (m *model) readTelemetryCmd() tea.Cmd {
	if m.runDir == "" {
		return nil
	}
	candidates := make([]telemetryReadTarget, 0, len(m.allInstances))
	invalidated := make(map[string]telemetry.Snapshot)
	for _, instance := range m.allInstances {
		id := instance.Instance.InstanceID
		startedAt := latestAttemptStartedAt(instance)
		cached, known := m.telemetry[id]
		if instance.Instance.State == domain.InstanceStatePending {
			if known {
				invalidated[id] = telemetry.Snapshot{AttemptStartedAt: startedAt, Status: telemetry.StatusUnavailable}
			}
			continue
		}
		if instance.Instance.State.IsTerminal() && cached.Status == telemetry.StatusFinal && !startedAt.IsZero() && cached.AttemptStartedAt.Equal(startedAt) {
			continue
		}
		candidates = append(candidates, telemetryReadTarget{id: id, startedAt: startedAt})
	}
	targets := make([]telemetryReadTarget, 0, min(telemetryReadBatchSize, len(candidates)))
	if len(candidates) > 0 {
		start := m.telemetryReadCursor % len(candidates)
		for i := 0; i < min(telemetryReadBatchSize, len(candidates)); i++ {
			targets = append(targets, candidates[(start+i)%len(candidates)])
		}
		m.telemetryReadCursor = (start + len(targets)) % len(candidates)
	}
	ctx, dir := m.ctx, m.runDir
	return func() tea.Msg {
		out := invalidated
		for _, target := range targets {
			if ctx.Err() != nil {
				break
			}
			out[target.id] = telemetry.Snapshot{AttemptStartedAt: target.startedAt, Status: telemetry.StatusUnavailable}
			path := filepath.Join(runfs.InstanceDir(dir, target.id), telemetry.Filename)
			text, err := readTextFile(path, 64*1024)
			if err != nil || text.Truncated {
				continue
			}
			var snapshot telemetry.Snapshot
			if json.Unmarshal([]byte(text.Text), &snapshot) == nil {
				out[target.id] = telemetryForAttempt(snapshot, target.startedAt)
			}
		}
		return telemetryLoadedMsg{snapshots: out}
	}
}

func latestAttemptStartedAt(instance runnerapi.InstanceSnapshot) time.Time {
	var latest time.Time
	for _, event := range instance.Events {
		if event.ToState == domain.InstanceStateProvisioning && event.CreatedAt.After(latest) {
			latest = event.CreatedAt
		}
	}
	if latest.IsZero() && instance.Instance.State == domain.InstanceStateProvisioning {
		return instance.Instance.UpdatedAt
	}
	return latest
}

func telemetryForAttempt(snapshot telemetry.Snapshot, startedAt time.Time) telemetry.Snapshot {
	if startedAt.IsZero() {
		return snapshot
	}
	measuredAttempt := snapshot.AttemptStartedAt
	if measuredAttempt.IsZero() {
		measuredAttempt = snapshot.ObservedAt
	}
	if measuredAttempt.Before(startedAt) {
		return telemetry.Snapshot{AttemptStartedAt: startedAt, Status: telemetry.StatusUnavailable}
	}
	return snapshot
}

func monitoringTick(ctx context.Context, interval time.Duration, message tea.Msg) tea.Cmd {
	return func() tea.Msg {
		timer := time.NewTimer(interval)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			return message
		}
	}
}
